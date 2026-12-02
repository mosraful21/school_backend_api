package models

type StudentHistory struct {
	ID               int64   `json:"id"`
	StudentID        int64   `json:"student_id"`
	StudentUID       string  `json:"student_uid"`
	StudentName      string  `json:"student_name"`
	AcademicYearID   int64   `json:"academic_year_id"`
	AcademicYearName string  `json:"academic_year_name"`
	ClassID          int64   `json:"class_id"`
	ClassName        string  `json:"class_name"`
	SectionID        *int64  `json:"section_id"`
	SectionName      *string `json:"section_name"`
	GroupID          *int64  `json:"group_id"`
	GroupName        *string `json:"group_name"`
	RollNumber       int     `json:"roll_number"`
	Status           int     `json:"status"`
	CreatedAt        int64   `json:"created_at"`
	UpdatedAt        int64   `json:"updated_at"`
}

type StudentHistoryCreateRequest struct {
	StudentID      int64  `json:"student_id"`
	AcademicYearID *int64 `json:"academic_year_id"`
	ClassID        int64  `json:"class_id"`
	SectionID      *int64 `json:"section_id"`
	GroupID        *int64 `json:"group_id"`
	RollNumber     int    `json:"roll_number"`
}

type StudentHistoryUpdateRequest struct {
	ClassID    *int64 `json:"class_id"`
	SectionID  *int64 `json:"section_id"`
	GroupID    *int64 `json:"group_id"`
	RollNumber *int   `json:"roll_number"`
}

type StudentHistoryStatusRequest struct {
	Status int `json:"status"`
}

type StudentHistoryPromoteRequest struct {
	FromAcademicYearID int64  `json:"from_academic_year_id"`
	FromClassID        int64  `json:"from_class_id"`
	ToAcademicYearID   int64  `json:"to_academic_year_id"`
	ToClassID          int64  `json:"to_class_id"`
	ToSectionID        *int64 `json:"to_section_id"`
	ToGroupID          *int64 `json:"to_group_id"`

	Records []StudentHistoryPromoteRecord `json:"records"`
}

type StudentHistoryPromoteRecord struct {
	StudentID  int64  `json:"student_id"`
	RollNumber int    `json:"roll_number"`
	SectionID  *int64 `json:"section_id"`
	GroupID    *int64 `json:"group_id"`
}
