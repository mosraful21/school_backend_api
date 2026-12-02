package controllers

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"school-backend-api/config"
	"school-backend-api/models"
	"school-backend-api/utils"
)

const maxPromoteRecords = 500

type StudentHistoryController struct {
	DB  *sql.DB
	Cfg *config.Config
}

func NewStudentHistoryController(db *sql.DB, cfg *config.Config) *StudentHistoryController {
	return &StudentHistoryController{DB: db, Cfg: cfg}
}

const historyFrom = `
	FROM student_history h
	JOIN students s ON s.id = h.student_id
	JOIN academic_sessions y ON y.id = h.academic_year_id
	JOIN classes c ON c.id = h.class_id
	LEFT JOIN sections sec ON sec.id = h.section_id
	LEFT JOIN ` + "`groups`" + ` g ON g.id = h.group_id
`

const historySelect = `
	SELECT
		h.id,
		h.student_id,
		s.student_uid,
		s.name,
		h.academic_year_id,
		y.academic_year,
		h.class_id,
		c.name,
		h.section_id,
		sec.name,
		h.group_id,
		g.name,
		h.roll_number,
		h.status,
		h.created_at,
		h.updated_at
` + historyFrom

func scanHistory(s rowScanner, h *models.StudentHistory) error {
	return s.Scan(
		&h.ID,
		&h.StudentID,
		&h.StudentUID,
		&h.StudentName,
		&h.AcademicYearID,
		&h.AcademicYearName,
		&h.ClassID,
		&h.ClassName,
		&h.SectionID,
		&h.SectionName,
		&h.GroupID,
		&h.GroupName,
		&h.RollNumber,
		&h.Status,
		&h.CreatedAt,
		&h.UpdatedAt,
	)
}

func validHistoryStatus(v int) bool {
	return v >= config.HistoryActive && v <= config.HistoryLeft
}

func parseID(w http.ResponseWriter, r *http.Request, what string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Error(w, http.StatusBadRequest, "invalid "+what+" id")
		return 0, false
	}
	return id, true
}

func nullIfZero(v *int64) *int64 {
	if v == nil || *v == 0 {
		return nil
	}
	return v
}

func (c *StudentHistoryController) load(r *http.Request, id int64) (models.StudentHistory, error) {
	var h models.StudentHistory
	err := scanHistory(
		c.DB.QueryRowContext(r.Context(), historySelect+` WHERE h.id = ?`, id), &h)
	return h, err
}

func (c *StudentHistoryController) GetAll(w http.ResponseWriter, r *http.Request) {
	params := utils.GetQueryParams(r, c.Cfg.PaginationLimit)
	qb := utils.NewQueryBuilder()
	query := r.URL.Query()

	filters := []struct{ key, column string }{
		{"student_id", "h.student_id"},
		{"class_id", "h.class_id"},
		{"section_id", "h.section_id"},
		{"group_id", "h.group_id"},
		{"academic_year_id", "h.academic_year_id"},
	}
	for _, f := range filters {
		v := strings.TrimSpace(query.Get(f.key))
		if v == "" {
			continue
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			utils.Error(w, http.StatusBadRequest, "invalid "+f.key)
			return
		}
		qb.Add(f.column+" = ?", n)
	}

	if v := strings.TrimSpace(query.Get("status")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || !validHistoryStatus(n) {
			utils.Error(w, http.StatusBadRequest, "invalid status")
			return
		}
		qb.Add("h.status = ?", n)
	}

	if params.Search != "" {
		search := "%" + params.Search + "%"
		qb.Add("(s.name LIKE ? OR s.student_uid LIKE ? OR h.roll_number LIKE ?)", search, search, search)
	}

	allowedSort := map[string]string{
		"id":          "h.id",
		"roll_number": "h.roll_number",
		"student_id":  "h.student_id",
		"class_id":    "h.class_id",
		"status":      "h.status",
		"created_at":  "h.created_at",
	}

	where := qb.Where()

	var total int
	if err := c.DB.QueryRowContext(r.Context(),
		`SELECT COUNT(*) `+historyFrom+where, qb.Args...).Scan(&total); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to count student history")
		return
	}

	orderBy := utils.GetOrder(params.Sort, params.Order, allowedSort, "h.id")
	args := append(append([]any{}, qb.Args...), params.Limit, params.Offset)

	rows, err := c.DB.QueryContext(r.Context(),
		historySelect+where+orderBy+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch student history")
		return
	}
	defer rows.Close()

	items := make([]models.StudentHistory, 0)
	for rows.Next() {
		var h models.StudentHistory
		if err := scanHistory(rows, &h); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to read student history")
			return
		}
		items = append(items, h)
	}
	if err := rows.Err(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to read student history")
		return
	}

	utils.Success(w, http.StatusOK, "student history fetched successfully",
		map[string]any{
			"student_history": items,
			"pagination":      utils.CalculatePagination(params.Page, params.Limit, total),
		})
}

func (c *StudentHistoryController) GetByID(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "student history")
	if !ok {
		return
	}

	h, err := c.load(r, id)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "student history not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch student history")
		return
	}
	utils.Success(w, http.StatusOK, "student history fetched successfully", h)
}

func (c *StudentHistoryController) Create(w http.ResponseWriter, r *http.Request) {
	var req models.StudentHistoryCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	if req.StudentID <= 0 {
		utils.Error(w, http.StatusBadRequest, "student_id is required")
		return
	}
	if req.ClassID <= 0 {
		utils.Error(w, http.StatusBadRequest, "class_id is required")
		return
	}
	roll, err := cleanRoll(req.RollNumber)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := optionalID(req.SectionID, "section_id"); err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := optionalID(req.GroupID, "group_id"); err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx := r.Context()
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to create student history")
		return
	}
	defer tx.Rollback()

	yearID, err := resolveAcademicYear(ctx, tx, req.AcademicYearID)
	if err != nil {
		writeHTTPError(w, err)
		return
	}

	id, err := insertHistory(ctx, tx, historyInput{
		StudentID: req.StudentID,
		YearID:    yearID,
		ClassID:   req.ClassID,
		SectionID: req.SectionID,
		GroupID:   req.GroupID,
		Roll:      roll,
	}, time.Now().Unix())
	if err != nil {
		writeHTTPError(w, err)
		return
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to create student history")
		return
	}

	h, err := c.load(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "student history created but could not be loaded")
		return
	}
	utils.Success(w, http.StatusCreated, "student history created successfully", h)
}

func (c *StudentHistoryController) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "student history")
	if !ok {
		return
	}

	var req models.StudentHistoryUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.ClassID == nil && req.SectionID == nil && req.GroupID == nil && req.RollNumber == nil {
		utils.Error(w, http.StatusBadRequest, "nothing to update")
		return
	}

	ctx := r.Context()
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update student history")
		return
	}
	defer tx.Rollback()

	var (
		classID   int64
		sectionID sql.NullInt64
		groupID   sql.NullInt64
		roll      int
	)
	err = tx.QueryRowContext(ctx,
		`SELECT class_id, section_id, group_id, roll_number
		 FROM student_history WHERE id = ? FOR UPDATE`, id,
	).Scan(&classID, &sectionID, &groupID, &roll)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "student history not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load student history")
		return
	}

	newClass := classID
	classChanged := false
	if req.ClassID != nil {
		if *req.ClassID <= 0 {
			utils.Error(w, http.StatusBadRequest, "invalid class_id")
			return
		}
		if *req.ClassID != classID {
			classChanged = true
			newClass = *req.ClassID
		}
	}

	var newSection, newGroup *int64
	if !classChanged {
		if sectionID.Valid {
			v := sectionID.Int64
			newSection = &v
		}
		if groupID.Valid {
			v := groupID.Int64
			newGroup = &v
		}
	}
	if req.SectionID != nil {
		if *req.SectionID < 0 {
			utils.Error(w, http.StatusBadRequest, "invalid section_id")
			return
		}
		newSection = nullIfZero(req.SectionID)
	}
	if req.GroupID != nil {
		if *req.GroupID < 0 {
			utils.Error(w, http.StatusBadRequest, "invalid group_id")
			return
		}
		newGroup = nullIfZero(req.GroupID)
	}

	newRoll := roll
	if req.RollNumber != nil {
		newRoll, err = cleanRoll(*req.RollNumber)
		if err != nil {
			utils.Error(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	if classChanged {
		if err := requireActiveClass(ctx, tx, newClass); err != nil {
			writeHTTPError(w, err)
			return
		}
	}
	if classChanged || req.SectionID != nil {
		if err := requireActiveSection(ctx, tx, newClass, newSection); err != nil {
			writeHTTPError(w, err)
			return
		}
	}
	if classChanged || req.GroupID != nil {
		if err := requireActiveGroup(ctx, tx, newClass, newGroup); err != nil {
			writeHTTPError(w, err)
			return
		}
	}

	_, err = tx.ExecContext(ctx,
		`UPDATE student_history
		 SET class_id = ?, section_id = ?, group_id = ?, roll_number = ?, updated_at = ?
		 WHERE id = ?`,
		newClass, newSection, newGroup, newRoll, time.Now().Unix(), id,
	)
	if err != nil {
		if _, dup := isDuplicate(err); dup {
			utils.Error(w, http.StatusConflict, "roll number already used in this class for this academic year")
			return
		}
		if isForeignKeyRestrict(err) {
			utils.Error(w, http.StatusConflict,
				"class cannot be changed because attendance or exam records exist; promote the student instead")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "failed to update student history")
		return
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update student history")
		return
	}

	h, err := c.load(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load updated student history")
		return
	}
	utils.Success(w, http.StatusOK, "student history updated successfully", h)
}

func (c *StudentHistoryController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "student history")
	if !ok {
		return
	}

	var req models.StudentHistoryStatusRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !validHistoryStatus(req.Status) {
		utils.Error(w, http.StatusBadRequest, "status must be 1 (active), 2 (completed) or 3 (left)")
		return
	}

	ctx := r.Context()
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update status")
		return
	}
	defer tx.Rollback()

	var studentID, yearID int64
	var current int
	err = tx.QueryRowContext(ctx,
		`SELECT student_id, academic_year_id, status
		 FROM student_history WHERE id = ? FOR UPDATE`, id,
	).Scan(&studentID, &yearID, &current)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "student history not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load student history")
		return
	}

	if req.Status == config.HistoryActive && current != config.HistoryActive {
		var lockedID int64
		if err := tx.QueryRowContext(ctx,
			`SELECT id FROM students WHERE id = ? FOR UPDATE`, studentID).Scan(&lockedID); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to lock student")
			return
		}

		var others int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM student_history
			 WHERE student_id = ? AND academic_year_id = ? AND status = ? AND id <> ?`,
			studentID, yearID, config.HistoryActive, id,
		).Scan(&others); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to check existing class record")
			return
		}
		if others > 0 {
			utils.Error(w, http.StatusConflict, "student already has an active class record for this academic year")
			return
		}
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE student_history SET status = ?, updated_at = ? WHERE id = ?`,
		req.Status, time.Now().Unix(), id,
	); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update status")
		return
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update status")
		return
	}

	h, err := c.load(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load updated student history")
		return
	}
	utils.Success(w, http.StatusOK, "student history status updated successfully", h)
}

func (c *StudentHistoryController) Promote(w http.ResponseWriter, r *http.Request) {
	var req models.StudentHistoryPromoteRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	if req.FromAcademicYearID <= 0 || req.FromClassID <= 0 ||
		req.ToAcademicYearID <= 0 || req.ToClassID <= 0 {
		utils.Error(w, http.StatusBadRequest,
			"from_academic_year_id, from_class_id, to_academic_year_id and to_class_id are required")
		return
	}
	if len(req.Records) == 0 {
		utils.Error(w, http.StatusBadRequest, "records are required")
		return
	}
	if len(req.Records) > maxPromoteRecords {
		utils.Error(w, http.StatusBadRequest, fmt.Sprintf("at most %d records per request", maxPromoteRecords))
		return
	}
	if err := optionalID(req.ToSectionID, "to_section_id"); err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := optionalID(req.ToGroupID, "to_group_id"); err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx := r.Context()
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to promote students")
		return
	}
	defer tx.Rollback()

	var exists int
	err = tx.QueryRowContext(ctx,
		`SELECT 1 FROM academic_sessions WHERE id = ?`, req.FromAcademicYearID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "source academic year not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load academic year")
		return
	}

	toYear, err := resolveAcademicYear(ctx, tx, &req.ToAcademicYearID)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	if err := requireActiveClass(ctx, tx, req.ToClassID); err != nil {
		writeHTTPError(w, err)
		return
	}

	now := time.Now().Unix()
	seen := make(map[int64]bool, len(req.Records))

	for _, rec := range req.Records {
		fail := func(err error) {
			var he *httpError
			if errors.As(err, &he) {
				utils.Error(w, he.status, fmt.Sprintf("student %d: %s", rec.StudentID, he.msg))
				return
			}
			utils.Error(w, http.StatusInternalServerError, "failed to promote students")
		}

		if rec.StudentID <= 0 {
			utils.Error(w, http.StatusBadRequest, "every record needs a valid student_id")
			return
		}
		if seen[rec.StudentID] {
			utils.Error(w, http.StatusBadRequest, fmt.Sprintf("student %d is listed more than once", rec.StudentID))
			return
		}
		seen[rec.StudentID] = true

		roll, err := cleanRoll(rec.RollNumber)
		if err != nil {
			fail(newHTTPError(http.StatusBadRequest, err.Error()))
			return
		}
		if err := optionalID(rec.SectionID, "section_id"); err != nil {
			fail(newHTTPError(http.StatusBadRequest, err.Error()))
			return
		}
		if err := optionalID(rec.GroupID, "group_id"); err != nil {
			fail(newHTTPError(http.StatusBadRequest, err.Error()))
			return
		}

		var oldID int64
		err = tx.QueryRowContext(ctx,
			`SELECT id FROM student_history
			 WHERE student_id = ? AND academic_year_id = ? AND class_id = ? AND status = ?
			 FOR UPDATE`,
			rec.StudentID, req.FromAcademicYearID, req.FromClassID, config.HistoryActive,
		).Scan(&oldID)
		if errors.Is(err, sql.ErrNoRows) {
			fail(newHTTPError(http.StatusBadRequest, "no active record in the source class"))
			return
		}
		if err != nil {
			fail(err)
			return
		}

		if _, err := tx.ExecContext(ctx,
			`UPDATE student_history SET status = ?, updated_at = ? WHERE id = ?`,
			config.HistoryCompleted, now, oldID,
		); err != nil {
			fail(err)
			return
		}

		sectionID, groupID := req.ToSectionID, req.ToGroupID
		if rec.SectionID != nil {
			sectionID = rec.SectionID
		}
		if rec.GroupID != nil {
			groupID = rec.GroupID
		}

		if _, err := insertHistory(ctx, tx, historyInput{
			StudentID: rec.StudentID,
			YearID:    toYear,
			ClassID:   req.ToClassID,
			SectionID: sectionID,
			GroupID:   groupID,
			Roll:      roll,
		}, now); err != nil {
			fail(err)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to promote students")
		return
	}

	utils.Success(w, http.StatusOK, "students promoted successfully",
		map[string]any{"promoted": len(req.Records)})
}
