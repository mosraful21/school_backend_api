package models

type Admin struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Phone       string  `json:"phone"`
	Image       *string `json:"image" validate:"max=255"`
	Gender      *string `json:"gender"`
	Designation *string `json:"designation"`
	SubjectsArray *string `json:"subjects_array"`
	Type        int     `json:"type"`
	Role        int     `json:"role"`
	Status      int     `json:"status"`
	Version     int64   `json:"version"`
	CreatedAt   int64   `json:"created_at"`
	UpdatedAt   int64   `json:"updated_at"`
	Password    string  `json:"-"`
}

type AdminLoginRequest struct {
	Phone    string `json:"phone"`
	Password string `json:"password"`
}

type AdminCreateRequest struct {
	Name     string `json:"name" validate:"required,min=2,max=100"`
	Role     int    `json:"role" validate:"oneof=1 2 3"`
	Phone    string `json:"phone" validate:"required,min=8,max=11"`
	Password string `json:"password" validate:"required,min=6,max=72"`
}

type AdminUpdateMeRequest struct {
	Name        *string `json:"name" validate:"min=2,max=100"`
	Phone       *string `json:"phone" validate:"min=8,max=11"`
	Image       *string `json:"image"`
	Gender      *string `json:"gender"`
	Designation *string `json:"designation"`
	SubjectsArray *string `json:"subjects_array"`
}

type AdminUpdateRequest struct {
	Name        *string `json:"name"`
	Phone       *string `json:"phone"`
	Image       *string `json:"image"`
	Gender      *string `json:"gender"`
	Designation *string `json:"designation"`
	SubjectsArray *string `json:"subjects_array"`
	Role        *int    `json:"role"`
}

type AdminStatusRequest struct {
	Status int `json:"status" validate:"oneof=1 2 3"`
}

type AdminChangePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

type AdminForgotPasswordRequest struct {
	Phone string `json:"phone"`
}

type AdminVerifyOTPRequest struct {
	OTP string `json:"otp"`
}

type AdminResetPasswordRequest struct {
	ResetToken string `json:"reset_token"`
	Password   string `json:"password"`
}

type AdminResetTokenResponse struct {
	ResetToken string `json:"reset_token"`
}
