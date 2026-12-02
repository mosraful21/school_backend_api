package controllers

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"school-backend-api/config"
	"school-backend-api/middleware"
	"school-backend-api/models"
	"school-backend-api/utils"
)

const maxAttendanceRecords = 1000

type AttendanceController struct {
	DB  *sql.DB
	Cfg *config.Config
	loc *time.Location
}

func NewAttendanceController(db *sql.DB, cfg *config.Config) *AttendanceController {
	return &AttendanceController{DB: db, Cfg: cfg, loc: loadLocation(cfg)}
}

func addIDFilter(w http.ResponseWriter, r *http.Request, qb *utils.QueryBuilder, key, column string) bool {
	v := strings.TrimSpace(r.URL.Query().Get(key))
	if v == "" {
		return true
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		utils.Error(w, http.StatusBadRequest, "invalid "+key)
		return false
	}
	qb.Add(column+" = ?", n)
	return true
}

func (c *AttendanceController) addDateFilters(w http.ResponseWriter, r *http.Request, qb *utils.QueryBuilder, column string) bool {
	q := r.URL.Query()
	for _, f := range []struct{ key, op string }{{"date", "="}, {"from", ">="}, {"to", "<="}} {
		v := strings.TrimSpace(q.Get(f.key))
		if v == "" {
			continue
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			utils.Error(w, http.StatusBadRequest, "invalid "+f.key)
			return false
		}
		qb.Add(column+" "+f.op+" ?", startOfDay(c.loc, n))
	}
	return true
}

func addTeacherScope(r *http.Request, qb *utils.QueryBuilder, column string) {
	if middleware.Role(r) == config.AdminRoleTeacher {
		qb.Add(column+` IN (SELECT class_id FROM admin_class_access WHERE admin_id = ? AND status = ?)`,
			middleware.ID(r), config.StatusActive)
	}
}

func validAttendanceStatus(v int) bool {
	return v >= config.AttendancePresent && v <= config.AttendanceUnmarked
}

func cleanRemarks(v *string) (*string, error) {
	if v == nil {
		return nil, nil
	}
	t := strings.TrimSpace(*v)
	if t == "" {
		return nil, nil
	}
	if len([]rune(t)) > 255 {
		return nil, errors.New("remarks must not exceed 255 characters")
	}
	return &t, nil
}

func keyOf(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

const attendanceFrom = `
	FROM attendance a
	JOIN classes c ON c.id = a.class_id
	LEFT JOIN sections sec ON sec.id = a.section_id
	LEFT JOIN ` + "`groups`" + ` g ON g.id = a.group_id
`

const attendanceSelect = `
	SELECT
		a.id,
		a.academic_year_id,
		a.class_id,
		c.name,
		a.section_id,
		sec.name,
		a.group_id,
		g.name,
		a.attendance_date,
		a.status,
		a.created_by,
		a.updated_by,
		a.created_at,
		a.updated_at,
		(SELECT COUNT(*) FROM attendance_records r WHERE r.attendance_id = a.id),
		(SELECT COUNT(*) FROM attendance_records r WHERE r.attendance_id = a.id AND r.status = 1),
		(SELECT COUNT(*) FROM attendance_records r WHERE r.attendance_id = a.id AND r.status = 2),
		(SELECT COUNT(*) FROM attendance_records r WHERE r.attendance_id = a.id AND r.status = 3),
		(SELECT COUNT(*) FROM attendance_records r WHERE r.attendance_id = a.id AND r.status = 4),
		(SELECT COUNT(*) FROM attendance_records r WHERE r.attendance_id = a.id AND r.status = 5)
` + attendanceFrom

func scanAttendance(s rowScanner, a *models.Attendance) error {
	return s.Scan(
		&a.ID,
		&a.AcademicYearID,
		&a.ClassID,
		&a.ClassName,
		&a.SectionID,
		&a.SectionName,
		&a.GroupID,
		&a.GroupName,
		&a.AttendanceDate,
		&a.Status,
		&a.CreatedBy,
		&a.UpdatedBy,
		&a.CreatedAt,
		&a.UpdatedAt,
		&a.Total,
		&a.Present,
		&a.Absent,
		&a.Late,
		&a.Leave,
		&a.Unmarked,
	)
}

func (c *AttendanceController) loadSheet(r *http.Request, id int64) (models.Attendance, error) {
	var a models.Attendance
	err := scanAttendance(
		c.DB.QueryRowContext(r.Context(), attendanceSelect+` WHERE a.id = ?`, id), &a)
	return a, err
}

func (c *AttendanceController) Create(w http.ResponseWriter, r *http.Request) {
	var req models.AttendanceCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	if req.ClassID <= 0 {
		utils.Error(w, http.StatusBadRequest, "class_id is required")
		return
	}
	if req.Date <= 0 {
		utils.Error(w, http.StatusBadRequest, "date is required (unix timestamp)")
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
	adminID := middleware.ID(r)

	if err := requireClassAccess(ctx, c.DB, adminID, middleware.Role(r), req.ClassID); err != nil {
		writeHTTPError(w, err)
		return
	}

	date := startOfDay(c.loc, req.Date)
	now := time.Now().Unix()

	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to open attendance")
		return
	}
	defer tx.Rollback()

	yearID, err := resolveAcademicYear(ctx, tx, req.AcademicYearID)
	if err != nil {
		writeHTTPError(w, err)
		return
	}
	if err := requireActiveClass(ctx, tx, req.ClassID); err != nil {
		writeHTTPError(w, err)
		return
	}
	if err := requireActiveSection(ctx, tx, req.ClassID, req.SectionID); err != nil {
		writeHTTPError(w, err)
		return
	}
	if err := requireActiveGroup(ctx, tx, req.ClassID, req.GroupID); err != nil {
		writeHTTPError(w, err)
		return
	}

	created := false
	var sheetID int64
	var sheetStatus int

	err = tx.QueryRowContext(ctx,
		`SELECT id, status FROM attendance
		 WHERE academic_year_id = ? AND class_id = ? AND section_key = ? AND group_key = ?
		   AND attendance_date = ?
		 FOR UPDATE`,
		yearID, req.ClassID, keyOf(req.SectionID), keyOf(req.GroupID), date,
	).Scan(&sheetID, &sheetStatus)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		res, insErr := tx.ExecContext(ctx,
			`INSERT INTO attendance
				(academic_year_id, class_id, section_id, group_id, attendance_date,
				 status, created_by, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			yearID, req.ClassID, req.SectionID, req.GroupID, date,
			config.AttendanceSheetOpen, adminID, now, now,
		)
		if insErr != nil {
			if _, dup := isDuplicate(insErr); dup {
				utils.Error(w, http.StatusConflict, "attendance was just opened by someone else, please retry")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "failed to open attendance")
			return
		}
		sheetID, err = res.LastInsertId()
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to open attendance")
			return
		}
		created = true
	case err != nil:
		utils.Error(w, http.StatusInternalServerError, "failed to open attendance")
		return
	default:
		if sheetStatus == config.AttendanceSheetClosed {
			utils.Error(w, http.StatusConflict, "attendance sheet is closed")
			return
		}
	}

	q := `INSERT INTO attendance_records
			(attendance_id, student_history_id, academic_year_id, class_id,
			 status, marked_by, created_at, updated_at)
		  SELECT ?, h.id, h.academic_year_id, h.class_id, ?, ?, ?, ?
		  FROM student_history h
		  WHERE h.academic_year_id = ? AND h.class_id = ? AND h.status = ?`
	args := []any{
		sheetID, config.AttendanceUnmarked, adminID, now, now,
		yearID, req.ClassID, config.HistoryActive,
	}
	if req.SectionID != nil {
		q += ` AND h.section_id = ?`
		args = append(args, *req.SectionID)
	}
	if req.GroupID != nil {
		q += ` AND h.group_id = ?`
		args = append(args, *req.GroupID)
	}
	q += ` AND NOT EXISTS (
			SELECT 1 FROM attendance_records r
			WHERE r.attendance_id = ? AND r.student_history_id = h.id)`
	args = append(args, sheetID)

	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to add students to attendance")
		return
	}
	added, _ := res.RowsAffected()

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to open attendance")
		return
	}

	sheet, err := c.loadSheet(r, sheetID)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "attendance opened but could not be loaded")
		return
	}

	status := http.StatusOK
	msg := "attendance sheet updated"
	if created {
		status = http.StatusCreated
		msg = "attendance sheet opened"
	}
	utils.Success(w, status, msg, map[string]any{
		"attendance":     sheet,
		"students_added": added,
	})
}

func (c *AttendanceController) GetAll(w http.ResponseWriter, r *http.Request) {
	params := utils.GetQueryParams(r, c.Cfg.PaginationLimit)
	qb := utils.NewQueryBuilder()

	for _, f := range []struct{ key, column string }{
		{"class_id", "a.class_id"},
		{"section_id", "a.section_id"},
		{"group_id", "a.group_id"},
		{"academic_year_id", "a.academic_year_id"},
	} {
		if !addIDFilter(w, r, qb, f.key, f.column) {
			return
		}
	}
	if !c.addDateFilters(w, r, qb, "a.attendance_date") {
		return
	}

	if v := strings.TrimSpace(r.URL.Query().Get("status")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || (n != config.AttendanceSheetOpen && n != config.AttendanceSheetClosed) {
			utils.Error(w, http.StatusBadRequest, "status must be 1 (open) or 2 (closed)")
			return
		}
		qb.Add("a.status = ?", n)
	}
	addTeacherScope(r, qb, "a.class_id")

	allowedSort := map[string]string{
		"id":              "a.id",
		"attendance_date": "a.attendance_date",
		"class_id":        "a.class_id",
		"status":          "a.status",
		"created_at":      "a.created_at",
	}

	where := qb.Where()

	var total int
	if err := c.DB.QueryRowContext(r.Context(),
		`SELECT COUNT(*) `+attendanceFrom+where, qb.Args...).Scan(&total); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to count attendance")
		return
	}

	orderBy := utils.GetOrder(params.Sort, params.Order, allowedSort, "a.attendance_date")
	args := append(append([]any{}, qb.Args...), params.Limit, params.Offset)

	rows, err := c.DB.QueryContext(r.Context(),
		attendanceSelect+where+orderBy+`, a.id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch attendance")
		return
	}
	defer rows.Close()

	items := make([]models.Attendance, 0)
	for rows.Next() {
		var a models.Attendance
		if err := scanAttendance(rows, &a); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to read attendance")
			return
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to read attendance")
		return
	}

	utils.Success(w, http.StatusOK, "attendance fetched successfully", map[string]any{
		"attendances": items,
		"pagination":  utils.CalculatePagination(params.Page, params.Limit, total),
	})
}

func (c *AttendanceController) GetByID(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "attendance")
	if !ok {
		return
	}

	sheet, err := c.loadSheet(r, id)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "attendance not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch attendance")
		return
	}

	if err := requireClassAccess(r.Context(), c.DB, middleware.ID(r), middleware.Role(r), sheet.ClassID); err != nil {
		writeHTTPError(w, err)
		return
	}

	rows, err := c.DB.QueryContext(r.Context(),
		recordSelect+` WHERE r.attendance_id = ? ORDER BY h.roll_number ASC, r.id ASC`, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch attendance records")
		return
	}
	defer rows.Close()

	records := make([]models.AttendanceRecord, 0)
	for rows.Next() {
		var rec models.AttendanceRecord
		if err := scanRecord(rows, &rec); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to read attendance records")
			return
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to read attendance records")
		return
	}

	utils.Success(w, http.StatusOK, "attendance fetched successfully", map[string]any{
		"attendance": sheet,
		"records":    records,
	})
}

func (c *AttendanceController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "attendance")
	if !ok {
		return
	}

	var req models.AttendanceStatusRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Status != config.AttendanceSheetOpen && req.Status != config.AttendanceSheetClosed {
		utils.Error(w, http.StatusBadRequest, "status must be 1 (open) or 2 (closed)")
		return
	}

	sheet, err := c.loadSheet(r, id)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "attendance not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch attendance")
		return
	}
	if err := requireClassAccess(r.Context(), c.DB, middleware.ID(r), middleware.Role(r), sheet.ClassID); err != nil {
		writeHTTPError(w, err)
		return
	}

	if _, err := c.DB.ExecContext(r.Context(),
		`UPDATE attendance SET status = ?, updated_by = ?, updated_at = ? WHERE id = ?`,
		req.Status, middleware.ID(r), time.Now().Unix(), id,
	); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update attendance status")
		return
	}

	sheet, err = c.loadSheet(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load attendance")
		return
	}
	utils.Success(w, http.StatusOK, "attendance status updated successfully", sheet)
}

func (c *AttendanceController) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "attendance")
	if !ok {
		return
	}

	ctx := r.Context()
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to delete attendance")
		return
	}
	defer tx.Rollback()

	var classID int64
	err = tx.QueryRowContext(ctx,
		`SELECT class_id FROM attendance WHERE id = ? FOR UPDATE`, id).Scan(&classID)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "attendance not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load attendance")
		return
	}
	if err := requireClassAccess(ctx, tx, middleware.ID(r), middleware.Role(r), classID); err != nil {
		writeHTTPError(w, err)
		return
	}

	var marked int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM attendance_records WHERE attendance_id = ? AND status <> ?`,
		id, config.AttendanceUnmarked,
	).Scan(&marked); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to check attendance records")
		return
	}
	if marked > 0 {
		utils.Error(w, http.StatusConflict, "attendance already has marked students and cannot be deleted")
		return
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM attendance_records WHERE attendance_id = ?`, id); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to delete attendance")
		return
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM attendance WHERE id = ?`, id); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to delete attendance")
		return
	}
	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to delete attendance")
		return
	}

	utils.Success(w, http.StatusOK, "attendance deleted successfully", nil)
}

const recordFrom = `
	FROM attendance_records r
	JOIN attendance a ON a.id = r.attendance_id
	JOIN student_history h ON h.id = r.student_history_id
	JOIN students s ON s.id = h.student_id
`

const recordSelect = `
	SELECT
		r.id,
		r.attendance_id,
		r.student_history_id,
		h.student_id,
		s.student_uid,
		s.name,
		h.roll_number,
		r.academic_year_id,
		r.class_id,
		a.attendance_date,
		r.status,
		r.remarks,
		r.marked_by,
		r.created_at,
		r.updated_at
` + recordFrom

func scanRecord(s rowScanner, x *models.AttendanceRecord) error {
	return s.Scan(
		&x.ID,
		&x.AttendanceID,
		&x.StudentHistoryID,
		&x.StudentID,
		&x.StudentUID,
		&x.StudentName,
		&x.RollNumber,
		&x.AcademicYearID,
		&x.ClassID,
		&x.AttendanceDate,
		&x.Status,
		&x.Remarks,
		&x.MarkedBy,
		&x.CreatedAt,
		&x.UpdatedAt,
	)
}

func (c *AttendanceController) MarkRecords(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "attendance")
	if !ok {
		return
	}

	var req models.AttendanceMarkRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.Records) == 0 {
		utils.Error(w, http.StatusBadRequest, "records are required")
		return
	}
	if len(req.Records) > maxAttendanceRecords {
		utils.Error(w, http.StatusBadRequest, fmt.Sprintf("at most %d records per request", maxAttendanceRecords))
		return
	}

	type item struct {
		historyID int64
		status    int
		remarks   *string
	}
	items := make([]item, 0, len(req.Records))
	seen := make(map[int64]bool, len(req.Records))
	for _, rec := range req.Records {
		if rec.StudentHistoryID <= 0 {
			utils.Error(w, http.StatusBadRequest, "every record needs a valid student_history_id")
			return
		}
		if !validAttendanceStatus(rec.Status) {
			utils.Error(w, http.StatusBadRequest, "status must be between 1 and 5")
			return
		}
		if seen[rec.StudentHistoryID] {
			utils.Error(w, http.StatusBadRequest,
				fmt.Sprintf("student_history_id %d is listed more than once", rec.StudentHistoryID))
			return
		}
		seen[rec.StudentHistoryID] = true

		remarks, err := cleanRemarks(rec.Remarks)
		if err != nil {
			utils.Error(w, http.StatusBadRequest, err.Error())
			return
		}
		items = append(items, item{historyID: rec.StudentHistoryID, status: rec.Status, remarks: remarks})
	}

	ctx := r.Context()
	adminID := middleware.ID(r)
	now := time.Now().Unix()

	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to mark attendance")
		return
	}
	defer tx.Rollback()

	var (
		yearID, classID    int64
		sectionID, groupID sql.NullInt64
		sheetStatus        int
	)
	err = tx.QueryRowContext(ctx,
		`SELECT academic_year_id, class_id, section_id, group_id, status
		 FROM attendance WHERE id = ? FOR UPDATE`, id,
	).Scan(&yearID, &classID, &sectionID, &groupID, &sheetStatus)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "attendance not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load attendance")
		return
	}
	if err := requireClassAccess(ctx, tx, adminID, middleware.Role(r), classID); err != nil {
		writeHTTPError(w, err)
		return
	}
	if sheetStatus == config.AttendanceSheetClosed {
		utils.Error(w, http.StatusConflict, "attendance sheet is closed")
		return
	}

	for _, it := range items {
		var recordID int64
		err := tx.QueryRowContext(ctx,
			`SELECT id FROM attendance_records WHERE attendance_id = ? AND student_history_id = ?`,
			id, it.historyID,
		).Scan(&recordID)

		switch {
		case err == nil:
			if _, err := tx.ExecContext(ctx,
				`UPDATE attendance_records
				 SET status = ?, remarks = ?, marked_by = ?, updated_at = ?
				 WHERE id = ?`,
				it.status, it.remarks, adminID, now, recordID,
			); err != nil {
				utils.Error(w, http.StatusInternalServerError, "failed to mark attendance")
				return
			}

		case errors.Is(err, sql.ErrNoRows):

			q := `SELECT 1 FROM student_history h
				  WHERE h.id = ? AND h.academic_year_id = ? AND h.class_id = ? AND h.status = ?`
			args := []any{it.historyID, yearID, classID, config.HistoryActive}
			if sectionID.Valid {
				q += ` AND h.section_id = ?`
				args = append(args, sectionID.Int64)
			}
			if groupID.Valid {
				q += ` AND h.group_id = ?`
				args = append(args, groupID.Int64)
			}
			var one int
			err := tx.QueryRowContext(ctx, q, args...).Scan(&one)
			if errors.Is(err, sql.ErrNoRows) {
				utils.Error(w, http.StatusBadRequest,
					fmt.Sprintf("student_history_id %d does not belong to this attendance sheet", it.historyID))
				return
			}
			if err != nil {
				utils.Error(w, http.StatusInternalServerError, "failed to validate student")
				return
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO attendance_records
					(attendance_id, student_history_id, academic_year_id, class_id,
					 status, remarks, marked_by, created_at, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				id, it.historyID, yearID, classID, it.status, it.remarks, adminID, now, now,
			); err != nil {
				utils.Error(w, http.StatusInternalServerError, "failed to mark attendance")
				return
			}

		default:
			utils.Error(w, http.StatusInternalServerError, "failed to mark attendance")
			return
		}
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE attendance SET updated_by = ?, updated_at = ? WHERE id = ?`,
		adminID, now, id,
	); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to mark attendance")
		return
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to mark attendance")
		return
	}

	sheet, err := c.loadSheet(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "attendance saved but could not be loaded")
		return
	}
	utils.Success(w, http.StatusOK, "attendance marked successfully", sheet)
}

func (c *AttendanceController) UpdateRecord(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "attendance record")
	if !ok {
		return
	}

	var req models.AttendanceRecordUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Status == nil && req.Remarks == nil {
		utils.Error(w, http.StatusBadRequest, "nothing to update")
		return
	}
	if req.Status != nil && !validAttendanceStatus(*req.Status) {
		utils.Error(w, http.StatusBadRequest, "status must be between 1 and 5")
		return
	}
	remarks, err := cleanRemarks(req.Remarks)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx := r.Context()
	adminID := middleware.ID(r)
	now := time.Now().Unix()

	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update attendance record")
		return
	}
	defer tx.Rollback()

	var attendanceID, classID int64
	var sheetStatus int
	err = tx.QueryRowContext(ctx,
		`SELECT r.attendance_id, r.class_id, a.status
		 FROM attendance_records r
		 JOIN attendance a ON a.id = r.attendance_id
		 WHERE r.id = ?
		 FOR UPDATE`, id,
	).Scan(&attendanceID, &classID, &sheetStatus)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "attendance record not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load attendance record")
		return
	}
	if err := requireClassAccess(ctx, tx, adminID, middleware.Role(r), classID); err != nil {
		writeHTTPError(w, err)
		return
	}
	if sheetStatus == config.AttendanceSheetClosed {
		utils.Error(w, http.StatusConflict, "attendance sheet is closed")
		return
	}

	sets := []string{"marked_by = ?", "updated_at = ?"}
	args := []any{adminID, now}
	if req.Status != nil {
		sets = append(sets, "status = ?")
		args = append(args, *req.Status)
	}
	if req.Remarks != nil {
		sets = append(sets, "remarks = ?")
		args = append(args, remarks)
	}
	args = append(args, id)

	if _, err := tx.ExecContext(ctx,
		`UPDATE attendance_records SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...,
	); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update attendance record")
		return
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE attendance SET updated_by = ?, updated_at = ? WHERE id = ?`,
		adminID, now, attendanceID,
	); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update attendance record")
		return
	}
	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update attendance record")
		return
	}

	var rec models.AttendanceRecord
	if err := scanRecord(
		c.DB.QueryRowContext(ctx, recordSelect+` WHERE r.id = ?`, id), &rec,
	); err != nil {
		utils.Error(w, http.StatusInternalServerError, "record updated but could not be loaded")
		return
	}
	utils.Success(w, http.StatusOK, "attendance record updated successfully", rec)
}

func (c *AttendanceController) listRecords(w http.ResponseWriter, r *http.Request, qb *utils.QueryBuilder) {
	params := utils.GetQueryParams(r, c.Cfg.PaginationLimit)

	if v := strings.TrimSpace(r.URL.Query().Get("status")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || !validAttendanceStatus(n) {
			utils.Error(w, http.StatusBadRequest, "invalid status")
			return
		}
		qb.Add("r.status = ?", n)
	}
	if !addIDFilter(w, r, qb, "academic_year_id", "r.academic_year_id") ||
		!c.addDateFilters(w, r, qb, "a.attendance_date") {
		return
	}

	allowedSort := map[string]string{
		"id":              "r.id",
		"attendance_date": "a.attendance_date",
		"roll_number":     "h.roll_number",
		"status":          "r.status",
	}

	where := qb.Where()

	var total int
	if err := c.DB.QueryRowContext(r.Context(),
		`SELECT COUNT(*) `+recordFrom+where, qb.Args...).Scan(&total); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to count attendance records")
		return
	}

	orderBy := utils.GetOrder(params.Sort, params.Order, allowedSort, "a.attendance_date")
	args := append(append([]any{}, qb.Args...), params.Limit, params.Offset)

	rows, err := c.DB.QueryContext(r.Context(),
		recordSelect+where+orderBy+`, r.id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch attendance records")
		return
	}
	defer rows.Close()

	items := make([]models.AttendanceRecord, 0)
	for rows.Next() {
		var rec models.AttendanceRecord
		if err := scanRecord(rows, &rec); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to read attendance records")
			return
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to read attendance records")
		return
	}

	utils.Success(w, http.StatusOK, "attendance records fetched successfully", map[string]any{
		"records":    items,
		"pagination": utils.CalculatePagination(params.Page, params.Limit, total),
	})
}

func (c *AttendanceController) GetRecords(w http.ResponseWriter, r *http.Request) {
	qb := utils.NewQueryBuilder()

	for _, f := range []struct{ key, column string }{
		{"attendance_id", "r.attendance_id"},
		{"student_history_id", "r.student_history_id"},
		{"student_id", "h.student_id"},
		{"class_id", "r.class_id"},
	} {
		if !addIDFilter(w, r, qb, f.key, f.column) {
			return
		}
	}
	addTeacherScope(r, qb, "r.class_id")

	c.listRecords(w, r, qb)
}

func (c *AttendanceController) GetMine(w http.ResponseWriter, r *http.Request) {
	qb := utils.NewQueryBuilder()
	qb.Add("h.student_id = ?", middleware.ID(r))
	c.listRecords(w, r, qb)
}
