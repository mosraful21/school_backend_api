package models

type Class struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Capacity  int    `json:"capacity"`
	Status    int    `json:"status"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type ClassCreateRequest struct {
	Name     string `json:"name" validate:"required,max=100"`
	Capacity *int   `json:"capacity" validate:"required,min=0,max=65535"`
	Status   *int   `json:"status" validate:"omitempty,oneof=1 2 3"`
}

type ClassUpdateRequest struct {
	Name     *string `json:"name" validate:"required,max=100"`
	Capacity *int    `json:"capacity" validate:"required,min=0,max=65535"`
}

type Section struct {
	ID        int64   `json:"id"`
	ClassID   int64   `json:"class_id"`
	Name      string  `json:"name"`
	Capacity  int     `json:"capacity"`
	Status    int     `json:"status"`
	CreatedAt int64   `json:"created_at"`
	UpdatedAt int64   `json:"updated_at"`
	ClassName *string `json:"class_name"`
}

type SectionCreateRequest struct {
	ClassID  int64  `json:"class_id" validate:"required,gt=0"`
	Name     string `json:"name" validate:"required,max=50"`
	Capacity *int   `json:"capacity" validate:"required,min=0,max=65535"`
	Status   *int   `json:"status" validate:"omitempty,oneof=1 2 3"`
}

type SectionUpdateRequest struct {
	Name     *string `json:"name" validate:"required,max=50"`
	Capacity *int    `json:"capacity" validate:"required,min=0,max=65535"`
}

type Group struct {
	ID        int64   `json:"id"`
	ClassID   int64   `json:"class_id"`
	Name      string  `json:"name"`
	Status    int     `json:"status"`
	CreatedAt int64   `json:"created_at"`
	UpdatedAt int64   `json:"updated_at"`
	ClassName *string `json:"class_name"`
}

type GroupCreateRequest struct {
	ClassID int64  `json:"class_id" validate:"required,gt=0"`
	Name    string `json:"name" validate:"required,max=50"`
	Status  *int   `json:"status" validate:"omitempty,oneof=1 2 3"`
}

type GroupUpdateRequest struct {
	Name *string `json:"name" validate:"required,max=50"`
}

type Subject struct {
	ID        int64   `json:"id"`
	ClassID   int64   `json:"class_id"`
	GroupID   *int64  `json:"group_id"`
	Name      string  `json:"name"`
	Status    int     `json:"status"`
	CreatedAt int64   `json:"created_at"`
	UpdatedAt int64   `json:"updated_at"`
	ClassName *string `json:"class_name"`
	GroupName *string `json:"group_name"`
}

type SubjectCreateRequest struct {
	ClassID int64  `json:"class_id" validate:"required,gt=0"`
	GroupID *int64 `json:"group_id" validate:"omitempty,gt=0"`
	Name    string `json:"name" validate:"required,max=100"`
	Status  *int   `json:"status" validate:"omitempty,oneof=1 2 3"`
}

type SubjectUpdateRequest struct {
	Name *string `json:"name" validate:"omitempty,max=100"`
}

type AdminClassAccess struct {
	ID               int64   `json:"id"`
	AdminID          int64   `json:"admin_id"`
	ClassID          int64   `json:"class_id"`
	SectionID        *int64  `json:"section_id"`
	GroupID          *int64  `json:"group_id"`
	SubjectID        *int64  `json:"subject_id"`
	AttendanceAccess int     `json:"attendance_access"`
	Status           int     `json:"status"`
	CreatedAt        int64   `json:"created_at"`
	UpdatedAt        int64   `json:"updated_at"`
	AdminName        *string `json:"admin_name"`
	ClassName        *string `json:"class_name"`
}

type AdminClassAccessCreateRequest struct {
	AdminID          int64  `json:"admin_id" validate:"required,gt=0"`
	ClassID          int64  `json:"class_id" validate:"required,gt=0"`
	SectionID        *int64 `json:"section_id" validate:"omitempty,gt=0"`
	GroupID          *int64 `json:"group_id" validate:"omitempty,gt=0"`
	SubjectID        *int64 `json:"subject_id" validate:"omitempty,gt=0"`
	AttendanceAccess *int   `json:"attendance_access" validate:"omitempty,oneof=1 2"`
	Status           *int   `json:"status" validate:"omitempty,oneof=1 2 3"`
}

type AdminClassAccessUpdateRequest struct {
	AdminID          int64 `json:"admin_id" validate:"required,gt=0"`
	AttendanceAccess *int  `json:"attendance_access" validate:"omitempty,oneof=1 2"`
}
