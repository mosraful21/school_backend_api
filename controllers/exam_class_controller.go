package controllers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"school-backend-api/config"
	"school-backend-api/models"
	"school-backend-api/utils"
)

func lockExam(ctx context.Context, tx *sql.Tx, id int64) (yearID int64, status, resultStatus int, err error) {
	err = tx.QueryRowContext(ctx, `SELECT academic_year_id, status, result_status FROM exams WHERE id = ? FOR UPDATE`, id).
		Scan(&yearID, &status, &resultStatus)
	if errors.Is(err, sql.ErrNoRows) {
		err = newHTTPError(http.StatusNotFound, "exam not found")
	}
	return
}

func insertExamClass(ctx context.Context, tx *sql.Tx, examID, yearID int64, req models.ExamClassRequest) error {
	if req.ClassID <= 0 {
		return newHTTPError(http.StatusBadRequest, "class_id is required")
	}
	if err := requireActiveClass(ctx, tx, req.ClassID); err != nil {
		return err
	}
	if err := requireActiveSection(ctx, tx, req.ClassID, req.SectionID); err != nil {
		return err
	}
	if err := requireActiveGroup(ctx, tx, req.ClassID, req.GroupID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO exam_classes
   (exam_id, academic_year_id, class_id, section_id, group_id, created_at, updated_at)
   VALUES (?, ?, ?, ?, ?, UNIX_TIMESTAMP(), UNIX_TIMESTAMP())`,
		examID, yearID, req.ClassID, req.SectionID, req.GroupID)
	if _, dup := isDuplicate(err); dup {
		return newHTTPError(http.StatusConflict, "this class, section and group scope is already assigned")
	}
	return err
}

func (c *ExamController) listExamClasses(r *http.Request, q rowsQuerier, examID, scopeID int64) ([]models.ExamClass, error) {
	qb := utils.NewQueryBuilder()
	qb.Add("ec.exam_id = ?", examID)
	if scopeID != 0 {
		qb.Add("ec.id = ?", scopeID)
	}
	addTeacherScope(r, qb, "ec", "", false)
	rows, err := q.QueryContext(r.Context(), `SELECT ec.id, ec.exam_id, ec.academic_year_id, ec.class_id,
   cl.name, ec.section_id, ec.group_id, ec.status, ec.created_at, ec.updated_at
   FROM exam_classes ec JOIN classes cl ON cl.id = ec.class_id`+qb.Where()+` ORDER BY ec.id`, qb.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	scopes := make([]models.ExamClass, 0)
	for rows.Next() {
		var s models.ExamClass
		if err := rows.Scan(&s.ID, &s.ExamID, &s.AcademicYearID, &s.ClassID, &s.ClassName, &s.SectionID,
			&s.GroupID, &s.Status, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		scopes = append(scopes, s)
	}
	return scopes, rows.Err()
}

func (c *ExamController) examClassForRequest(w http.ResponseWriter, r *http.Request, q rowsQuerier, examID int64) (models.ExamClass, bool) {
	var scopeID int64
	if raw := r.URL.Query().Get("exam_class_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			utils.Error(w, http.StatusBadRequest, "invalid exam_class_id")
			return models.ExamClass{}, false
		}
		scopeID = id
	}
	scopes, err := c.listExamClasses(r, q, examID, scopeID)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load exam class")
		return models.ExamClass{}, false
	}
	switch len(scopes) {
	case 0:
		utils.Error(w, http.StatusNotFound, "exam class not found")
	case 1:
		return scopes[0], true
	default:
		utils.Error(w, http.StatusBadRequest, "exam_class_id is required for this exam")
	}
	return models.ExamClass{}, false
}

func (c *ExamController) AddClass(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}
	var req models.ExamClassRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	tx, err := c.DB.BeginTx(r.Context(), nil)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	defer tx.Rollback()
	yearID, _, ok := lockUnpublishedExam(w, r, tx, id)
	if !ok {
		return
	}
	if err := insertExamClass(r.Context(), tx, id, yearID, req); err != nil {
		writeHTTPError(w, err)
		return
	}
	scopes, err := c.listExamClasses(r, tx, id, 0)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeHTTPError(w, err)
		return
	}
	utils.Success(w, http.StatusCreated, "exam class added successfully", map[string]any{"classes": scopes})
}

func (c *ExamController) UpdateClassStatus(w http.ResponseWriter, r *http.Request) {
	c.changeClass(w, r, false)
}

func (c *ExamController) DeleteClass(w http.ResponseWriter, r *http.Request) {
	c.changeClass(w, r, true)
}

func (c *ExamController) changeClass(w http.ResponseWriter, r *http.Request, remove bool) {
	id, ok := parseID(w, r, "exam")
	if !ok {
		return
	}
	scopeID, err := strconv.ParseInt(chi.URLParam(r, "scopeID"), 10, 64)
	if err != nil || scopeID <= 0 {
		utils.Error(w, http.StatusBadRequest, "invalid exam_class_id")
		return
	}
	var req models.ExamStatusRequest
	if !remove {
		if !decodeJSON(w, r, &req) {
			return
		}
		if req.Status < 1 || req.Status > 3 {
			utils.Error(w, http.StatusBadRequest, "status must be 1, 2 or 3")
			return
		}
	}
	ctx := r.Context()
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	defer tx.Rollback()
	if _, _, ok := lockUnpublishedExam(w, r, tx, id); !ok {
		return
	}
	scopes, err := c.listExamClasses(r, tx, id, scopeID)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	if len(scopes) == 0 {
		utils.Error(w, http.StatusNotFound, "exam class not found")
		return
	}
	if remove {
		_, err = tx.ExecContext(ctx, `DELETE FROM exam_classes WHERE id = ?`, scopeID)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE exam_classes SET status = ?, updated_at = UNIX_TIMESTAMP() WHERE id = ?`,
			req.Status, scopeID)
	}
	if isForeignKeyRestrict(err) {
		utils.Error(w, http.StatusConflict, "exam class has subjects or results")
		return
	}
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeHTTPError(w, err)
		return
	}
	utils.Success(w, http.StatusOK, "exam class updated successfully", nil)
}

func lockUnpublishedExam(w http.ResponseWriter, r *http.Request, tx *sql.Tx, id int64) (int64, int, bool) {
	yearID, status, resultStatus, err := lockExam(r.Context(), tx, id)
	if err != nil {
		writeHTTPError(w, err)
		return 0, 0, false
	}
	if resultStatus == config.ResultPublished {
		utils.Error(w, http.StatusConflict, "unpublish results before changing exam setup or results")
		return 0, 0, false
	}
	return yearID, status, true
}

func invalidateFinalResults(ctx context.Context, tx *sql.Tx, scopeID int64) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM exam_final_results WHERE exam_class_id = ?`, scopeID)
	return err
}
