package controllers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"school-backend-api/config"
	"school-backend-api/middleware"
	"school-backend-api/models"
	"school-backend-api/utils"
)

const (
	maxExamSubjects    = 50
	examRoutinesFolder = "exam-routines"
)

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
`

const examSelect = `
	SELECT
		e.id,
		e.academic_year_id,
		y.academic_year,
		e.title,
		e.exam_type,
		e.start_date,
		e.status,
		e.result_status,
		e.routine,
		e.created_at,
		e.updated_at
` + examFrom

func scanExam(s rowScanner, e *models.Exam) error {
	return s.Scan(
		&e.ID,
		&e.AcademicYearID,
		&e.AcademicYearName,
		&e.Title,
		&e.ExamType,
		&e.StartDate,
		&e.Status,
		&e.ResultStatus,
		&e.Routine,
		&e.CreatedAt,
		&e.UpdatedAt,
	)
}

func (c *ExamController) loadExam(r *http.Request, id int64) (models.Exam, error) {
	var e models.Exam
	err := scanExam(c.DB.QueryRowContext(r.Context(), examSelect+` WHERE e.id = ?`, id), &e)
	return e, err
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
	scope := utils.NewQueryBuilder()
	scope.Add("ec.exam_id = e.id")
	if !addIDFilter(w, r, scope, "class_id", "ec.class_id") {
		return
	}
	addTeacherScope(r, scope, "ec", "", false)
	if len(scope.Args) > 0 {
		qb.Add("EXISTS (SELECT 1 FROM exam_classes ec"+scope.Where()+")", scope.Args...)
	}

	allowedSort := map[string]string{
		"id":         "e.id",
		"title":      "e.title",
		"start_date": "e.start_date",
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
	e, err := c.loadExam(r, id)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "exam not found")
		return
	}
	if err == nil {
		e.Classes, err = c.listExamClasses(r, c.DB, id, 0)
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch exam")
		return
	}
	if len(e.Classes) == 0 && middleware.Role(r) == config.AdminRoleTeacher {
		utils.Error(w, http.StatusForbidden, "you do not have access to this exam")
		return
	}
	utils.Success(w, http.StatusOK, "exam fetched successfully", e)
}

func (c *ExamController) Create(w http.ResponseWriter, r *http.Request) {
	var req models.ExamCreateRequest
	header, ok := c.decodeExamForm(w, r, &req)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if !ok {
		return
	}

	title, err := cleanTitle(req.Title)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.ClassID < 0 {
		utils.Error(w, http.StatusBadRequest, "invalid class_id")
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
	routine, err := c.saveExamRoutine(header)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	committed := false
	defer func() {
		if !committed {
			c.removeExamRoutine(routine)
		}
	}()

	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to create exam")
		return
	}
	defer tx.Rollback()

	now := time.Now().Unix()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO exams
			(academic_year_id, title, exam_type, start_date, routine,
			 status, result_status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		yearID, title, examType, req.StartDate, routine,
		config.StatusActive, config.ResultUnpublished, now, now,
	)
	if err != nil {
		if _, dup := isDuplicate(err); dup {
			utils.Error(w, http.StatusConflict, "an exam with this title already exists for this academic year")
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

	if req.ClassID > 0 {
		if err := insertExamClass(ctx, tx, id, yearID, models.ExamClassRequest{ClassID: req.ClassID}); err != nil {
			writeHTTPError(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to create exam")
		return
	}
	committed = true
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
	header, ok := c.decodeExamForm(w, r, &req)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if !ok {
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
	if len(sets) == 0 && header == nil {
		utils.Error(w, http.StatusBadRequest, "nothing to update")
		return
	}
	routine, err := c.saveExamRoutine(header)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	committed := false
	defer func() {
		if !committed {
			c.removeExamRoutine(routine)
		}
	}()
	ctx := r.Context()
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	defer tx.Rollback()

	previous, err := lockExamRoutine(ctx, tx, id)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	if routine != nil {
		sets = append(sets, "routine = ?")
		args = append(args, routine)
	}
	sets = append(sets, "updated_at = ?")
	args = append(args, time.Now().Unix(), id)
	if _, err := tx.ExecContext(ctx, `UPDATE exams SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
		if _, dup := isDuplicate(err); dup {
			utils.Error(w, http.StatusConflict, "an exam with this title already exists for this academic year")
			return
		}
		writeHTTPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeHTTPError(w, err)
		return
	}
	committed = true
	if routine != nil {
		c.removeExamRoutine(previous)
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

	ctx := r.Context()
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	defer tx.Rollback()
	routine, err := lockExamRoutine(ctx, tx, id)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM exams WHERE id = ?`, id); err != nil {
		if isForeignKeyRestrict(err) {
			utils.Error(w, http.StatusConflict, "exam has assigned classes and cannot be deleted")
			return
		}
		writeHTTPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeHTTPError(w, err)
		return
	}
	c.removeExamRoutine(routine)

	utils.Success(w, http.StatusOK, "exam deleted successfully", nil)
}

func (c *ExamController) Publish(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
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
	tx, err := c.DB.BeginTx(r.Context(), nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update result status")
		return
	}
	defer tx.Rollback()
	if _, _, _, err := lockExam(r.Context(), tx, id); err != nil {
		writeHTTPError(w, err)
		return
	}
	if status == config.ResultPublished {
		var count int
		err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM exam_final_results fr
    JOIN exam_classes ec ON ec.id = fr.exam_class_id
    WHERE ec.exam_id = ? AND ec.status = ?`, id, config.StatusActive).Scan(&count)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to check final results")
			return
		}
		if count == 0 {
			utils.Error(w, http.StatusConflict, "generate the final results before publishing")
			return
		}
	}
	if _, err := tx.ExecContext(r.Context(), `UPDATE exams SET result_status = ?, updated_at = ? WHERE id = ?`,
		status, time.Now().Unix(), id); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update result status")
		return
	}
	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update result status")
		return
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
		ec.exam_id,
 es.exam_class_id,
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
 JOIN exam_classes ec ON ec.id = es.exam_class_id
	JOIN subjects sub ON sub.id = es.subject_id
`

func scanExamSubject(s rowScanner, x *models.ExamSubject) error {
	return s.Scan(
		&x.ID,
		&x.ExamID,
		&x.ExamClassID,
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

func (c *ExamController) listSubjects(r *http.Request, scopeID int64) ([]models.ExamSubject, error) {
	qb := utils.NewQueryBuilder()
	qb.Add("es.exam_class_id = ?", scopeID)
	addTeacherScope(r, qb, "ec", "es.subject_id", false)
	rows, err := c.DB.QueryContext(r.Context(),
		examSubjectSelect+qb.Where()+` ORDER BY es.id ASC`, qb.Args...)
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
	scope, ok := c.examClassForRequest(w, r, c.DB, id)
	if !ok {
		return
	}
	items, err := c.listSubjects(r, scope.ID)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch exam subjects")
		return
	}
	utils.Success(w, http.StatusOK, "exam subjects fetched successfully",
		map[string]any{"subjects": items})
}

func validateMarksPair(label string, full, pass float64) error {
	f, p := cents(full), cents(pass)
	if full < 0 || pass < 0 {
		return fmt.Errorf("%s marks cannot be negative", label)
	}
	if full > 1000 {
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

	ctx := r.Context()
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to save exam subjects")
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

	now := time.Now().Unix()
	for _, s := range req.Subjects {
		var subjectStatus int
		var groupID *int64
		err := tx.QueryRowContext(ctx,
			`SELECT status, group_id FROM subjects WHERE id = ? AND class_id = ?`,
			s.SubjectID, scope.ClassID).Scan(&subjectStatus, &groupID)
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

		if groupID != nil && keyOf(scope.GroupID) != *groupID {
			utils.Error(w, http.StatusBadRequest, fmt.Sprintf("subject %d belongs to a different group", s.SubjectID))
			return
		}

		status := config.StatusActive
		if s.Status != nil {
			status = *s.Status
		}

		if _, err := tx.ExecContext(ctx,
			`INSERT INTO exam_subjects
				(exam_class_id, academic_year_id, class_id, subject_id,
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
			scope.ID, scope.AcademicYearID, scope.ClassID, s.SubjectID,
			s.WrittenFullMarks, s.WrittenPassMarks,
			s.McqFullMarks, s.McqPassMarks,
			s.PracticalFullMarks, s.PracticalPassMarks,
			status, now, now,
		); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to save exam subjects")
			return
		}
		if err := refreshSubjectGrades(ctx, tx, scope.ID, s, middleware.ID(r), now); err != nil {
			writeHTTPError(w, err)
			return
		}
	}

	if err := invalidateFinalResults(ctx, tx, scope.ID); err != nil {
		writeHTTPError(w, err)
		return
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to save exam subjects")
		return
	}

	items, err := c.listSubjects(r, scope.ID)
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

	ctx := r.Context()
	var examID, scopeID int64
	err := c.DB.QueryRowContext(ctx,
		`SELECT ec.exam_id, ec.id FROM exam_subjects es JOIN exam_classes ec ON ec.id = es.exam_class_id WHERE es.id = ?`,
		id).Scan(&examID, &scopeID)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "exam subject not found")
		return
	}
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	defer tx.Rollback()
	if _, _, ok := lockUnpublishedExam(w, r, tx, examID); !ok {
		return
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM exam_subjects WHERE id = ?`, id)
	if isForeignKeyRestrict(err) {
		utils.Error(w, http.StatusConflict, "marks already exist for this subject; set its status to inactive instead")
		return
	}
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		utils.Error(w, http.StatusNotFound, "exam subject not found")
		return
	}
	if err := invalidateFinalResults(ctx, tx, scopeID); err != nil {
		writeHTTPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeHTTPError(w, err)
		return
	}
	utils.Success(w, http.StatusOK, "exam subject deleted successfully", nil)
}

func (c *ExamController) decodeExamForm(w http.ResponseWriter, r *http.Request, dst any) (*multipart.FileHeader, bool) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "multipart/form-data" {
		return nil, decodeJSON(w, r, dst)
	}

	r.Body = http.MaxBytesReader(w, r.Body, c.maxRoutineBytes()+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			utils.Error(w, http.StatusRequestEntityTooLarge, "routine upload is too large")
		} else {
			utils.Error(w, http.StatusBadRequest, "invalid multipart form")
		}
		return nil, false
	}

	fields := make(map[string]any, len(r.MultipartForm.Value))
	for name, values := range r.MultipartForm.Value {
		if len(values) != 1 {
			utils.Error(w, http.StatusBadRequest, "each field may appear only once")
			return nil, false
		}
		switch name {
		case "title":
			fields[name] = values[0]
		case "academic_year_id", "class_id", "exam_type", "start_date":
			n, err := strconv.ParseInt(strings.TrimSpace(values[0]), 10, 64)
			if err != nil {
				utils.Error(w, http.StatusBadRequest, "invalid "+name)
				return nil, false
			}
			fields[name] = n
		default:
			utils.Error(w, http.StatusBadRequest, "unexpected form field: "+name)
			return nil, false
		}
	}
	data, err := json.Marshal(fields)
	if err != nil {
		writeHTTPError(w, err)
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		utils.Error(w, http.StatusBadRequest, "invalid exam fields")
		return nil, false
	}

	routines := r.MultipartForm.File["routine"]
	if len(routines) > 1 || len(r.MultipartForm.File) > 1 ||
		(len(r.MultipartForm.File) != 0 && len(routines) == 0) {
		utils.Error(w, http.StatusBadRequest, "upload one file using the routine field")
		return nil, false
	}
	if len(routines) == 0 {
		return nil, true
	}
	return routines[0], true
}

func (c *ExamController) saveExamRoutine(h *multipart.FileHeader) (*string, error) {
	if h == nil {
		return nil, nil
	}
	if h.Size > c.maxRoutineBytes() {
		return nil, newHTTPError(http.StatusRequestEntityTooLarge, "routine file is too large")
	}
	if h.Size == 0 {
		return nil, newHTTPError(http.StatusBadRequest, "routine file is empty")
	}

	file, err := h.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	name, err := utils.SaveFile(file, h, c.Cfg.StoragePath, examRoutinesFolder)
	if errors.Is(err, utils.ErrInvalidUploadFile) {
		return nil, newHTTPError(http.StatusBadRequest, "routine must be a valid PDF, DOC, DOCX or supported image")
	}
	if err != nil {
		return nil, err
	}

	routine := path.Join(examRoutinesFolder, name)
	return &routine, nil
}

func (c *ExamController) maxRoutineBytes() int64 {
	mb := c.Cfg.MaxUploadMB
	if mb <= 0 {
		mb = 20
	}
	return int64(mb) << 20
}

func (c *ExamController) removeExamRoutine(routine *string) {
	if routine == nil {
		return
	}
	dir, name := path.Split(*routine)
	if dir != examRoutinesFolder+"/" {
		return
	}
	id, err := hex.DecodeString(strings.TrimSuffix(name, path.Ext(name)))
	if err == nil && len(id) == 16 {
		_ = utils.DeleteImage(c.Cfg.StoragePath, examRoutinesFolder, name)
	}
}

func lockExamRoutine(ctx context.Context, tx *sql.Tx, id int64) (*string, error) {
	var routine *string
	err := tx.QueryRowContext(ctx, `SELECT routine FROM exams WHERE id = ? FOR UPDATE`, id).Scan(&routine)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, newHTTPError(http.StatusNotFound, "exam not found")
	}
	return routine, err
}
