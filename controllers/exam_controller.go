package controllers

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"school-backend-api/config"
	"school-backend-api/middleware"
	"school-backend-api/models"
	"school-backend-api/utils"
)

const maxExamSubjects = 50

type ExamController struct {
	DB  *sql.DB
	Cfg *config.Config
}

func NewExamController(db *sql.DB, cfg *config.Config) *ExamController {
	return &ExamController{DB: db, Cfg: cfg}
}

func cents(v float64) int64 { return int64(math.Round(v * 100)) }

const examFrom = `
	FROM exams e
	JOIN academic_sessions y ON y.id = e.academic_year_id
	JOIN classes c ON c.id = e.class_id
`

const examSelect = `
	SELECT
		e.id,
		e.academic_year_id,
		y.academic_year,
		e.class_id,
		c.name,
		e.title,
		e.exam_type,
		e.start_date,
		e.status,
		e.result_status,
		e.result_published_at,
		e.created_at,
		e.updated_at
` + examFrom

func scanExam(s rowScanner, e *models.Exam) error {
	return s.Scan(
		&e.ID,
		&e.AcademicYearID,
		&e.AcademicYearName,
		&e.ClassID,
		&e.ClassName,
		&e.Title,
		&e.ExamType,
		&e.StartDate,
		&e.Status,
		&e.ResultStatus,
		&e.ResultPublishedAt,
		&e.CreatedAt,
		&e.UpdatedAt,
	)
}

func (c *ExamController) loadExam(r *http.Request, id int64) (models.Exam, error) {
	var e models.Exam
	err := scanExam(c.DB.QueryRowContext(r.Context(), examSelect+` WHERE e.id = ?`, id), &e)
	return e, err
}

func (c *ExamController) loadExamForAccess(w http.ResponseWriter, r *http.Request, id int64) (models.Exam, bool) {
	e, err := c.loadExam(r, id)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "exam not found")
		return e, false
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch exam")
		return e, false
	}
	if err := requireClassAccess(r.Context(), c.DB, middleware.ID(r), middleware.Role(r), e.ClassID); err != nil {
		writeHTTPError(w, err)
		return e, false
	}
	return e, true
}

func cleanTitle(v string) (string, error) {
	t := strings.TrimSpace(v)
	if t == "" {
		return "", errors.New("title is required")
	}
	if len([]rune(t)) > 150 {
		return "", errors.New("title must not exceed 150 characters")
	}
	return t, nil
}

func (c *ExamController) GetAll(w http.ResponseWriter, r *http.Request) {
	params := utils.GetQueryParams(r, c.Cfg.PaginationLimit)
	qb := utils.NewQueryBuilder()

	for _, f := range []struct{ key, column string }{
		{"academic_year_id", "e.academic_year_id"},
		{"class_id", "e.class_id"},
	} {
		if !addIDFilter(w, r, qb, f.key, f.column) {
			return
		}
	}

	for _, f := range []struct {
		key, column string
		valid       func(int) bool
	}{
		{"status", "e.status", func(v int) bool { return v >= 1 && v <= 3 }},
		{"result_status", "e.result_status", func(v int) bool { return v == 1 || v == 2 }},
		{"exam_type", "e.exam_type", func(v int) bool { return v >= 1 }},
	} {
		v := strings.TrimSpace(r.URL.Query().Get(f.key))
		if v == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || !f.valid(n) {
			utils.Error(w, http.StatusBadRequest, "invalid "+f.key)
			return
		}
		qb.Add(f.column+" = ?", n)
	}

	if params.Search != "" {
		qb.Add("e.title LIKE ?", "%"+params.Search+"%")
	}
	addTeacherScope(r, qb, "e.class_id")

	allowedSort := map[string]string{
		"id":         "e.id",
		"title":      "e.title",
		"start_date": "e.start_date",
		"class_id":   "e.class_id",
		"created_at": "e.created_at",
	}

	where := qb.Where()

	var total int
	if err := c.DB.QueryRowContext(r.Context(),
		`SELECT COUNT(*) `+examFrom+where, qb.Args...).Scan(&total); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to count exams")
		return
	}

	orderBy := utils.GetOrder(params.Sort, params.Order, allowedSort, "e.id")
	args := append(append([]any{}, qb.Args...), params.Limit, params.Offset)

	rows, err := c.DB.QueryContext(r.Context(),
		examSelect+where+orderBy+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch exams")
		return
	}
	defer rows.Close()

	items := make([]models.Exam, 0)
	for rows.Next() {
		var e models.Exam
		if err := scanExam(rows, &e); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to read exams")
			return
		}
		items = append(items, e)
	}
	if err := rows.Err(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to read exams")
		return
	}

	utils.Success(w, http.StatusOK, "exams fetched successfully", map[string]any{
		"exams":      items,
		"pagination": utils.CalculatePagination(params.Page, params.Limit, total),
	})
}

func (c *ExamController) GetByID(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}
	e, ok := c.loadExamForAccess(w, r, id)
	if !ok {
		return
	}
	utils.Success(w, http.StatusOK, "exam fetched successfully", e)
}

func (c *ExamController) Create(w http.ResponseWriter, r *http.Request) {
	var req models.ExamCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	title, err := cleanTitle(req.Title)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.ClassID <= 0 {
		utils.Error(w, http.StatusBadRequest, "class_id is required")
		return
	}
	examType := 1
	if req.ExamType != nil {
		if *req.ExamType < 1 || *req.ExamType > 255 {
			utils.Error(w, http.StatusBadRequest, "exam_type must be between 1 and 255")
			return
		}
		examType = *req.ExamType
	}
	if req.StartDate != nil && *req.StartDate <= 0 {
		utils.Error(w, http.StatusBadRequest, "invalid start_date")
		return
	}

	ctx := r.Context()
	yearID, err := resolveAcademicYear(ctx, c.DB, req.AcademicYearID)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	if err := requireActiveClass(ctx, c.DB, req.ClassID); err != nil {
		writeHTTPError(w, err)
		return
	}

	now := time.Now().Unix()
	res, err := c.DB.ExecContext(ctx,
		`INSERT INTO exams
			(academic_year_id, class_id, title, exam_type, start_date,
			 status, result_status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		yearID, req.ClassID, title, examType, req.StartDate,
		config.StatusActive, config.ResultUnpublished, now, now,
	)
	if err != nil {
		if _, dup := isDuplicate(err); dup {
			utils.Error(w, http.StatusConflict, "an exam with this title already exists for this class and year")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "failed to create exam")
		return
	}

	id, err := res.LastInsertId()
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to create exam")
		return
	}

	e, err := c.loadExam(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "exam created but could not be loaded")
		return
	}
	utils.Success(w, http.StatusCreated, "exam created successfully", e)
}

func (c *ExamController) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}

	var req models.ExamUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	sets := []string{}
	args := []any{}

	if req.Title != nil {
		title, err := cleanTitle(*req.Title)
		if err != nil {
			utils.Error(w, http.StatusBadRequest, err.Error())
			return
		}
		sets = append(sets, "title = ?")
		args = append(args, title)
	}
	if req.ExamType != nil {
		if *req.ExamType < 1 || *req.ExamType > 255 {
			utils.Error(w, http.StatusBadRequest, "exam_type must be between 1 and 255")
			return
		}
		sets = append(sets, "exam_type = ?")
		args = append(args, *req.ExamType)
	}
	if req.StartDate != nil {
		if *req.StartDate < 0 {
			utils.Error(w, http.StatusBadRequest, "invalid start_date")
			return
		}
		sets = append(sets, "start_date = ?")
		args = append(args, nullIfZero(req.StartDate))
	}
	if len(sets) == 0 {
		utils.Error(w, http.StatusBadRequest, "nothing to update")
		return
	}

	sets = append(sets, "updated_at = ?")
	args = append(args, time.Now().Unix(), id)

	res, err := c.DB.ExecContext(r.Context(),
		`UPDATE exams SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	if err != nil {
		if _, dup := isDuplicate(err); dup {
			utils.Error(w, http.StatusConflict, "an exam with this title already exists for this class and year")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "failed to update exam")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := c.loadExam(r, id); errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusNotFound, "exam not found")
			return
		}
	}

	e, err := c.loadExam(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load updated exam")
		return
	}
	utils.Success(w, http.StatusOK, "exam updated successfully", e)
}

func (c *ExamController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}

	var req models.ExamStatusRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Status < 1 || req.Status > 3 {
		utils.Error(w, http.StatusBadRequest, "status must be 1, 2 or 3")
		return
	}

	res, err := c.DB.ExecContext(r.Context(),
		`UPDATE exams SET status = ?, updated_at = ? WHERE id = ?`,
		req.Status, time.Now().Unix(), id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update exam status")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := c.loadExam(r, id); errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusNotFound, "exam not found")
			return
		}
	}

	e, err := c.loadExam(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load updated exam")
		return
	}
	utils.Success(w, http.StatusOK, "exam status updated successfully", e)
}

func (c *ExamController) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}

	res, err := c.DB.ExecContext(r.Context(), `DELETE FROM exams WHERE id = ?`, id)
	if err != nil {
		if isForeignKeyRestrict(err) {
			utils.Error(w, http.StatusConflict,
				"exam has subjects, marks or results and cannot be deleted; set its status to inactive instead")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "failed to delete exam")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		utils.Error(w, http.StatusNotFound, "exam not found")
		return
	}
	utils.Success(w, http.StatusOK, "exam deleted successfully", nil)
}

func (c *ExamController) Publish(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}

	var count int
	if err := c.DB.QueryRowContext(r.Context(),
		`SELECT COUNT(*) FROM exam_final_results WHERE exam_id = ?`, id).Scan(&count); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to check final results")
		return
	}
	if count == 0 {
		utils.Error(w, http.StatusConflict, "generate the final results before publishing")
		return
	}

	c.setResultStatus(w, r, id, config.ResultPublished)
}

func (c *ExamController) Unpublish(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}
	c.setResultStatus(w, r, id, config.ResultUnpublished)
}

func (c *ExamController) setResultStatus(w http.ResponseWriter, r *http.Request, id int64, status int) {
	now := time.Now().Unix()
	var publishedAt any
	if status == config.ResultPublished {
		publishedAt = now
	}

	res, err := c.DB.ExecContext(r.Context(),
		`UPDATE exams SET result_status = ?, result_published_at = ?, updated_at = ? WHERE id = ?`,
		status, publishedAt, now, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update result status")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := c.loadExam(r, id); errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusNotFound, "exam not found")
			return
		}
	}

	e, err := c.loadExam(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load exam")
		return
	}
	msg := "results published successfully"
	if status == config.ResultUnpublished {
		msg = "results unpublished successfully"
	}
	utils.Success(w, http.StatusOK, msg, e)
}

const examSubjectSelect = `
	SELECT
		es.id,
		es.exam_id,
		es.academic_year_id,
		es.class_id,
		es.subject_id,
		sub.name,
		sub.group_id,
		es.written_full_marks,
		es.written_pass_marks,
		es.mcq_full_marks,
		es.mcq_pass_marks,
		es.practical_full_marks,
		es.practical_pass_marks,
		es.status,
		es.created_at,
		es.updated_at
	FROM exam_subjects es
	JOIN subjects sub ON sub.id = es.subject_id
`

func scanExamSubject(s rowScanner, x *models.ExamSubject) error {
	return s.Scan(
		&x.ID,
		&x.ExamID,
		&x.AcademicYearID,
		&x.ClassID,
		&x.SubjectID,
		&x.SubjectName,
		&x.SubjectGroupID,
		&x.WrittenFullMarks,
		&x.WrittenPassMarks,
		&x.McqFullMarks,
		&x.McqPassMarks,
		&x.PracticalFullMarks,
		&x.PracticalPassMarks,
		&x.Status,
		&x.CreatedAt,
		&x.UpdatedAt,
	)
}

func (c *ExamController) listSubjects(r *http.Request, examID int64) ([]models.ExamSubject, error) {
	rows, err := c.DB.QueryContext(r.Context(),
		examSubjectSelect+` WHERE es.exam_id = ? ORDER BY es.id ASC`, examID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]models.ExamSubject, 0)
	for rows.Next() {
		var x models.ExamSubject
		if err := scanExamSubject(rows, &x); err != nil {
			return nil, err
		}
		items = append(items, x)
	}
	return items, rows.Err()
}

func (c *ExamController) GetSubjects(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}
	if _, ok := c.loadExamForAccess(w, r, id); !ok {
		return
	}

	items, err := c.listSubjects(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch exam subjects")
		return
	}
	utils.Success(w, http.StatusOK, "exam subjects fetched successfully",
		map[string]any{"subjects": items})
}

func validateMarksPair(label string, full, pass float64) error {
	f, p := cents(full), cents(pass)
	if f < 0 || p < 0 {
		return fmt.Errorf("%s marks cannot be negative", label)
	}
	if f > 100000 {
		return fmt.Errorf("%s full marks must not exceed 1000", label)
	}
	if p > f {
		return fmt.Errorf("%s pass marks cannot exceed full marks", label)
	}
	return nil
}

func (c *ExamController) SaveSubjects(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}

	var req models.ExamSubjectsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.Subjects) == 0 {
		utils.Error(w, http.StatusBadRequest, "subjects are required")
		return
	}
	if len(req.Subjects) > maxExamSubjects {
		utils.Error(w, http.StatusBadRequest, fmt.Sprintf("at most %d subjects per request", maxExamSubjects))
		return
	}

	seen := make(map[int64]bool, len(req.Subjects))
	for _, s := range req.Subjects {
		if s.SubjectID <= 0 {
			utils.Error(w, http.StatusBadRequest, "every subject needs a valid subject_id")
			return
		}
		if seen[s.SubjectID] {
			utils.Error(w, http.StatusBadRequest, fmt.Sprintf("subject %d is listed more than once", s.SubjectID))
			return
		}
		seen[s.SubjectID] = true

		for _, p := range []struct {
			label      string
			full, pass float64
		}{
			{"written", s.WrittenFullMarks, s.WrittenPassMarks},
			{"mcq", s.McqFullMarks, s.McqPassMarks},
			{"practical", s.PracticalFullMarks, s.PracticalPassMarks},
		} {
			if err := validateMarksPair(p.label, p.full, p.pass); err != nil {
				utils.Error(w, http.StatusBadRequest, fmt.Sprintf("subject %d: %s", s.SubjectID, err.Error()))
				return
			}
		}
		if cents(s.WrittenFullMarks)+cents(s.McqFullMarks)+cents(s.PracticalFullMarks) <= 0 {
			utils.Error(w, http.StatusBadRequest,
				fmt.Sprintf("subject %d: at least one full marks value must be greater than 0", s.SubjectID))
			return
		}
		if s.Status != nil && (*s.Status < 1 || *s.Status > 3) {
			utils.Error(w, http.StatusBadRequest, "status must be 1, 2 or 3")
			return
		}
	}

	exam, ok := c.loadExamForAccess(w, r, id)
	if !ok {
		return
	}
	if exam.ResultStatus == config.ResultPublished {
		utils.Error(w, http.StatusConflict, "results are published; unpublish before changing subjects")
		return
	}

	ctx := r.Context()
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to save exam subjects")
		return
	}
	defer tx.Rollback()

	now := time.Now().Unix()
	for _, s := range req.Subjects {
		var subjectStatus int
		err := tx.QueryRowContext(ctx,
			`SELECT status FROM subjects WHERE id = ? AND class_id = ?`,
			s.SubjectID, exam.ClassID).Scan(&subjectStatus)
		if errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusBadRequest,
				fmt.Sprintf("subject %d does not belong to this exam's class", s.SubjectID))
			return
		}
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to validate subject")
			return
		}
		if subjectStatus != config.StatusActive {
			utils.Error(w, http.StatusBadRequest, fmt.Sprintf("subject %d is not active", s.SubjectID))
			return
		}

		status := config.StatusActive
		if s.Status != nil {
			status = *s.Status
		}

		if _, err := tx.ExecContext(ctx,
			`INSERT INTO exam_subjects
				(exam_id, academic_year_id, class_id, subject_id,
				 written_full_marks, written_pass_marks,
				 mcq_full_marks, mcq_pass_marks,
				 practical_full_marks, practical_pass_marks,
				 status, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE
				written_full_marks = VALUES(written_full_marks),
				written_pass_marks = VALUES(written_pass_marks),
				mcq_full_marks = VALUES(mcq_full_marks),
				mcq_pass_marks = VALUES(mcq_pass_marks),
				practical_full_marks = VALUES(practical_full_marks),
				practical_pass_marks = VALUES(practical_pass_marks),
				status = VALUES(status),
				updated_at = VALUES(updated_at)`,
			id, exam.AcademicYearID, exam.ClassID, s.SubjectID,
			s.WrittenFullMarks, s.WrittenPassMarks,
			s.McqFullMarks, s.McqPassMarks,
			s.PracticalFullMarks, s.PracticalPassMarks,
			status, now, now,
		); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to save exam subjects")
			return
		}
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to save exam subjects")
		return
	}

	items, err := c.listSubjects(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "subjects saved but could not be loaded")
		return
	}
	utils.Success(w, http.StatusOK, "exam subjects saved successfully",
		map[string]any{"subjects": items})
}

func (c *ExamController) DeleteSubject(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam subject")
	if !ok {
		return
	}

	var examID int64
	err := c.DB.QueryRowContext(r.Context(),
		`SELECT exam_id FROM exam_subjects WHERE id = ?`, id).Scan(&examID)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "exam subject not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load exam subject")
		return
	}

	exam, ok := c.loadExamForAccess(w, r, examID)
	if !ok {
		return
	}
	if exam.ResultStatus == config.ResultPublished {
		utils.Error(w, http.StatusConflict, "results are published; unpublish before changing subjects")
		return
	}

	if _, err := c.DB.ExecContext(r.Context(), `DELETE FROM exam_subjects WHERE id = ?`, id); err != nil {
		if isForeignKeyRestrict(err) {
			utils.Error(w, http.StatusConflict,
				"marks already exist for this subject; set its status to inactive instead")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "failed to delete exam subject")
		return
	}
	utils.Success(w, http.StatusOK, "exam subject deleted successfully", nil)
}
