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
	"github.com/go-sql-driver/mysql"

	"school-backend-api/config"
	"school-backend-api/middleware"
	"school-backend-api/models"
	"school-backend-api/utils"
)

type StudentController struct {
	DB  *sql.DB
	Cfg *config.Config
	*AuthRecoveryController
}

type rowScanner interface {
	Scan(dest ...any) error
}

const studentFrom = `
	FROM students s
	LEFT JOIN student_history h ON h.id = (
		SELECT h2.id FROM student_history h2
		WHERE h2.student_id = s.id AND h2.status = 1
		ORDER BY h2.academic_year_id DESC, h2.id DESC
		LIMIT 1
	)
	LEFT JOIN academic_sessions y ON y.id = h.academic_year_id
	LEFT JOIN classes c ON c.id = h.class_id
	LEFT JOIN sections sec ON sec.id = h.section_id
	LEFT JOIN ` + "`groups`" + ` g ON g.id = h.group_id
`

const studentSelect = `
	SELECT
		s.id,
		s.student_uid,
		s.name,
		s.phone,
		s.image,
		s.gender,
		s.date_of_birth,
		s.parent_name,
		s.parent_phone,
		s.address,
		s.user_type,
		s.status,
		s.version,
		s.created_at,
		s.updated_at,
		h.id,
		h.academic_year_id,
		y.academic_year,
		h.class_id,
		c.name,
		h.section_id,
		sec.name,
		h.group_id,
		g.name,
		h.roll_number
` + studentFrom

func scanStudent(s rowScanner, u *models.Student) error {
	return s.Scan(
		&u.ID,
		&u.StudentUID,
		&u.Name,
		&u.Phone,
		&u.Image,
		&u.Gender,
		&u.DateOfBirth,
		&u.ParentName,
		&u.ParentPhone,
		&u.Address,
		&u.Type,
		&u.Status,
		&u.Version,
		&u.CreatedAt,
		&u.UpdatedAt,
		&u.HistoryID,
		&u.AcademicYearID,
		&u.AcademicYear,
		&u.ClassID,
		&u.ClassName,
		&u.SectionID,
		&u.SectionName,
		&u.GroupID,
		&u.GroupName,
		&u.RollNumber,
	)
}

func (c *StudentController) Login(w http.ResponseWriter, r *http.Request) {
	var req models.StudentLoginRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	identifier := ""
	for _, v := range []string{req.Login, req.StudentUID, req.Phone} {
		if t := strings.TrimSpace(v); t != "" {
			identifier = t
			break
		}
	}
	password := req.Password

	if identifier == "" || password == "" {
		utils.Error(w, http.StatusBadRequest, "phone or student_uid, and password are required")
		return
	}

	ip := getClientIP(r)
	blocked, rateErr := c.loginBlocked(r.Context(), "user", identifier, ip)

	if rateErr != nil {
		utils.Error(w, http.StatusServiceUnavailable, "login temporarily unavailable")
		return
	}

	if blocked {
		utils.Error(w, http.StatusTooManyRequests, "too many login attempts; try again later")
		return
	}

	rows, err := c.DB.QueryContext(
		r.Context(),
		`SELECT id, password, status, (student_uid = ?) AS is_uid
		 FROM students
		 WHERE student_uid = ? OR phone = ?
		 ORDER BY (student_uid = ?) DESC, id ASC
		 LIMIT 5`,
		identifier, identifier, identifier, identifier,
	)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "login failed")
		return
	}
	defer rows.Close()

	type loginCandidate struct {
		id     int64
		status int
	}
	var matched []loginCandidate

	for rows.Next() {
		var (
			cid   int64
			hash  sql.NullString
			cstat int
			isUID bool
		)
		if err := rows.Scan(&cid, &hash, &cstat, &isUID); err != nil {
			utils.Error(w, http.StatusInternalServerError, "login failed")
			return
		}
		if !hash.Valid || !utils.CheckPassword(hash.String, password) {
			continue
		}
		if isUID {
			matched = []loginCandidate{{id: cid, status: cstat}}
			break
		}
		matched = append(matched, loginCandidate{id: cid, status: cstat})
	}
	if err := rows.Err(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "login failed")
		return
	}
	_ = rows.Close()

	if len(matched) == 0 {
		if rateErr := c.recordFailedLogin(r.Context(), "user", identifier, ip); rateErr != nil {
			fmt.Printf("user login throttle update failed: %v\n", rateErr)
		}
		utils.Error(w, http.StatusUnauthorized, "invalid credentials")
		return
	}

	if len(matched) > 1 {
		utils.Error(w, http.StatusConflict, "more than one account uses this phone number; log in with your student_uid")
		return
	}

	id := matched[0].id
	status := matched[0].status

	if status != config.StatusActive {
		utils.Error(w, http.StatusForbidden, "account is not active")
		return
	}

	token, err := middleware.CreateSession(c.DB, config.TypeStudent, id)
	if err != nil {
		fmt.Printf("student session creation failed: %v\n", err)
		utils.Error(w, http.StatusInternalServerError, "session creation failed")
		return
	}

	if err := c.clearLoginPhoneFailures(r.Context(), "user", identifier); err != nil {
		fmt.Printf("user login throttle reset failed: %v\n", err)
	}

	middleware.SetCookie(w, c.Cfg.CookieName, token, c.Cfg.RecoveryCookieSecure)
	utils.Success(w, http.StatusOK, "login successful", nil)
}

func (c *StudentController) Logout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(c.Cfg.CookieName)

	if err == nil && cookie.Value != "" {
		_, dbErr := c.DB.ExecContext(
			r.Context(),
			`UPDATE auth_sessions
             SET revoked_at = ?
             WHERE token_hash = ?
               AND revoked_at IS NULL`,
			time.Now().Unix(),
			utils.HashToken(cookie.Value),
		)

		if dbErr != nil {
			middleware.ClearCookie(w, c.Cfg.CookieName, c.Cfg.RecoveryCookieSecure)
			utils.Error(w, http.StatusInternalServerError, "failed to terminate session")
			return
		}
	} else if err != nil && !errors.Is(err, http.ErrNoCookie) {
		middleware.ClearCookie(w, c.Cfg.CookieName, c.Cfg.RecoveryCookieSecure)
		utils.Error(w, http.StatusBadRequest, "invalid session cookie")
		return
	}

	middleware.ClearCookie(w, c.Cfg.CookieName, c.Cfg.RecoveryCookieSecure)
	utils.Success(w, http.StatusOK, "logged out successfully", nil)
}

func (c *StudentController) GetMe(w http.ResponseWriter, r *http.Request) {
	id := middleware.ID(r)

	var user models.Student

	err := scanStudent(
		c.DB.QueryRowContext(
			r.Context(),
			studentSelect+` WHERE s.id = ?`,
			id,
		),
		&user,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusNotFound, "student not found")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "failed to get student profile")
		return
	}

	utils.Success(w, http.StatusOK, "student profile retrieved successfully", user)
}

func (c *StudentController) UpdateMe(w http.ResponseWriter, r *http.Request) {
	id := middleware.ID(r)

	var q models.StudentUpdateMeRequest
	var newImage string
	var oldImage sql.NullString
	var imageChanged bool
	var removeImage bool

	err := c.DB.QueryRowContext(
		r.Context(),
		`SELECT image FROM students WHERE id=?`,
		id,
	).Scan(&oldImage)

	if err != nil {
		if err == sql.ErrNoRows {
			utils.Error(w, http.StatusNotFound, "student not found")
		} else {
			utils.Error(w, http.StatusInternalServerError, "failed to get student")
		}
		return
	}

	contentType := r.Header.Get("Content-Type")

	if strings.HasPrefix(contentType, "application/json") {
		if !decodeJSON(w, r, &q) {
			return
		}

		if q.Image != nil && strings.TrimSpace(*q.Image) == "" {
			removeImage = true
		}

	} else if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			utils.Error(w, http.StatusBadRequest, "invalid form data")
			return
		}

		if _, ok := r.Form["name"]; ok {
			v := r.FormValue("name")
			q.Name = &v
		}

		if _, ok := r.Form["gender"]; ok {
			v := r.FormValue("gender")
			q.Gender = &v
		}

		if v, ok, err := formInt64(r, "date_of_birth"); err != nil {
			utils.Error(w, http.StatusBadRequest, "invalid date_of_birth")
			return
		} else if ok {
			q.DateOfBirth = v
		}

		if _, ok := r.Form["parent_name"]; ok {
			v := r.FormValue("parent_name")
			q.ParentName = &v
		}

		if _, ok := r.Form["parent_phone"]; ok {
			v := r.FormValue("parent_phone")
			q.ParentPhone = &v
		}

		if _, ok := r.Form["address"]; ok {
			v := r.FormValue("address")
			q.Address = &v
		}

		file, header, err := r.FormFile("image")

		if err == nil {
			defer file.Close()

			newImage, err = utils.SaveImage(
				file,
				header,
				c.Cfg.StoragePath,
				"students",
			)

			if err != nil {
				utils.Error(w, http.StatusBadRequest, err.Error())
				return
			}

			imageChanged = true
			q.Image = &newImage

		} else if _, exists := r.Form["image"]; exists {
			removeImage = true

			empty := ""
			q.Image = &empty
		}

	} else {
		utils.Error(w, http.StatusUnsupportedMediaType, "unsupported content type")
		return
	}

	if err := validateStudentFields(q.ParentPhone, q.Gender); err != nil {
		if imageChanged {
			_ = utils.DeleteImage(c.Cfg.StoragePath, "students", newImage)
		}
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	fields := make([]string, 0, 10)
	args := make([]any, 0, 11)

	add := func(column string, value *string) {
		if value != nil {
			fields = append(fields, column+"=?")
			args = append(args, *value)
		}
	}

	addInt := func(column string, value *int64) {
		if value != nil {
			fields = append(fields, column+"=?")
			args = append(args, *value)
		}
	}

	add("name", q.Name)
	add("gender", q.Gender)
	add("parent_name", q.ParentName)
	add("parent_phone", q.ParentPhone)
	add("address", q.Address)
	addInt("date_of_birth", q.DateOfBirth)

	if removeImage {
		fields = append(fields, "image=NULL")
	} else if imageChanged {
		fields = append(fields, "image=?")
		args = append(args, newImage)
	} else if q.Image != nil {
		fields = append(fields, "image=?")
		args = append(args, *q.Image)
	}

	if len(fields) == 0 {
		if imageChanged {
			_ = utils.DeleteImage(c.Cfg.StoragePath, "students", newImage)
		}

		utils.Error(w, http.StatusBadRequest, "nothing to update")
		return
	}

	fields = append(fields, "updated_at=?")
	args = append(args, time.Now().Unix(), id)

	result, err := c.DB.ExecContext(
		r.Context(),
		`UPDATE students SET `+
			strings.Join(fields, ", ")+
			` WHERE id=?`,
		args...,
	)

	if err != nil {
		if imageChanged {
			_ = utils.DeleteImage(c.Cfg.StoragePath, "students", newImage)
		}

		utils.Error(w, http.StatusConflict, "update failed")
		return
	}

	affected, err := result.RowsAffected()

	if err != nil {
		if imageChanged {
			_ = utils.DeleteImage(c.Cfg.StoragePath, "students", newImage)
		}

		utils.Error(w, http.StatusInternalServerError, "failed to check update")
		return
	}

	if affected == 0 {
		if imageChanged {
			_ = utils.DeleteImage(c.Cfg.StoragePath, "students", newImage)
		}

		utils.Error(w, http.StatusNotFound, "student not found")
		return
	}

	if imageChanged || removeImage {
		if oldImage.Valid && oldImage.String != "" {
			_ = utils.DeleteImage(c.Cfg.StoragePath, "students", oldImage.String)
		}
	}

	var updatedUser models.Student

	err = scanStudent(
		c.DB.QueryRowContext(
			r.Context(),
			studentSelect+` WHERE s.id=?`,
			id,
		),
		&updatedUser,
	)

	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to get updated student")
		return
	}

	utils.Success(w, http.StatusOK, "student profile updated", updatedUser)
}

func (c *StudentController) ChangePassword(w http.ResponseWriter, r *http.Request) {
	id := middleware.ID(r)

	var req models.StudentChangePasswordRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	if req.OldPassword == "" || req.NewPassword == "" {
		utils.Error(w, http.StatusBadRequest, "old_password and new_password are required")
		return
	}

	if err := utils.ValidatePassword(req.NewPassword); err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	var currentHashNull sql.NullString

	err := c.DB.QueryRowContext(
		r.Context(),
		`SELECT password FROM students WHERE id = ?`,
		id,
	).Scan(&currentHashNull)

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusNotFound, "student not found")
			return
		}

		utils.Error(w, http.StatusInternalServerError, "failed to verify student credentials")
		return
	}

	if !currentHashNull.Valid {
		utils.Error(w, http.StatusBadRequest, "no password is set for this account")
		return
	}
	currentHash := currentHashNull.String

	if !utils.CheckPassword(currentHash, req.OldPassword) {
		utils.Error(w, http.StatusUnauthorized, "old password is incorrect")
		return
	}

	newHash, err := utils.HashPassword(req.NewPassword)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "password hashing failed")
		return
	}

	cookie, err := r.Cookie(c.Cfg.CookieName)
	if err != nil || cookie.Value == "" {
		utils.Error(w, http.StatusUnauthorized, "current session not found")
		return
	}

	currentTokenHash := utils.HashToken(cookie.Value)
	now := time.Now().Unix()

	tx, err := c.DB.BeginTx(r.Context(), nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "password change failed")
		return
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(
		r.Context(),
		`UPDATE students
         SET password = ?,
             version = version + 1,
             updated_at = ?
         WHERE id = ? AND password = ?`,
		newHash,
		now,
		id,
		currentHash,
	)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "password update failed")
		return
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to verify password update")
		return
	}

	if rowsAffected != 1 {
		utils.Error(w, http.StatusConflict, "password was changed concurrently; please try again")
		return
	}

	_, err = tx.ExecContext(
		r.Context(),
		`UPDATE auth_sessions
         SET revoked_at = ?
         WHERE student_id = ?
           AND token_hash <> ?
           AND revoked_at IS NULL`,
		now,
		id,
		currentTokenHash,
	)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to revoke other sessions")
		return
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "password change failed")
		return
	}

	utils.Success(w, http.StatusOK, "student password changed successfully", nil)
}

func (c *StudentController) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if len(c.Cfg.RecoverySecret) < 32 {
		utils.Error(w, http.StatusServiceUnavailable, "password recovery is not configured")
		return
	}

	var req models.StudentForgotPasswordRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	phone := strings.TrimSpace(req.Phone)
	if phone == "" {
		utils.Error(w, http.StatusBadRequest, "phone is required")
		return
	}

	const (
		ownerType  = "user"
		cookieName = "user_password_recovery"
	)

	genericResponse := func() {
		utils.Success(w, http.StatusOK, "if the account exists, an OTP has been sent", nil)
	}

	ip := getClientIP(r)
	userAgent := r.UserAgent()

	allowed, rateErr := c.allowForgotPassword(ctx, ownerType, phone, ip)
	if rateErr != nil {
		fmt.Printf("forgot password rate limiter failed: %v\n", rateErr)
		utils.Error(w, http.StatusInternalServerError, "failed to process request")
		return
	}

	if !allowed {
		utils.Error(w, http.StatusTooManyRequests, "too many password recovery requests")
		return
	}

	studentUID := strings.TrimSpace(req.StudentUID)

	var userID int64
	var err error

	if studentUID != "" {
		err = c.DB.QueryRowContext(
			ctx,
			`SELECT id FROM students WHERE phone = ? AND student_uid = ? LIMIT 1`,
			phone, studentUID,
		).Scan(&userID)
	} else {
		var count int
		err = c.DB.QueryRowContext(
			ctx,
			`SELECT COUNT(*), COALESCE(MAX(id), 0) FROM students WHERE phone = ?`,
			phone,
		).Scan(&count, &userID)
		if err == nil && count == 0 {
			err = sql.ErrNoRows
		}
		if err == nil && count > 1 {
			utils.Error(w, http.StatusBadRequest, "several students use this phone number; student_uid is required")
			return
		}
	}

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if auditErr := c.auditPasswordReset(
				ctx,
				ownerType,
				nil,
				phone,
				"requested",
				ip,
				userAgent,
			); auditErr != nil {
				fmt.Printf("password reset audit failed: %v\n", auditErr)
			}
			genericResponse()
			return
		}

		fmt.Printf("user lookup failed: %v\n", err)
		utils.Error(w, http.StatusInternalServerError, "failed to process request")
		return
	}

	var requestCount int
	err = c.DB.QueryRowContext(
		ctx,
		`SELECT COUNT(*)
		 FROM password_reset_audits
		 WHERE owner_type = ?
		   AND owner_id = ?
		   AND event_type = 'requested'
		   AND created_at >= ?`,
		ownerType,
		userID,
		time.Now().Unix()-config.ForgotPasswordCooldown,
	).Scan(&requestCount)

	if err != nil {
		fmt.Printf("password reset request count failed: %v\n", err)
		utils.Error(w, http.StatusInternalServerError, "failed to process request")
		return
	}

	if requestCount >= config.MaxForgotPasswordRequests {
		if auditErr := c.auditPasswordReset(
			ctx,
			ownerType,
			&userID,
			phone,
			"rate_limited",
			ip,
			userAgent,
		); auditErr != nil {
			fmt.Printf("password reset audit failed: %v\n", auditErr)
		}

		utils.Error(w, http.StatusTooManyRequests, "too many password recovery requests")
		return
	}

	sessionID, err := utils.RandomRecoverySessionID()
	if err != nil {
		fmt.Printf("recovery session ID generation failed: %v\n", err)
		utils.Error(w, http.StatusInternalServerError, "failed to process request")
		return
	}

	otp, err := utils.RandomOTP(6)
	if err != nil {
		fmt.Printf("OTP generation failed: %v\n", err)
		utils.Error(w, http.StatusInternalServerError, "failed to process request")
		return
	}

	now := time.Now().Unix()

	session := models.RecoverySession{
		OwnerType:           ownerType,
		OwnerID:             userID,
		Phone:               phone,
		OTPHash:             utils.HashOTP(c.Cfg.RecoverySecret, sessionID, otp),
		OTPExpiresAt:        now + config.OTPExpirySeconds,
		OTPAttempts:         0,
		OTPVerified:         false,
		ResetTokenHash:      "",
		ResetTokenExpiresAt: 0,
	}

	if err := c.saveRecoverySession(ctx, sessionID, session); err != nil {
		fmt.Printf("recovery session save failed: %v\n", err)
		utils.Error(w, http.StatusInternalServerError, "failed to process request")
		return
	}

	if err := c.auditPasswordReset(
		ctx,
		ownerType,
		&userID,
		phone,
		"requested",
		ip,
		userAgent,
	); err != nil {
		_ = c.deleteRecoverySession(ctx, sessionID)

		fmt.Printf("password reset audit failed: %v\n", err)
		utils.Error(w, http.StatusInternalServerError, "failed to process request")
		return
	}

	message := fmt.Sprintf("My Shop: Your password reset OTP is %s. Valid for 5 minutes.", otp)

	if c.Cfg.SMSEnabled {
		_, err = utils.SendSMS(
			c.Cfg.SMSAPIURL,
			c.Cfg.SMSAPIKey,
			phone,
			message,
		)
		if err != nil {
			fmt.Printf("password reset SMS delivery failed: %v\n", err)
			_ = c.deleteRecoverySession(ctx, sessionID)
			genericResponse()
			return
		}
	} else if strings.EqualFold(c.Cfg.AppEnv, "development") {
		fmt.Printf(
			"[DEV ONLY] user password reset OTP: %s (expires in %d seconds)\n",
			otp,
			config.OTPExpirySeconds,
		)
	} else {
		_ = c.deleteRecoverySession(ctx, sessionID)
		genericResponse()
		return
	}

	utils.SetRecoveryCookie(w, cookieName, sessionID, c.Cfg.RecoveryCookieSecure, config.RecoverySessionTTL)
	genericResponse()
}

func (c *StudentController) VerifyOTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if len(c.Cfg.RecoverySecret) < 32 {
		utils.Error(w, http.StatusServiceUnavailable, "password recovery is not configured")
		return
	}

	var req models.StudentVerifyOTPRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	otp := strings.TrimSpace(req.OTP)
	if !utils.ValidateOTPFormat(otp) {
		utils.Error(w, http.StatusBadRequest, "otp must be 6 digits")
		return
	}

	const ownerType = "user"
	const cookieName = "user_password_recovery"

	sessionID, err := utils.GetRecoveryCookie(r, cookieName)
	if err != nil {
		utils.Error(w, http.StatusUnauthorized, "recovery session required")
		return
	}

	now := time.Now().Unix()
	resetToken, err := utils.RandomToken()
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "reset token creation failed")
		return
	}

	inputHash := utils.HashOTP(c.Cfg.RecoverySecret, sessionID, otp)
	resetHash := utils.HashResetToken(c.Cfg.RecoverySecret, sessionID, resetToken)

	status, session, err := c.verifyOTPAtomic(
		ctx, sessionID, ownerType, inputHash, resetHash, now, now+config.ResetTokenTTL,
	)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to verify otp")
		return
	}

	switch status {
	case 1:
		if err := c.auditPasswordReset(ctx, ownerType, &session.OwnerID, session.Phone, "otp_verified", getClientIP(r), r.UserAgent()); err != nil {
			fmt.Printf("user password reset audit failed: %v\n", err)
		}
		utils.Success(w, http.StatusOK, "otp verified successfully", models.StudentResetTokenResponse{ResetToken: resetToken})
	case 0:
		if err := c.auditPasswordReset(ctx, ownerType, &session.OwnerID, session.Phone, "otp_failed", getClientIP(r), r.UserAgent()); err != nil {
			fmt.Printf("user password reset audit failed: %v\n", err)
		}
		utils.Error(w, http.StatusUnauthorized, "invalid otp")
	case -1:
		utils.Error(w, http.StatusUnauthorized, "invalid or expired recovery session")
	case -2:
		utils.Error(w, http.StatusUnauthorized, "invalid recovery session")
	case -3:
		utils.Error(w, http.StatusUnauthorized, "otp already verified")
	case -4:
		utils.Error(w, http.StatusUnauthorized, "otp expired")
	case -5:
		utils.Error(w, http.StatusUnauthorized, "maximum otp attempts exceeded")
	default:
		utils.Error(w, http.StatusInternalServerError, "failed to verify otp")
	}
}

func (c *StudentController) ResetPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if len(c.Cfg.RecoverySecret) < 32 {
		utils.Error(w, http.StatusServiceUnavailable, "password recovery is not configured")
		return
	}

	var req models.StudentResetPasswordRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	resetToken := strings.TrimSpace(req.ResetToken)
	password := req.Password
	if resetToken == "" {
		utils.Error(w, http.StatusBadRequest, "reset_token is required")
		return
	}

	if err := utils.ValidatePassword(password); err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	const ownerType = "user"
	const cookieName = "user_password_recovery"

	sessionID, err := utils.GetRecoveryCookie(r, cookieName)
	if err != nil {
		utils.Error(w, http.StatusUnauthorized, "recovery session required")
		return
	}

	tokenHash := utils.HashResetToken(c.Cfg.RecoverySecret, sessionID, resetToken)

	now := time.Now().Unix()

	status, session, err := c.claimResetTokenAtomic(ctx, sessionID, ownerType, tokenHash, now)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to validate reset token")
		return
	}

	if status != 1 {
		if session.OwnerID > 0 {
			if auditErr := c.auditPasswordReset(ctx, ownerType, &session.OwnerID, session.Phone, "reset_failed", getClientIP(r), r.UserAgent()); auditErr != nil {
				fmt.Printf("user password reset audit failed: %v\n", auditErr)
			}
		}
		switch status {
		case -1, -2, -3, -5:
			utils.Error(w, http.StatusUnauthorized, "invalid recovery session or reset token")
		case -4:
			utils.Error(w, http.StatusUnauthorized, "reset token expired")
		case -6:
			utils.Error(w, http.StatusConflict, "password reset is already in progress")
		default:
			utils.Error(w, http.StatusUnauthorized, "invalid recovery session or reset token")
		}
		return
	}

	releaseClaim := func() {
		if releaseErr := c.releaseResetClaim(ctx, sessionID, tokenHash); releaseErr != nil {
			fmt.Printf("user password reset claim release failed: %v\n", releaseErr)
		}
	}

	passwordHash, err := utils.HashPassword(password)
	if err != nil {
		releaseClaim()
		utils.Error(w, http.StatusInternalServerError, "password reset failed")
		return
	}

	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		releaseClaim()
		utils.Error(w, http.StatusInternalServerError, "password reset failed")
		return
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx,
		`UPDATE students SET password = ?, version = version + 1, updated_at = ? WHERE id = ?`,
		passwordHash, now, session.OwnerID,
	)
	if err != nil {
		tx.Rollback()
		releaseClaim()
		utils.Error(w, http.StatusInternalServerError, "password reset failed")
		return
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil || rowsAffected != 1 {
		tx.Rollback()
		releaseClaim()
		utils.Error(w, http.StatusUnauthorized, "invalid recovery session")
		return
	}

	if _, err = tx.ExecContext(ctx,
		`UPDATE auth_sessions SET revoked_at = ? WHERE student_id = ? AND revoked_at IS NULL`,
		now, session.OwnerID,
	); err != nil {
		tx.Rollback()
		releaseClaim()
		utils.Error(w, http.StatusInternalServerError, "password reset failed")
		return
	}

	if _, err = tx.ExecContext(ctx,
		`INSERT INTO password_reset_audits
		 (owner_type, owner_id, phone_hash, event_type, ip_address, user_agent, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ownerType, session.OwnerID, utils.HashPhone(c.Cfg.RecoverySecret, session.Phone),
		"reset_success", getClientIP(r), r.UserAgent(), now,
	); err != nil {
		tx.Rollback()
		releaseClaim()
		utils.Error(w, http.StatusInternalServerError, "password reset failed")
		return
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "password reset failed")
		return
	}

	if err := c.consumeResetClaim(ctx, sessionID, tokenHash); err != nil {
		fmt.Printf("user recovery session consumption failed: %v\n", err)
	}

	utils.ClearRecoveryCookie(w, cookieName, c.Cfg.RecoveryCookieSecure)
	utils.Success(w, http.StatusOK, "password reset successful", nil)
}

func (c *StudentController) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if middleware.Type(r) != config.TypeAdmin {
		utils.Error(w, http.StatusForbidden, "admin access required")
		return false
	}
	return true
}

func (c *StudentController) CreateStudent(w http.ResponseWriter, r *http.Request) {
	if !c.requireAdmin(w, r) {
		return
	}

	var req models.StudentCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	name := strings.TrimSpace(req.Name)
	phone := strings.TrimSpace(req.Phone)

	if name == "" {
		utils.Error(w, http.StatusBadRequest, "name is required")
		return
	}
	if phone == "" {
		utils.Error(w, http.StatusBadRequest, "phone is required")
		return
	}
	if err := utils.ValidatePhone(phone); err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Password) == "" {
		utils.Error(w, http.StatusBadRequest, "password is required")
		return
	}
	if err := utils.ValidatePassword(req.Password); err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateStudentFields(req.ParentPhone, req.Gender); err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	enroll := req.ClassID != nil || req.RollNumber != nil
	var roll int
	if enroll {
		if req.ClassID == nil || *req.ClassID <= 0 {
			utils.Error(w, http.StatusBadRequest, "valid class_id is required to enroll the student")
			return
		}
		var err error
		if roll, err = cleanRoll(derefInt(req.RollNumber)); err != nil {
			utils.Error(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	hash, err := utils.HashPassword(req.Password)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to hash password")
		return
	}

	ctx := r.Context()
	now := time.Now().Unix()

	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to create student")
		return
	}
	defer tx.Rollback()

	result, studentUID, err := execInsertStudent(ctx, tx, studentUIDPrefix(loadLocation(c.Cfg)),
		`INSERT INTO students (
			student_uid, name, phone, password, gender, date_of_birth, parent_name, parent_phone,
			image, address, user_type, status, version, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		name, phone, hash, req.Gender, req.DateOfBirth, req.ParentName, req.ParentPhone,
		req.Image, req.Address, config.TypeStudent, config.StatusActive, 1, now, now,
	)
	if err != nil {
		if _, dup := isDuplicate(err); dup {
			utils.Error(w, http.StatusConflict, "could not generate a unique student id, please try again")
			return
		}
		var he *httpError
		if errors.As(err, &he) {
			writeHTTPError(w, err)
			return
		}
		fmt.Printf("create student failed: %v\n", err)
		utils.Error(w, http.StatusInternalServerError, "failed to create student")
		return
	}

	studentID, err := result.LastInsertId()
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to retrieve student ID")
		return
	}

	var historyID *int64
	if enroll {
		yearID, err := resolveAcademicYear(ctx, tx, req.AcademicYearID)
		if err != nil {
			writeHTTPError(w, err)
			return
		}
		id, err := insertHistory(ctx, tx, historyInput{
			StudentID: studentID,
			YearID:    yearID,
			ClassID:   *req.ClassID,
			SectionID: req.SectionID,
			GroupID:   req.GroupID,
			Roll:      roll,
		}, now)
		if err != nil {
			writeHTTPError(w, err)
			return
		}
		historyID = &id
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to create student")
		return
	}

	utils.Success(w, http.StatusCreated, "student created successfully",
		map[string]any{
			"id":          studentID,
			"student_uid": studentUID,
			"history_id":  historyID,
		},
	)
}

func (c *StudentController) GetStudents(w http.ResponseWriter, r *http.Request) {
	if !c.requireAdmin(w, r) {
		return
	}

	params := utils.GetQueryParams(r, c.Cfg.PaginationLimit)
	qb := utils.NewQueryBuilder()

	allowedSort := map[string]string{
		"id":          "s.id",
		"student_uid": "s.student_uid",
		"name":        "s.name",
		"phone":       "s.phone",
		"status":      "s.status",
		"roll_number": "h.roll_number",
		"class_id":    "h.class_id",
		"section_id":  "h.section_id",
		"created_at":  "s.created_at",
		"updated_at":  "s.updated_at",
	}

	if params.Search != "" {
		search := "%" + params.Search + "%"
		qb.Add(`(s.name LIKE ? OR s.student_uid LIKE ? OR s.phone LIKE ? OR h.roll_number LIKE ? OR s.parent_phone LIKE ?)`,
			search, search, search, search, search)
	}

	query := r.URL.Query()

	idFilters := []struct{ key, column string }{
		{"class_id", "h.class_id"},
		{"section_id", "h.section_id"},
		{"group_id", "h.group_id"},
		{"academic_year_id", "h.academic_year_id"},
	}
	for _, f := range idFilters {
		v := strings.TrimSpace(query.Get(f.key))
		if v == "" {
			continue
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			utils.Error(w, http.StatusBadRequest, "invalid "+f.key)
			return
		}
		qb.Add(f.column+` = ?`, n)
	}

	if v := strings.TrimSpace(query.Get("unenrolled")); v == "1" || v == "true" {
		qb.Add(`h.id IS NULL`)
	}

	if v := strings.TrimSpace(query.Get("status")); v != "" {
		status, err := strconv.Atoi(v)
		if err != nil || status < config.StatusActive || status > config.StatusBan {
			utils.Error(w, http.StatusBadRequest, "invalid status")
			return
		}
		qb.Add(`s.status = ?`, status)
	}

	where := qb.Where()

	var total int

	countQuery := `SELECT COUNT(*) ` + studentFrom + where

	if err := c.DB.QueryRowContext(
		r.Context(),
		countQuery,
		qb.Args...,
	).Scan(&total); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to count students")
		return
	}

	orderBy := utils.GetOrder(params.Sort, params.Order, allowedSort, "s.id")
	if params.Sort == "class_id" {
		// Keep each class in roll order across page boundaries, with unenrolled students last.
		orderBy = " ORDER BY h.class_id IS NULL, " + strings.TrimPrefix(orderBy, " ORDER BY ") + ", h.roll_number ASC, s.id ASC"
	}

	listQuery := studentSelect + where + orderBy + ` LIMIT ? OFFSET ?`

	args := append(qb.Args, params.Limit, params.Offset)

	rows, err := c.DB.QueryContext(r.Context(), listQuery, args...)

	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch students")
		return
	}

	defer rows.Close()

	students := make([]models.Student, 0)

	for rows.Next() {
		var u models.Student
		if err := scanStudent(rows, &u); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to read students")
			return
		}
		students = append(students, u)
	}

	if err := rows.Err(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to read students")
		return
	}

	pagination := utils.CalculatePagination(params.Page, params.Limit, total)

	utils.Success(w, http.StatusOK, "students fetched successfully",
		map[string]interface{}{
			"students":   students,
			"pagination": pagination,
		},
	)
}

func (c *StudentController) GetStudentByID(w http.ResponseWriter, r *http.Request) {
	if !c.requireAdmin(w, r) {
		return
	}

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Error(w, http.StatusBadRequest, "invalid student id")
		return
	}

	var user models.Student

	if err = scanStudent(
		c.DB.QueryRowContext(r.Context(), studentSelect+` WHERE s.id=?`, id), &user,
	); err != nil {
		if err == sql.ErrNoRows {
			utils.Error(w, http.StatusNotFound, "student not found")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "failed to get student")
		return
	}

	utils.Success(w, http.StatusOK, "student profile", user)
}

func (c *StudentController) Update(w http.ResponseWriter, r *http.Request) {
	if !c.requireAdmin(w, r) {
		return
	}

	ctx := r.Context()

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Error(w, http.StatusBadRequest, "invalid student id")
		return
	}

	var q models.StudentUpdateRequest
	var newImage string
	var oldImage sql.NullString
	var imageChanged, removeImage bool

	err = c.DB.QueryRowContext(ctx,
		`SELECT image FROM students WHERE id=?`, id).Scan(&oldImage)

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusNotFound, "student not found")
		} else {
			utils.Error(w, http.StatusInternalServerError, "failed to get student")
		}
		return
	}

	contentType := r.Header.Get("Content-Type")

	if strings.HasPrefix(contentType, "application/json") {
		if !decodeJSON(w, r, &q) {
			return
		}

		if q.Image != nil && strings.TrimSpace(*q.Image) == "" {
			removeImage = true
		}

	} else if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			utils.Error(w, http.StatusBadRequest, "invalid form data")
			return
		}

		if _, ok := r.Form["name"]; ok {
			v := r.FormValue("name")
			q.Name = &v
		}

		if _, ok := r.Form["phone"]; ok {
			v := r.FormValue("phone")
			q.Phone = &v
		}

		if _, ok := r.Form["gender"]; ok {
			v := r.FormValue("gender")
			q.Gender = &v
		}

		if v, ok, err := formInt64(r, "date_of_birth"); err != nil {
			utils.Error(w, http.StatusBadRequest, "invalid date_of_birth")
			return
		} else if ok {
			q.DateOfBirth = v
		}

		if _, ok := r.Form["parent_name"]; ok {
			v := r.FormValue("parent_name")
			q.ParentName = &v
		}

		if _, ok := r.Form["parent_phone"]; ok {
			v := r.FormValue("parent_phone")
			q.ParentPhone = &v
		}

		if _, ok := r.Form["address"]; ok {
			v := r.FormValue("address")
			q.Address = &v
		}

		file, header, fileErr := r.FormFile("image")

		if fileErr == nil {
			newImage, err = utils.SaveImage(
				file,
				header,
				c.Cfg.StoragePath,
				"students",
			)
			_ = file.Close()

			if err != nil {
				utils.Error(w, http.StatusBadRequest, err.Error())
				return
			}

			imageChanged = true
			q.Image = &newImage
			removeImage = false

		} else if _, exists := r.Form["image"]; exists {
			removeImage = true
			q.Image = nil
		}

	} else {
		utils.Error(w, http.StatusUnsupportedMediaType, "unsupported content type")
		return
	}

	if q.Phone != nil {
		*q.Phone = strings.TrimSpace(*q.Phone)
		if err := utils.ValidatePhone(*q.Phone); err != nil {
			if imageChanged {
				_ = utils.DeleteImage(c.Cfg.StoragePath, "students", newImage)
			}
			utils.Error(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	if err := validateStudentFields(q.ParentPhone, q.Gender); err != nil {
		if imageChanged {
			_ = utils.DeleteImage(c.Cfg.StoragePath, "students", newImage)
		}
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	fields := make([]string, 0, 11)
	args := make([]any, 0, 12)

	add := func(column string, value *string) {
		if value != nil {
			fields = append(fields, column+"=?")
			args = append(args, *value)
		}
	}

	addInt := func(column string, value *int64) {
		if value != nil {
			fields = append(fields, column+"=?")
			args = append(args, *value)
		}
	}

	add("name", q.Name)
	add("phone", q.Phone)
	add("gender", q.Gender)
	add("parent_name", q.ParentName)
	add("parent_phone", q.ParentPhone)
	add("address", q.Address)
	addInt("date_of_birth", q.DateOfBirth)

	if removeImage {
		fields = append(fields, "image=NULL")
	} else if imageChanged {
		fields = append(fields, "image=?")
		args = append(args, newImage)
	} else if q.Image != nil {
		fields = append(fields, "image=?")
		args = append(args, *q.Image)
	}

	if len(fields) == 0 {
		utils.Error(w, http.StatusBadRequest, "nothing to update")
		return
	}

	fields = append(fields, "updated_at=?")
	args = append(args, time.Now().Unix(), id)

	result, err := c.DB.ExecContext(ctx,
		`UPDATE students SET `+strings.Join(fields, ", ")+` WHERE id=?`,
		args...,
	)

	if err != nil {
		if imageChanged {
			_ = utils.DeleteImage(c.Cfg.StoragePath, "students", newImage)
		}
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			utils.Error(w, http.StatusConflict, "phone number already exists")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "failed to update student")
		return
	}

	affected, err := result.RowsAffected()
	if err != nil {
		if imageChanged {
			_ = utils.DeleteImage(c.Cfg.StoragePath, "students", newImage)
		}
		utils.Error(w, http.StatusInternalServerError, "failed to check update")
		return
	}

	if affected == 0 {
		var exists bool
		err = c.DB.QueryRowContext(ctx,
			`SELECT EXISTS(SELECT 1 FROM students WHERE id=?)`, id,
		).Scan(&exists)

		if err != nil {
			if imageChanged {
				_ = utils.DeleteImage(c.Cfg.StoragePath, "students", newImage)
			}
			utils.Error(w, http.StatusInternalServerError, "failed to verify student")
			return
		}

		if !exists {
			if imageChanged {
				_ = utils.DeleteImage(c.Cfg.StoragePath, "students", newImage)
			}
			utils.Error(w, http.StatusNotFound, "student not found")
			return
		}
	}

	if (imageChanged || removeImage) && oldImage.Valid && oldImage.String != "" {
		if err := utils.DeleteImage(
			c.Cfg.StoragePath,
			"students",
			oldImage.String,
		); err != nil {
			utils.Error(w, http.StatusInternalServerError, "student updated but old image deletion failed")
			return
		}
	}

	var updatedUser models.Student

	err = scanStudent(
		c.DB.QueryRowContext(ctx, studentSelect+` WHERE s.id=?`, id),
		&updatedUser,
	)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to get updated student")
		return
	}

	utils.Success(w, http.StatusOK, "student updated successfully", updatedUser)
}

func (c *StudentController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	if !c.requireAdmin(w, r) {
		return
	}

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Error(w, http.StatusBadRequest, "invalid student id")
		return
	}

	var q models.StudentStatusRequest
	if !decodeJSON(w, r, &q) {
		return
	}

	if q.Status != config.StatusActive &&
		q.Status != config.StatusInactive &&
		q.Status != config.StatusBan {
		utils.Error(w, http.StatusBadRequest, "invalid status")
		return
	}

	now := time.Now().Unix()

	result, err := c.DB.ExecContext(
		r.Context(),
		`UPDATE students
		 SET status = ?,
		 		version = version + 1, 
		 		updated_at = ?
		 WHERE id = ?`,
		q.Status, now, id,
	)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "status update failed")
		return
	}

	affected, err := result.RowsAffected()
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to check update")
		return
	}

	if affected == 0 {
		utils.Error(w, http.StatusNotFound, "student not found")
		return
	}

	if q.Status != config.StatusActive {
		_, err = c.DB.ExecContext(
			r.Context(),
			`UPDATE auth_sessions 
			 SET revoked_at = ?
			 WHERE student_id = ? 
			 	AND revoked_at IS NULL`,
			now, id,
		)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "status updated but session revocation failed")
			return
		}
	}

	var u models.Student
	if err := scanStudent(
		c.DB.QueryRowContext(
			r.Context(),
			studentSelect+` WHERE s.id = ?`,
			id,
		),
		&u); err != nil {
		utils.Error(w, http.StatusInternalServerError, "status updated but could not be loaded")
		return
	}

	utils.Success(w, http.StatusOK, "student status updated successfully", u)
}

func (c *StudentController) Delete(w http.ResponseWriter, r *http.Request) {
	if !c.requireAdmin(w, r) {
		return
	}

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Error(w, http.StatusBadRequest, "invalid student id")
		return
	}

	var image sql.NullString
	err = c.DB.QueryRowContext(
		r.Context(),
		`SELECT image FROM students WHERE id = ?`,
		id,
	).Scan(&image)

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusNotFound, "student not found")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "failed to get student")
		return
	}

	tx, err := c.DB.BeginTx(r.Context(), nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "delete failed")
		return
	}

	defer tx.Rollback()

	now := time.Now().Unix()

	_, err = tx.ExecContext(
		r.Context(),
		`UPDATE auth_sessions
		 SET revoked_at = ?
		 WHERE student_id = ?
		   AND revoked_at IS NULL`,
		now,
		id,
	)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to revoke student sessions")
		return
	}

	result, err := tx.ExecContext(
		r.Context(),
		`DELETE FROM students WHERE id = ?`,
		id,
	)
	if err != nil {
		if isForeignKeyRestrict(err) {
			utils.Error(w, http.StatusConflict,
				"student is still referenced by other records and cannot be deleted")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "student delete failed")
		return
	}

	affected, err := result.RowsAffected()
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to check delete")
		return
	}

	if affected == 0 {
		utils.Error(w, http.StatusNotFound, "student not found")
		return
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "delete failed")
		return
	}

	if image.Valid && image.String != "" {
		_ = utils.DeleteImage(c.Cfg.StoragePath, "students", image.String)
	}

	utils.Success(w, http.StatusOK, "student deleted successfully", nil)
}

func (c *StudentController) ForceAllLogout(w http.ResponseWriter, r *http.Request) {
	if !c.requireAdmin(w, r) {
		return
	}

	result, err := c.DB.ExecContext(
		r.Context(),
		`UPDATE auth_sessions
		 SET revoked_at = ?
		 WHERE student_id IS NOT NULL
		   AND revoked_at IS NULL`,
		time.Now().Unix(),
	)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to force logout all students")
		return
	}

	_, err = result.RowsAffected()
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to check revoked sessions")
		return
	}

	utils.Success(w, http.StatusOK, "all student sessions revoked", nil)
}

func formInt64(r *http.Request, key string) (*int64, bool, error) {
	if _, ok := r.Form[key]; !ok {
		return nil, false, nil
	}

	raw := strings.TrimSpace(r.FormValue(key))
	if raw == "" {
		return nil, false, nil
	}

	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, false, err
	}
	return &n, true, nil
}

func derefInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

func validateStudentFields(parentPhone, gender *string) error {
	if parentPhone != nil && strings.TrimSpace(*parentPhone) != "" {
		if err := utils.ValidatePhone(strings.TrimSpace(*parentPhone)); err != nil {
			return errors.New("invalid parent_phone")
		}
	}

	if gender != nil && len([]rune(*gender)) > 10 {
		return errors.New("gender must not exceed 10 characters")
	}
	return nil
}
