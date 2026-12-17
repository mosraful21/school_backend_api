package models

type Student struct {
	ID          int64   `json:"id"`
	StudentUID  string  `json:"student_uid"`
	Name        string  `json:"name"`
	Gender      *string `json:"gender"`
	DateOfBirth *int64  `json:"date_of_birth"`
	Phone       *string `json:"phone"`
	ParentName  *string `json:"parent_name"`
	ParentPhone *string `json:"parent_phone"`
	Image       *string `json:"image"`
	Address     *string `json:"address"`
	Type        int     `json:"type"`
	Status      int     `json:"status"`
	Version     int64   `json:"version"`
	CreatedAt   int64   `json:"created_at"`
	UpdatedAt   int64   `json:"updated_at"`
	Password    string  `json:"-"`

	HistoryID      *int64  `json:"history_id"`
	AcademicYearID *int64  `json:"academic_year_id"`
	AcademicYear   *string `json:"academic_year"`
	ClassID        *int64  `json:"class_id"`
	ClassName      *string `json:"class_name"`
	SectionID      *int64  `json:"section_id"`
	SectionName    *string `json:"section_name"`
	GroupID        *int64  `json:"group_id"`
	GroupName      *string `json:"group_name"`
	RollNumber     *int    `json:"roll_number"`
}

type StudentCreateRequest struct {
	Name        string  `json:"name" validate:"required"`
	Phone       string  `json:"phone" validate:"required"`
	Password    string  `json:"password" validate:"required"`
	Gender      *string `json:"gender"`
	DateOfBirth *int64  `json:"date_of_birth"`
	ParentName  *string `json:"parent_name"`
	ParentPhone *string `json:"parent_phone"`
	Image       *string `json:"image"`
	Address     *string `json:"address"`

	AcademicYearID *int64 `json:"academic_year_id"`
	ClassID        *int64 `json:"class_id"`
	SectionID      *int64 `json:"section_id"`
	GroupID        *int64 `json:"group_id"`
	RollNumber     *int   `json:"roll_number"`
}

type StudentLoginRequest struct {
	Login      string `json:"login"`
	Phone      string `json:"phone"`
	StudentUID string `json:"student_uid"`
	Password   string `json:"password"`
}

type StudentUpdateMeRequest struct {
	Name        *string `json:"name"`
	Gender      *string `json:"gender"`
	DateOfBirth *int64  `json:"date_of_birth"`
	ParentName  *string `json:"parent_name"`
	ParentPhone *string `json:"parent_phone"`
	Image       *string `json:"image"`
	Address     *string `json:"address"`
}

type StudentUpdateRequest struct {
	Name        *string `json:"name"`
	Phone       *string `json:"phone"`
	Gender      *string `json:"gender"`
	DateOfBirth *int64  `json:"date_of_birth"`
	ParentName  *string `json:"parent_name"`
	ParentPhone *string `json:"parent_phone"`
	Image       *string `json:"image"`
	Address     *string `json:"address"`
}

type StudentStatusRequest struct {
	Status int `json:"status" validate:"oneof=1 2 3"`
}

type StudentChangePasswordRequest struct {
	OldPassword string `json:"old_password" validate:"required"`
	NewPassword string `json:"new_password" validate:"required"`
}

type StudentForgotPasswordRequest struct {
	Phone      string `json:"phone" validate:"required"`
	StudentUID string `json:"student_uid"`
}

type StudentVerifyOTPRequest struct {
	OTP string `json:"otp" validate:"required"`
}

type StudentResetPasswordRequest struct {
	ResetToken string `json:"reset_token" validate:"required"`
	Password   string `json:"password" validate:"required"`
}

type StudentResetTokenResponse struct {
	ResetToken string `json:"reset_token"`
}
