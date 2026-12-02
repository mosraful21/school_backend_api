package controllers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"time"

	"school-backend-api/config"
	"school-backend-api/middleware"
	"school-backend-api/models"
	"school-backend-api/utils"
)

const maxResultEntries = 2000

func gradeFor(totalCents, fullCents int64) (float64, string) {
	if fullCents <= 0 {
		return 0, "F"
	}
	pct := float64(totalCents) * 100 / float64(fullCents)
	switch {
	case pct >= 80:
		return 5, "A+"
	case pct >= 70:
		return 4, "A"
	case pct >= 60:
		return 3.5, "A-"
	case pct >= 50:
		return 3, "B"
	case pct >= 40:
		return 2, "C"
	case pct >= 33:
		return 1, "D"
	}
	return 0, "F"
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func fromCents(v int64) float64 { return float64(v) / 100 }

type examSubjectSetup struct {
	subjectID    int64
	name         string
	groupID      sql.NullInt64
	status       int
	wFull, wPass int64
	mFull, mPass int64
	pFull, pPass int64
}

func (s examSubjectSetup) full() int64 { return s.wFull + s.mFull + s.pFull }

type rowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func (c *ExamController) loadSetup(r *http.Request, q rowsQuerier, examID int64) (map[int64]examSubjectSetup, []int64, error) {
	rows, err := q.QueryContext(r.Context(),
		`SELECT es.id, es.subject_id, sub.name, sub.group_id, es.status,
				es.written_full_marks, es.written_pass_marks,
				es.mcq_full_marks, es.mcq_pass_marks,
				es.practical_full_marks, es.practical_pass_marks
		 FROM exam_subjects es
		 JOIN subjects sub ON sub.id = es.subject_id
		 WHERE es.exam_id = ?
		 ORDER BY es.id ASC`, examID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	out := map[int64]examSubjectSetup{}
	order := []int64{}
	for rows.Next() {
		var (
			id                     int64
			s                      examSubjectSetup
			wf, wp, mf, mp, pf, pp float64
		)
		if err := rows.Scan(&id, &s.subjectID, &s.name, &s.groupID, &s.status,
			&wf, &wp, &mf, &mp, &pf, &pp); err != nil {
			return nil, nil, err
		}
		s.wFull, s.wPass = cents(wf), cents(wp)
		s.mFull, s.mPass = cents(mf), cents(mp)
		s.pFull, s.pPass = cents(pf), cents(pp)
		out[id] = s
		order = append(order, id)
	}
	return out, order, rows.Err()
}

func (c *ExamController) SaveResults(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}

	var req models.ExamResultsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.Results) == 0 {
		utils.Error(w, http.StatusBadRequest, "results are required")
		return
	}
	if len(req.Results) > maxResultEntries {
		utils.Error(w, http.StatusBadRequest, fmt.Sprintf("at most %d entries per request", maxResultEntries))
		return
	}

	type pair struct{ subject, history int64 }
	seen := make(map[pair]bool, len(req.Results))
	for _, in := range req.Results {
		if in.ExamSubjectID <= 0 || in.StudentHistoryID <= 0 {
			utils.Error(w, http.StatusBadRequest, "every entry needs exam_subject_id and student_history_id")
			return
		}
		k := pair{in.ExamSubjectID, in.StudentHistoryID}
		if seen[k] {
			utils.Error(w, http.StatusBadRequest,
				fmt.Sprintf("subject %d / student %d is listed more than once", in.ExamSubjectID, in.StudentHistoryID))
			return
		}
		seen[k] = true
		if cents(in.WrittenMarks) < 0 || cents(in.McqMarks) < 0 || cents(in.PracticalMarks) < 0 {
			utils.Error(w, http.StatusBadRequest, "marks cannot be negative")
			return
		}
	}

	exam, ok := c.loadExamForAccess(w, r, id)
	if !ok {
		return
	}
	if exam.Status != config.StatusActive {
		utils.Error(w, http.StatusConflict, "exam is not active")
		return
	}
	if exam.ResultStatus == config.ResultPublished {
		utils.Error(w, http.StatusConflict, "results are published; unpublish before changing marks")
		return
	}

	ctx := r.Context()
	adminID := middleware.ID(r)
	now := time.Now().Unix()

	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to save results")
		return
	}
	defer tx.Rollback()

	setup, _, err := c.loadSetup(r, tx, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load exam subjects")
		return
	}

	type historyInfo struct {
		yearID, classID int64
		groupID         sql.NullInt64
	}
	histories := map[int64]historyInfo{}

	for _, in := range req.Results {
		sub, found := setup[in.ExamSubjectID]
		if !found {
			utils.Error(w, http.StatusBadRequest,
				fmt.Sprintf("exam_subject_id %d does not belong to this exam", in.ExamSubjectID))
			return
		}
		if sub.status != config.StatusActive {
			utils.Error(w, http.StatusBadRequest,
				fmt.Sprintf("subject %q is not active in this exam", sub.name))
			return
		}

		hi, cached := histories[in.StudentHistoryID]
		if !cached {
			err := tx.QueryRowContext(ctx,
				`SELECT academic_year_id, class_id, group_id FROM student_history WHERE id = ?`,
				in.StudentHistoryID).Scan(&hi.yearID, &hi.classID, &hi.groupID)
			if errors.Is(err, sql.ErrNoRows) {
				utils.Error(w, http.StatusBadRequest,
					fmt.Sprintf("student_history_id %d does not exist", in.StudentHistoryID))
				return
			}
			if err != nil {
				utils.Error(w, http.StatusInternalServerError, "failed to validate student")
				return
			}
			histories[in.StudentHistoryID] = hi
		}
		if hi.yearID != exam.AcademicYearID || hi.classID != exam.ClassID {
			utils.Error(w, http.StatusBadRequest,
				fmt.Sprintf("student_history_id %d is not in this exam's class and year", in.StudentHistoryID))
			return
		}
		if sub.groupID.Valid && (!hi.groupID.Valid || hi.groupID.Int64 != sub.groupID.Int64) {
			utils.Error(w, http.StatusBadRequest,
				fmt.Sprintf("subject %q is not taken by student_history_id %d (different group)",
					sub.name, in.StudentHistoryID))
			return
		}

		wm, mm, pm := cents(in.WrittenMarks), cents(in.McqMarks), cents(in.PracticalMarks)
		if wm > sub.wFull || mm > sub.mFull || pm > sub.pFull {
			utils.Error(w, http.StatusBadRequest,
				fmt.Sprintf("marks for %q (student_history_id %d) exceed the full marks",
					sub.name, in.StudentHistoryID))
			return
		}

		gp, _ := gradeFor(wm+mm+pm, sub.full())
		if (sub.wFull > 0 && wm < sub.wPass) ||
			(sub.mFull > 0 && mm < sub.mPass) ||
			(sub.pFull > 0 && pm < sub.pPass) {
			gp = 0
		}

		if _, err := tx.ExecContext(ctx,
			`INSERT INTO exam_results
				(exam_subject_id, student_history_id, academic_year_id, class_id,
				 written_marks, mcq_marks, practical_marks, grade_point,
				 entered_by, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE
				written_marks = VALUES(written_marks),
				mcq_marks = VALUES(mcq_marks),
				practical_marks = VALUES(practical_marks),
				grade_point = VALUES(grade_point),
				updated_by = VALUES(entered_by),
				updated_at = VALUES(updated_at)`,
			in.ExamSubjectID, in.StudentHistoryID, exam.AcademicYearID, exam.ClassID,
			fromCents(wm), fromCents(mm), fromCents(pm), gp,
			adminID, now, now,
		); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to save results")
			return
		}
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to save results")
		return
	}

	utils.Success(w, http.StatusOK, "results saved successfully",
		map[string]any{"saved": len(req.Results)})
}

func (c *ExamController) GetResults(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}
	if _, ok := c.loadExamForAccess(w, r, id); !ok {
		return
	}

	params := utils.GetQueryParams(r, c.Cfg.PaginationLimit)
	qb := utils.NewQueryBuilder()
	qb.Add("es.exam_id = ?", id)
	if !addIDFilter(w, r, qb, "exam_subject_id", "er.exam_subject_id") ||
		!addIDFilter(w, r, qb, "student_history_id", "er.student_history_id") {
		return
	}

	const from = `
		FROM exam_results er
		JOIN exam_subjects es ON es.id = er.exam_subject_id
		JOIN subjects sub ON sub.id = es.subject_id
		JOIN student_history h ON h.id = er.student_history_id
		JOIN students s ON s.id = h.student_id
	`

	allowedSort := map[string]string{
		"id":          "er.id",
		"roll_number": "h.roll_number",
		"subject_id":  "es.subject_id",
		"updated_at":  "er.updated_at",
	}

	where := qb.Where()

	var total int
	if err := c.DB.QueryRowContext(r.Context(),
		`SELECT COUNT(*) `+from+where, qb.Args...).Scan(&total); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to count results")
		return
	}

	orderBy := utils.GetOrder(params.Sort, params.Order, allowedSort, "h.roll_number")
	args := append(append([]any{}, qb.Args...), params.Limit, params.Offset)

	rows, err := c.DB.QueryContext(r.Context(),
		`SELECT er.id, er.exam_subject_id, es.subject_id, sub.name,
				er.student_history_id, h.roll_number, s.name,
				er.written_marks, er.mcq_marks, er.practical_marks,
				er.total_obtained_marks, er.grade_point,
				er.entered_by, er.updated_by, er.created_at, er.updated_at `+
			from+where+orderBy+`, er.id ASC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch results")
		return
	}
	defer rows.Close()

	items := make([]models.ExamResult, 0)
	for rows.Next() {
		var x models.ExamResult
		if err := rows.Scan(
			&x.ID, &x.ExamSubjectID, &x.SubjectID, &x.SubjectName,
			&x.StudentHistoryID, &x.RollNumber, &x.StudentName,
			&x.WrittenMarks, &x.McqMarks, &x.PracticalMarks,
			&x.TotalMarks, &x.GradePoint,
			&x.EnteredBy, &x.UpdatedBy, &x.CreatedAt, &x.UpdatedAt,
		); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to read results")
			return
		}
		items = append(items, x)
	}
	if err := rows.Err(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to read results")
		return
	}

	utils.Success(w, http.StatusOK, "results fetched successfully", map[string]any{
		"results":    items,
		"pagination": utils.CalculatePagination(params.Page, params.Limit, total),
	})
}

type skippedStudent struct {
	StudentHistoryID int64  `json:"student_history_id"`
	RollNumber       int    `json:"roll_number"`
	Reason           string `json:"reason"`
}

func (c *ExamController) GenerateFinalResults(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}

	ctx := r.Context()
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to generate results")
		return
	}
	defer tx.Rollback()

	var (
		yearID, classID int64
		resultStatus    int
	)
	err = tx.QueryRowContext(ctx,
		`SELECT academic_year_id, class_id, result_status FROM exams WHERE id = ? FOR UPDATE`, id,
	).Scan(&yearID, &classID, &resultStatus)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "exam not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load exam")
		return
	}
	if resultStatus == config.ResultPublished {
		utils.Error(w, http.StatusConflict, "results are published; unpublish before regenerating")
		return
	}

	setup, order, err := c.loadSetup(r, tx, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load exam subjects")
		return
	}
	activeSubjects := make([]int64, 0, len(order))
	for _, sid := range order {
		if setup[sid].status == config.StatusActive {
			activeSubjects = append(activeSubjects, sid)
		}
	}
	if len(activeSubjects) == 0 {
		utils.Error(w, http.StatusBadRequest, "the exam has no active subjects")
		return
	}

	type markRow struct {
		w, m, p int64
	}
	marks := map[int64]map[int64]markRow{}

	mrows, err := tx.QueryContext(ctx,
		`SELECT er.student_history_id, er.exam_subject_id,
				er.written_marks, er.mcq_marks, er.practical_marks
		 FROM exam_results er
		 JOIN exam_subjects es ON es.id = er.exam_subject_id
		 WHERE es.exam_id = ?`, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load marks")
		return
	}
	for mrows.Next() {
		var hid, sid int64
		var wm, mm, pm float64
		if err := mrows.Scan(&hid, &sid, &wm, &mm, &pm); err != nil {
			mrows.Close()
			utils.Error(w, http.StatusInternalServerError, "failed to read marks")
			return
		}
		if marks[hid] == nil {
			marks[hid] = map[int64]markRow{}
		}
		marks[hid][sid] = markRow{w: cents(wm), m: cents(mm), p: cents(pm)}
	}
	if err := mrows.Err(); err != nil {
		mrows.Close()
		utils.Error(w, http.StatusInternalServerError, "failed to read marks")
		return
	}
	mrows.Close()

	type studentRow struct {
		historyID int64
		roll      int
		name      string
		className string
		section   sql.NullString
		group     sql.NullString
		groupID   sql.NullInt64
	}
	var students []studentRow

	srows, err := tx.QueryContext(ctx,
		"SELECT h.id, h.roll_number, s.name, c.name, sec.name, g.name, h.group_id "+
			"FROM student_history h "+
			"JOIN students s ON s.id = h.student_id "+
			"JOIN classes c ON c.id = h.class_id "+
			"LEFT JOIN sections sec ON sec.id = h.section_id "+
			"LEFT JOIN `groups` g ON g.id = h.group_id "+
			"WHERE h.academic_year_id = ? AND h.class_id = ? AND h.status IN (?, ?) "+
			"ORDER BY h.roll_number ASC",
		yearID, classID, config.HistoryActive, config.HistoryCompleted)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load students")
		return
	}
	for srows.Next() {
		var s studentRow
		if err := srows.Scan(&s.historyID, &s.roll, &s.name, &s.className,
			&s.section, &s.group, &s.groupID); err != nil {
			srows.Close()
			utils.Error(w, http.StatusInternalServerError, "failed to read students")
			return
		}
		students = append(students, s)
	}
	if err := srows.Err(); err != nil {
		srows.Close()
		utils.Error(w, http.StatusInternalServerError, "failed to read students")
		return
	}
	srows.Close()

	now := time.Now().Unix()
	generated := 0
	skipped := make([]skippedStudent, 0)

	for _, st := range students {
		skip := func(reason string) {
			skipped = append(skipped, skippedStudent{
				StudentHistoryID: st.historyID, RollNumber: st.roll, Reason: reason,
			})
		}

		applicable := make([]int64, 0, len(activeSubjects))
		for _, sid := range activeSubjects {
			g := setup[sid].groupID
			if !g.Valid || (st.groupID.Valid && st.groupID.Int64 == g.Int64) {
				applicable = append(applicable, sid)
			}
		}
		if len(applicable) == 0 {
			skip("no exam subjects apply to this student")
			continue
		}

		entered := marks[st.historyID]
		missing := 0
		for _, sid := range applicable {
			if _, has := entered[sid]; !has {
				missing++
			}
		}
		if missing == len(applicable) {
			skip("no marks entered")
			continue
		}
		if missing > 0 {
			skip(fmt.Sprintf("marks missing for %d subject(s)", missing))
			continue
		}

		results := make([]models.FinalSubjectResult, 0, len(applicable))
		var totalFull, totalObtained int64
		var gpSum float64
		allPassed := true

		for _, sid := range applicable {
			sub := setup[sid]
			mk := entered[sid]
			total := mk.w + mk.m + mk.p

			gp, letter := gradeFor(total, sub.full())
			if (sub.wFull > 0 && mk.w < sub.wPass) ||
				(sub.mFull > 0 && mk.m < sub.mPass) ||
				(sub.pFull > 0 && mk.p < sub.pPass) {
				gp, letter = 0, "F"
			}
			if gp == 0 {
				allPassed = false
			}

			totalFull += sub.full()
			totalObtained += total
			gpSum += gp

			results = append(results, models.FinalSubjectResult{
				SubjectID:      sub.subjectID,
				SubjectName:    sub.name,
				WrittenMarks:   fromCents(mk.w),
				McqMarks:       fromCents(mk.m),
				PracticalMarks: fromCents(mk.p),
				TotalMarks:     fromCents(total),
				FullMarks:      fromCents(sub.full()),
				GradePoint:     gp,
				Grade:          letter,
				Passed:         gp > 0,
			})
		}

		gpa := 0.0
		passStatus := config.ResultFailed
		if allPassed {
			gpa = round2(gpSum / float64(len(applicable)))
			passStatus = config.ResultPassed
		}

		sort.SliceStable(results, func(i, j int) bool { return results[i].SubjectID < results[j].SubjectID })

		payload, err := json.Marshal(results)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to build results")
			return
		}

		if _, err := tx.ExecContext(ctx,
			`INSERT INTO exam_final_results
				(exam_id, academic_year_id, class_id, student_history_id,
				 roll_number, student_name, class_name, section_name, group_name,
				 subject_results, total_full_marks, total_obtained_marks,
				 gpa, pass_status, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE
				roll_number = VALUES(roll_number),
				student_name = VALUES(student_name),
				class_name = VALUES(class_name),
				section_name = VALUES(section_name),
				group_name = VALUES(group_name),
				subject_results = VALUES(subject_results),
				total_full_marks = VALUES(total_full_marks),
				total_obtained_marks = VALUES(total_obtained_marks),
				gpa = VALUES(gpa),
				pass_status = VALUES(pass_status),
				updated_at = VALUES(updated_at)`,
			id, yearID, classID, st.historyID,
			st.roll, st.name, st.className, st.section, st.group,
			string(payload), fromCents(totalFull), fromCents(totalObtained),
			gpa, passStatus, now, now,
		); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to save final results")
			return
		}
		generated++
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to generate results")
		return
	}

	utils.Success(w, http.StatusOK, "final results generated", map[string]any{
		"generated": generated,
		"skipped":   skipped,
	})
}

const finalFrom = `
	FROM exam_final_results fr
	JOIN exams e ON e.id = fr.exam_id
	JOIN student_history h ON h.id = fr.student_history_id
`

const finalSelect = `
	SELECT
		fr.id,
		fr.exam_id,
		e.title,
		fr.academic_year_id,
		fr.class_id,
		fr.student_history_id,
		fr.roll_number,
		fr.student_name,
		fr.class_name,
		fr.section_name,
		fr.group_name,
		fr.subject_results,
		fr.total_full_marks,
		fr.total_obtained_marks,
		fr.gpa,
		fr.pass_status,
		fr.created_at,
		fr.updated_at
` + finalFrom

func scanFinal(s rowScanner, x *models.ExamFinalResult) error {
	var raw []byte
	if err := s.Scan(
		&x.ID,
		&x.ExamID,
		&x.ExamTitle,
		&x.AcademicYearID,
		&x.ClassID,
		&x.StudentHistoryID,
		&x.RollNumber,
		&x.StudentName,
		&x.ClassName,
		&x.SectionName,
		&x.GroupName,
		&raw,
		&x.TotalFullMarks,
		&x.TotalObtainedMarks,
		&x.GPA,
		&x.PassStatus,
		&x.CreatedAt,
		&x.UpdatedAt,
	); err != nil {
		return err
	}
	if len(raw) == 0 {
		raw = []byte("[]")
	}
	x.SubjectResults = json.RawMessage(raw)
	return nil
}

func (c *ExamController) listFinal(w http.ResponseWriter, r *http.Request, qb *utils.QueryBuilder) {
	params := utils.GetQueryParams(r, c.Cfg.PaginationLimit)

	allowedSort := map[string]string{
		"id":          "fr.id",
		"roll_number": "fr.roll_number",
		"gpa":         "fr.gpa",
		"exam_id":     "fr.exam_id",
	}

	where := qb.Where()

	var total int
	if err := c.DB.QueryRowContext(r.Context(),
		`SELECT COUNT(*) `+finalFrom+where, qb.Args...).Scan(&total); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to count final results")
		return
	}

	orderBy := utils.GetOrder(params.Sort, params.Order, allowedSort, "fr.roll_number")
	args := append(append([]any{}, qb.Args...), params.Limit, params.Offset)

	rows, err := c.DB.QueryContext(r.Context(),
		finalSelect+where+orderBy+`, fr.id ASC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch final results")
		return
	}
	defer rows.Close()

	items := make([]models.ExamFinalResult, 0)
	for rows.Next() {
		var x models.ExamFinalResult
		if err := scanFinal(rows, &x); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to read final results")
			return
		}
		items = append(items, x)
	}
	if err := rows.Err(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to read final results")
		return
	}

	utils.Success(w, http.StatusOK, "final results fetched successfully", map[string]any{
		"final_results": items,
		"pagination":    utils.CalculatePagination(params.Page, params.Limit, total),
	})
}

func (c *ExamController) GetFinalResults(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}
	if _, ok := c.loadExamForAccess(w, r, id); !ok {
		return
	}

	qb := utils.NewQueryBuilder()
	qb.Add("fr.exam_id = ?", id)
	if !addIDFilter(w, r, qb, "student_history_id", "fr.student_history_id") {
		return
	}
	c.listFinal(w, r, qb)
}

func (c *ExamController) GetMyResults(w http.ResponseWriter, r *http.Request) {
	qb := utils.NewQueryBuilder()
	qb.Add("h.student_id = ?", middleware.ID(r))
	qb.Add("e.result_status = ?", config.ResultPublished)
	if !addIDFilter(w, r, qb, "exam_id", "fr.exam_id") {
		return
	}
	c.listFinal(w, r, qb)
}
