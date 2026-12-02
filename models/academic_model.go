package models

type AcademicYear struct {
	ID           int64  `json:"id"`
	AcademicYear string `json:"academic_year"`
	Status       int    `json:"status"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

type AcademicYearCreateRequest struct {
	AcademicYear string `json:"academic_year" validate:"required,max=20"`
	Status       *int   `json:"status" validate:"omitempty,oneof=1 2 3"`
}

type AcademicYearUpdateRequest struct {
	AcademicYear string `json:"academic_year" validate:"required,max=20"`
}
