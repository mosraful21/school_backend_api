package models

type Attendance struct {
	ID             int64   `json:"id"`
	AcademicYearID int64   `json:"academic_year_id"`
	ClassID        int64   `json:"class_id"`
	ClassName      string  `json:"class_name"`
	SectionID      *int64  `json:"section_id"`
	SectionName    *string `json:"section_name"`
	GroupID        *int64  `json:"group_id"`
	GroupName      *string `json:"group_name"`
	AttendanceDate int64   `json:"attendance_date"`
	Status         int     `json:"status"`
	CreatedBy      int64   `json:"created_by"`
	UpdatedBy      *int64  `json:"updated_by"`
	CreatedAt      int64   `json:"created_at"`
	UpdatedAt      int64   `json:"updated_at"`

	Total    int `json:"total"`
	Present  int `json:"present"`
	Absent   int `json:"absent"`
	Late     int `json:"late"`
	Leave    int `json:"leave"`
	Unmarked int `json:"unmarked"`
}

type AttendanceRecord struct {
	ID               int64   `json:"id"`
	AttendanceID     int64   `json:"attendance_id"`
	StudentHistoryID int64   `json:"student_history_id"`
	StudentID        int64   `json:"student_id"`
	StudentUID       string  `json:"student_uid"`
	StudentName      string  `json:"student_name"`
	RollNumber       int     `json:"roll_number"`
	AcademicYearID   int64   `json:"academic_year_id"`
	ClassID          int64   `json:"class_id"`
	SectionID        *int64  `json:"section_id"`
	GroupID          *int64  `json:"group_id"`
	AttendanceDate   int64   `json:"attendance_date"`
	Status           int     `json:"status"`
	Remarks          *string `json:"remarks"`
	MarkedBy         int64   `json:"marked_by"`
	CreatedAt        int64   `json:"created_at"`
	UpdatedAt        int64   `json:"updated_at"`
}

type AttendanceCreateRequest struct {
	ClassID        int64  `json:"class_id"`
	SectionID      *int64 `json:"section_id"`
	GroupID        *int64 `json:"group_id"`
	AcademicYearID *int64 `json:"academic_year_id"`
	Date           int64  `json:"date"`
}

type AttendanceStatusRequest struct {
	Status int `json:"status"`
}

type AttendanceMarkItem struct {
	StudentHistoryID int64   `json:"student_history_id"`
	Status           int     `json:"status"`
	Remarks          *string `json:"remarks"`
}

type AttendanceMarkRequest struct {
	Records []AttendanceMarkItem `json:"records"`
}

type AttendanceRecordUpdateRequest struct {
	Status  *int    `json:"status"`
	Remarks *string `json:"remarks"`
}
