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

func (s examSubjectSetup) grade(w, m, p int64) (float64, string) {
	if w < s.wPass || m < s.mPass || p < s.pPass {
		return 0, "F"
	}
	return gradeFor(w+m+p, s.full())
}

func refreshSubjectGrades(ctx context.Context, tx *sql.Tx, scopeID int64, input models.ExamSubjectInput, adminID, now int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT er.id, er.written_marks, er.mcq_marks, er.practical_marks
  FROM exam_results er JOIN exam_subjects es ON es.id = er.exam_subject_id
  WHERE es.exam_class_id = ? AND es.subject_id = ?`, scopeID, input.SubjectID)
	if err != nil {
		return err
	}
	defer rows.Close()

	setup := examSubjectSetup{
		wFull: cents(input.WrittenFullMarks), wPass: cents(input.WrittenPassMarks),
		mFull: cents(input.McqFullMarks), mPass: cents(input.McqPassMarks),
		pFull: cents(input.PracticalFullMarks), pPass: cents(input.PracticalPassMarks),
	}
	type gradeUpdate struct {
		id     int64
		point  float64
		letter string
		status int
	}
	var updates []gradeUpdate
	for rows.Next() {
		var id int64
		var written, mcq, practical float64
		if err := rows.Scan(&id, &written, &mcq, &practical); err != nil {
			return err
		}
		w, m, p := cents(written), cents(mcq), cents(practical)
		if w > setup.wFull || m > setup.mFull || p > setup.pFull {
			return newHTTPError(http.StatusConflict, fmt.Sprintf("full marks for subject %d cannot be lower than existing marks", input.SubjectID))
		}
		point, letter := setup.grade(w, m, p)
		updates = append(updates, gradeUpdate{id, point, letter, resultPassStatus(point)})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, grade := range updates {
		if _, err := tx.ExecContext(ctx, `UPDATE exam_results
   SET grade_point = ?, letter_grade = ?, pass_status = ?, updated_by = ?, updated_at = ?
   WHERE id = ? AND NOT (grade_point <=> ? AND letter_grade <=> ? AND pass_status = ?)`,
			grade.point, grade.letter, grade.status, adminID, now, grade.id, grade.point, grade.letter, grade.status); err != nil {
			return err
		}
	}
	return nil
}

func resultPassStatus(point float64) int {
	if point > 0 {
		return config.ResultPassed
	}
	return config.ResultFailed
}

func gradeForGPA(gpa float64) string {
	switch {
	case gpa >= 5:
		return "A+"
	case gpa >= 4:
		return "A"
	case gpa >= 3.5:
		return "A-"
	case gpa >= 3:
		return "B"
	case gpa >= 2:
		return "C"
	case gpa >= 1:
		return "D"
	default:
		return "F"
	}
}

type rowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func (c *ExamController) loadSetup(r *http.Request, q rowsQuerier, scopeID int64) (map[int64]examSubjectSetup, []int64, error) {
	qb := utils.NewQueryBuilder()
	qb.Add("es.exam_class_id = ?", scopeID)
	addTeacherScope(r, qb, "ec", "es.subject_id", false)
	rows, err := q.QueryContext(r.Context(),
		`SELECT es.id, es.subject_id, sub.name, sub.group_id, es.status,
				es.written_full_marks, es.written_pass_marks,
				es.mcq_full_marks, es.mcq_pass_marks,
				es.practical_full_marks, es.practical_pass_marks
		 FROM exam_subjects es
		 JOIN subjects sub ON sub.id = es.subject_id
		 JOIN exam_classes ec ON ec.id = es.exam_class_id`+qb.Where()+`
		 ORDER BY es.id ASC`, qb.Args...)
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
		if in.WrittenMarks < 0 || in.McqMarks < 0 || in.PracticalMarks < 0 ||
			in.WrittenMarks > 999999.99 || in.McqMarks > 999999.99 || in.PracticalMarks > 999999.99 {
			utils.Error(w, http.StatusBadRequest, "marks must be between 0 and 999999.99")
			return
		}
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

	if _, status, ok := lockUnpublishedExam(w, r, tx, id); !ok {
		return
	} else if status != config.StatusActive {
		utils.Error(w, http.StatusConflict, "exam is not active")
		return
	}
	scope, ok := c.examClassForRequest(w, r, tx, id)
	if !ok {
		return
	}
	if scope.Status != config.StatusActive {
		utils.Error(w, http.StatusConflict, "exam class is not active")
		return
	}

	setup, _, err := c.loadSetup(r, tx, scope.ID)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load exam subjects")
		return
	}

	type historyInfo struct {
		yearID, classID    int64
		sectionID, groupID *int64
		status             int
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
				`SELECT academic_year_id, class_id, section_id, group_id, status FROM student_history WHERE id = ? FOR SHARE`,
				in.StudentHistoryID).Scan(&hi.yearID, &hi.classID, &hi.sectionID, &hi.groupID, &hi.status)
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
		if hi.yearID != scope.AcademicYearID || hi.classID != scope.ClassID ||
			keyOf(scope.SectionID) != keyOf(hi.sectionID) || keyOf(scope.GroupID) != keyOf(hi.groupID) ||
			(hi.status != config.HistoryActive && hi.status != config.HistoryCompleted) {
			utils.Error(w, http.StatusBadRequest,
				fmt.Sprintf("student_history_id %d is not eligible for this exam class", in.StudentHistoryID))
			return
		}
		if sub.groupID.Valid && (hi.groupID == nil || *hi.groupID != sub.groupID.Int64) {
			utils.Error(w, http.StatusBadRequest,
				fmt.Sprintf("subject %q is not taken by student_history_id %d (different group)",
					sub.name, in.StudentHistoryID))
			return
		}

		wm, mm, pm := cents(in.WrittenMarks), cents(in.McqMarks), cents(in.PracticalMarks)
		if wm > sub.wFull || mm > sub.mFull || pm > sub.pFull || wm+mm+pm > 99999999 {
			utils.Error(w, http.StatusBadRequest,
				fmt.Sprintf("marks for %q (student_history_id %d) exceed the full marks",
					sub.name, in.StudentHistoryID))
			return
		}

		gp, letter := sub.grade(wm, mm, pm)
		passStatus := resultPassStatus(gp)

		if _, err := tx.ExecContext(ctx,
			`INSERT INTO exam_results
				(exam_subject_id, exam_class_id, student_history_id, academic_year_id, class_id, section_id, group_id,
				 written_marks, mcq_marks, practical_marks, grade_point, letter_grade, pass_status,
				 entered_by, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE
				written_marks = VALUES(written_marks),
				mcq_marks = VALUES(mcq_marks),
				practical_marks = VALUES(practical_marks),
				grade_point = VALUES(grade_point),
				letter_grade = VALUES(letter_grade),
				pass_status = VALUES(pass_status),
				updated_by = VALUES(entered_by),
				updated_at = VALUES(updated_at)`,
			in.ExamSubjectID, scope.ID, in.StudentHistoryID, scope.AcademicYearID, scope.ClassID, scope.SectionID, scope.GroupID,
			fromCents(wm), fromCents(mm), fromCents(pm), gp, letter, passStatus,
			adminID, now, now,
		); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to save results")
			return
		}
	}

	if err := invalidateFinalResults(ctx, tx, scope.ID); err != nil {
		writeHTTPError(w, err)
		return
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
	scope, ok := c.examClassForRequest(w, r, c.DB, id)
	if !ok {
		return
	}

	params := utils.GetQueryParams(r, c.Cfg.PaginationLimit)
	qb := utils.NewQueryBuilder()
	qb.Add("es.exam_class_id = ?", scope.ID)
	addTeacherScope(r, qb, "ec", "es.subject_id", false)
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
		`SELECT er.id, es.exam_class_id, er.exam_subject_id, es.subject_id, sub.name,
				er.student_history_id, h.roll_number, s.name,
				er.written_marks, er.mcq_marks, er.practical_marks,
				er.total_obtained_marks, er.grade_point, er.letter_grade, er.pass_status,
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
			&x.ID, &x.ExamClassID, &x.ExamSubjectID, &x.SubjectID, &x.SubjectName,
			&x.StudentHistoryID, &x.RollNumber, &x.StudentName,
			&x.WrittenMarks, &x.McqMarks, &x.PracticalMarks,
			&x.TotalMarks, &x.GradePoint, &x.LetterGrade, &x.PassStatus,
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

	if _, _, ok := lockUnpublishedExam(w, r, tx, id); !ok {
		return
	}
	scope, ok := c.examClassForRequest(w, r, tx, id)
	if !ok {
		return
	}
	if scope.Status != config.StatusActive {
		utils.Error(w, http.StatusConflict, "exam class is not active")
		return
	}

	setup, order, err := c.loadSetup(r, tx, scope.ID)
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
		 WHERE es.exam_class_id = ?`, scope.ID)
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
		groupID   sql.NullInt64
	}
	var students []studentRow

	srows, err := tx.QueryContext(ctx,
		"SELECT h.id, h.roll_number, s.name, h.group_id "+
			"FROM student_history h "+
			"JOIN students s ON s.id = h.student_id "+
			"WHERE h.academic_year_id = ? AND h.class_id = ? AND h.status IN (?, ?) "+
			"AND h.section_id <=> ? AND h.group_id <=> ? "+
			"ORDER BY h.roll_number ASC FOR SHARE",
		scope.AcademicYearID, scope.ClassID, config.HistoryActive, config.HistoryCompleted,
		scope.SectionID, scope.GroupID)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load students")
		return
	}
	for srows.Next() {
		var s studentRow
		if err := srows.Scan(&s.historyID, &s.roll, &s.name, &s.groupID); err != nil {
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
	generated := make([]int64, 0, len(students))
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

			gp, letter := sub.grade(mk.w, mk.m, mk.p)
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
		grade := "F"
		passStatus := config.ResultFailed
		if allPassed {
			gpa = round2(gpSum / float64(len(applicable)))
			grade = gradeForGPA(gpa)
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
				(exam_id, exam_class_id, academic_year_id, class_id, student_history_id, section_id, group_id,
				 roll_number, student_name,
				 subject_results, total_full_marks, total_obtained_marks,
				 gpa, grade, pass_status, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE
				roll_number = VALUES(roll_number),
				student_name = VALUES(student_name),
				subject_results = VALUES(subject_results),
				total_full_marks = VALUES(total_full_marks),
				total_obtained_marks = VALUES(total_obtained_marks),
				gpa = VALUES(gpa),
				grade = VALUES(grade),
				pass_status = VALUES(pass_status),
				updated_at = VALUES(updated_at)`,
			id, scope.ID, scope.AcademicYearID, scope.ClassID, st.historyID, scope.SectionID, scope.GroupID,
			st.roll, st.name,
			string(payload), fromCents(totalFull), fromCents(totalObtained),
			gpa, grade, passStatus, now, now,
		); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to save final results")
			return
		}
		generated = append(generated, st.historyID)
	}

	// Keep existing row IDs for students whose results are still complete.
	generatedJSON, err := json.Marshal(generated)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `DELETE fr FROM exam_final_results fr
  LEFT JOIN JSON_TABLE(?, '$[*]' COLUMNS (history_id BIGINT UNSIGNED PATH '$')) AS retained
   ON retained.history_id = fr.student_history_id
  WHERE fr.exam_class_id = ? AND retained.history_id IS NULL`, string(generatedJSON), scope.ID); err != nil {
		writeHTTPError(w, err)
		return
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to generate results")
		return
	}

	utils.Success(w, http.StatusOK, "final results generated", map[string]any{
		"generated": len(generated),
		"skipped":   skipped,
	})
}

const finalFrom = `
	FROM exam_final_results fr
	JOIN exam_classes ec ON ec.id = fr.exam_class_id
 JOIN exams e ON e.id = ec.exam_id
 JOIN student_history h ON h.id = fr.student_history_id
 JOIN classes cl ON cl.id = fr.class_id
 LEFT JOIN sections sec ON sec.id = h.section_id
 LEFT JOIN ` + "`groups`" + ` g ON g.id = h.group_id
`

const finalSelect = `
	SELECT
		fr.id,
		ec.exam_id,
 fr.exam_class_id,
		e.title,
		fr.academic_year_id,
		fr.class_id,
		fr.student_history_id,
		fr.roll_number,
		fr.student_name,
		cl.name,
 sec.name,
 g.name,
		fr.subject_results,
		fr.total_full_marks,
		fr.total_obtained_marks,
		fr.gpa,
 fr.grade,
		fr.pass_status,
		fr.created_at,
		fr.updated_at
` + finalFrom

func scanFinal(s rowScanner, x *models.ExamFinalResult) error {
	var raw []byte
	if err := s.Scan(
		&x.ID,
		&x.ExamID,
		&x.ExamClassID,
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
		&x.Grade,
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
		"exam_id":     "ec.exam_id",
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
	scope, ok := c.examClassForRequest(w, r, c.DB, id)
	if !ok {
		return
	}

	if err := requireTeacherGrant(r, c.DB, scope.ClassID, scope.SectionID, scope.GroupID, false); err != nil {
		writeHTTPError(w, err)
		return
	}

	qb := utils.NewQueryBuilder()
	qb.Add("fr.exam_class_id = ?", scope.ID)
	if !addIDFilter(w, r, qb, "student_history_id", "fr.student_history_id") {
		return
	}
	c.listFinal(w, r, qb)
}

func (c *ExamController) GetMyResults(w http.ResponseWriter, r *http.Request) {
	qb := utils.NewQueryBuilder()
	qb.Add("h.student_id = ?", middleware.ID(r))
	qb.Add("e.result_status = ?", config.ResultPublished)
	qb.Add("ec.status = ?", config.StatusActive)
	if !addIDFilter(w, r, qb, "exam_id", "ec.exam_id") {
		return
	}
	c.listFinal(w, r, qb)
}
