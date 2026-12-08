package controllers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/go-sql-driver/mysql"

	"school-backend-api/config"
	"school-backend-api/middleware"
	"school-backend-api/utils"
)

type httpError struct {
	status int
	msg    string
}

func (e *httpError) Error() string { return e.msg }

func newHTTPError(status int, msg string) *httpError {
	return &httpError{status: status, msg: msg}
}

func writeHTTPError(w http.ResponseWriter, err error) {
	var he *httpError
	if errors.As(err, &he) {
		utils.Error(w, he.status, he.msg)
		return
	}
	utils.Error(w, http.StatusInternalServerError, "request failed")
}

func loadLocation(cfg *config.Config) *time.Location {
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return time.FixedZone("BDT", 6*60*60)
	}
	return loc
}

func startOfDay(loc *time.Location, ts int64) int64 {
	y, m, d := time.Unix(ts, 0).In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc).Unix()
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type execQuerier interface {
	rowQuerier
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func isDuplicate(err error) (string, bool) {
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1062 {
		return me.Message, true
	}
	return "", false
}

func isForeignKeyRestrict(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && (me.Number == 1451 || me.Number == 1217)
}

func resolveAcademicYear(ctx context.Context, q rowQuerier, yearID *int64) (int64, error) {
	if yearID != nil {
		if *yearID <= 0 {
			return 0, newHTTPError(http.StatusBadRequest, "invalid academic_year_id")
		}
		var status int
		err := q.QueryRowContext(ctx,
			`SELECT status FROM academic_sessions WHERE id = ?`, *yearID).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, newHTTPError(http.StatusNotFound, "academic year not found")
		}
		if err != nil {
			return 0, newHTTPError(http.StatusInternalServerError, "failed to load academic year")
		}
		if status != config.StatusActive {
			return 0, newHTTPError(http.StatusBadRequest, "academic year is not active")
		}
		return *yearID, nil
	}

	var id int64
	err := q.QueryRowContext(ctx,
		`SELECT id FROM academic_sessions
		 WHERE status = ?
		 ORDER BY id DESC LIMIT 1`,
		config.StatusActive,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, newHTTPError(http.StatusBadRequest, "no active academic year found")
	}
	if err != nil {
		return 0, newHTTPError(http.StatusInternalServerError, "failed to load academic year")
	}
	return id, nil
}

func requireActiveClass(ctx context.Context, q rowQuerier, classID int64) error {
	var status int
	err := q.QueryRowContext(ctx, `SELECT status FROM classes WHERE id = ?`, classID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return newHTTPError(http.StatusBadRequest, "class does not exist")
	}
	if err != nil {
		return newHTTPError(http.StatusInternalServerError, "failed to validate class")
	}
	if status != config.StatusActive {
		return newHTTPError(http.StatusBadRequest, "class is not active")
	}
	return nil
}

func requireActiveSection(ctx context.Context, q rowQuerier, classID int64, sectionID *int64) error {
	if sectionID == nil {
		return nil
	}
	var status int
	err := q.QueryRowContext(ctx,
		`SELECT status FROM sections WHERE id = ? AND class_id = ?`,
		*sectionID, classID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return newHTTPError(http.StatusBadRequest, "section does not exist in this class")
	}
	if err != nil {
		return newHTTPError(http.StatusInternalServerError, "failed to validate section")
	}
	if status != config.StatusActive {
		return newHTTPError(http.StatusBadRequest, "section is not active")
	}
	return nil
}

func requireActiveGroup(ctx context.Context, q rowQuerier, classID int64, groupID *int64) error {
	if groupID == nil {
		return nil
	}
	var status int
	err := q.QueryRowContext(ctx,
		"SELECT status FROM `groups` WHERE id = ? AND class_id = ?",
		*groupID, classID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return newHTTPError(http.StatusBadRequest, "group does not exist in this class")
	}
	if err != nil {
		return newHTTPError(http.StatusInternalServerError, "failed to validate group")
	}
	if status != config.StatusActive {
		return newHTTPError(http.StatusBadRequest, "group is not active")
	}
	return nil
}

func cleanRoll(v int) (int, error) {
	if v <= 0 {
		return 0, errors.New("roll_number is required and must be a positive whole number")
	}
	if v > 99999 {
		return 0, errors.New("roll_number must not exceed 99999")
	}
	return v, nil
}

func optionalID(v *int64, name string) error {
	if v != nil && *v <= 0 {
		return errors.New("invalid " + name)
	}
	return nil
}

type historyInput struct {
	StudentID int64
	YearID    int64
	ClassID   int64
	SectionID *int64
	GroupID   *int64
	Roll      int
}

func insertHistory(ctx context.Context, tx execQuerier, in historyInput, now int64) (int64, error) {
	if err := requireActiveClass(ctx, tx, in.ClassID); err != nil {
		return 0, err
	}
	if err := requireActiveSection(ctx, tx, in.ClassID, in.SectionID); err != nil {
		return 0, err
	}
	if err := requireActiveGroup(ctx, tx, in.ClassID, in.GroupID); err != nil {
		return 0, err
	}

	var lockedID int64
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM students WHERE id = ? FOR UPDATE`, in.StudentID).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, newHTTPError(http.StatusNotFound, "student not found")
	}
	if err != nil {
		return 0, newHTTPError(http.StatusInternalServerError, "failed to lock student")
	}

	var active int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM student_history
		 WHERE student_id = ? AND academic_year_id = ? AND status = ?`,
		in.StudentID, in.YearID, config.HistoryActive,
	).Scan(&active); err != nil {
		return 0, newHTTPError(http.StatusInternalServerError, "failed to check existing class record")
	}
	if active > 0 {
		return 0, newHTTPError(http.StatusConflict, "student already has an active class record for this academic year")
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO student_history
			(student_id, academic_year_id, class_id, section_id, group_id,
			 roll_number, status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.StudentID, in.YearID, in.ClassID, in.SectionID, in.GroupID,
		in.Roll, config.HistoryActive, now, now,
	)
	if err != nil {
		if _, ok := isDuplicate(err); ok {
			return 0, newHTTPError(http.StatusConflict, "roll number already used in this class for this academic year")
		}
		return 0, newHTTPError(http.StatusInternalServerError, "failed to create class record")
	}

	id, err := res.LastInsertId()
	if err != nil {
		return 0, newHTTPError(http.StatusInternalServerError, "failed to create class record")
	}
	return id, nil
}

const studentUIDFirstYear = 2026

func studentUIDPrefix(loc *time.Location) string {
	year := time.Now().In(loc).Year()
	batch := year - studentUIDFirstYear + 1
	if batch < 1 {
		batch = 1
	}
	return fmt.Sprintf("%02d%02d", year%100, batch)
}

func execInsertStudent(ctx context.Context, ex execQuerier, prefix, query string, rest ...any) (sql.Result, string, error) {
	var lastErr error
	for i := 0; i < 10; i++ {
		var maxSeq int
		if err := ex.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(CAST(SUBSTRING(student_uid, 5) AS UNSIGNED)), 0)
			 FROM students WHERE student_uid LIKE ?`,
			prefix+"%",
		).Scan(&maxSeq); err != nil {
			return nil, "", newHTTPError(http.StatusInternalServerError, "failed to generate student id")
		}
		next := maxSeq + 1
		if next > 9999 {
			return nil, "", newHTTPError(http.StatusConflict, "student id limit reached for this month")
		}
		uid := fmt.Sprintf("%s%04d", prefix, next)

		args := append([]any{uid}, rest...)
		res, err := ex.ExecContext(ctx, query, args...)
		if err == nil {
			return res, uid, nil
		}
		if msg, dup := isDuplicate(err); dup && strings.Contains(msg, "student_uid") {
			lastErr = err
			continue
		}
		return nil, "", err
	}
	return nil, "", lastErr
}

func addTeacherScope(r *http.Request, qb *utils.QueryBuilder, alias, subject string, attendance bool) {
	if middleware.Role(r) != config.AdminRoleTeacher {
		return
	}
	query := `EXISTS (SELECT 1 FROM admin_class_access ac
		WHERE ac.admin_id = ? AND ac.status = ? AND ac.class_id = ` + alias + `.class_id
		  AND (ac.section_id IS NULL OR ac.section_id = ` + alias + `.section_id)
		  AND (ac.group_id IS NULL OR ac.group_id = ` + alias + `.group_id)`
	args := []any{middleware.ID(r), config.StatusActive}
	if subject != "" {
		query += ` AND (ac.subject_id IS NULL OR ac.subject_id = ` + subject + `)`
	}
	if attendance {
		query += ` AND ac.attendance_access = ?`
		args = append(args, config.AttendanceAccessAllowed)
	}
	qb.Add(query+")", args...)
}

func requireAttendanceAccess(r *http.Request, q rowQuerier, classID int64, sectionID, groupID *int64) error {
	return requireTeacherGrant(r, q, classID, sectionID, groupID, true)
}

func requireTeacherGrant(r *http.Request, q rowQuerier, classID int64, sectionID, groupID *int64, attendance bool) error {
	switch middleware.Role(r) {
	case config.AdminRoleAdmin, config.AdminRoleHeadTeacher:
		return nil
	case config.AdminRoleTeacher:
		var one int
		err := q.QueryRowContext(r.Context(), `SELECT 1 FROM admin_class_access
			WHERE admin_id = ? AND status = ? AND class_id = ?
			  AND (section_id IS NULL OR section_id = ?)
			  AND (group_id IS NULL OR group_id = ?)
			  AND ((? AND attendance_access = ?) OR (NOT ? AND subject_id IS NULL))
			LIMIT 1`, middleware.ID(r), config.StatusActive, classID, sectionID, groupID,
			attendance, config.AttendanceAccessAllowed, attendance).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return newHTTPError(http.StatusForbidden, "you do not have access to this scope")
		}
		if err != nil {
			return newHTTPError(http.StatusInternalServerError, "failed to check class access")
		}
		return nil
	}
	return newHTTPError(http.StatusForbidden, "insufficient permissions")
}
