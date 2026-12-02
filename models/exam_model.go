package models

import "encoding/json"

type Exam struct {
	ID                int64  `json:"id"`
	AcademicYearID    int64  `json:"academic_year_id"`
	AcademicYearName  string `json:"academic_year_name"`
	ClassID           int64  `json:"class_id"`
	ClassName         string `json:"class_name"`
	Title             string `json:"title"`
	ExamType          int    `json:"exam_type"`
	StartDate         *int64 `json:"start_date"`
	Status            int    `json:"status"`
	ResultStatus      int    `json:"result_status"`
	ResultPublishedAt *int64 `json:"result_published_at"`
	CreatedAt         int64  `json:"created_at"`
	UpdatedAt         int64  `json:"updated_at"`
}

type ExamCreateRequest struct {
	AcademicYearID *int64 `json:"academic_year_id"`
	ClassID        int64  `json:"class_id"`
	Title          string `json:"title"`
	ExamType       *int   `json:"exam_type"`
	StartDate      *int64 `json:"start_date"`
}

type ExamUpdateRequest struct {
	Title     *string `json:"title"`
	ExamType  *int    `json:"exam_type"`
	StartDate *int64  `json:"start_date"`
}

type ExamStatusRequest struct {
	Status int `json:"status"`
}

type ExamSubject struct {
	ID                 int64   `json:"id"`
	ExamID             int64   `json:"exam_id"`
	AcademicYearID     int64   `json:"academic_year_id"`
	ClassID            int64   `json:"class_id"`
	SubjectID          int64   `json:"subject_id"`
	SubjectName        string  `json:"subject_name"`
	SubjectGroupID     *int64  `json:"subject_group_id"`
	WrittenFullMarks   float64 `json:"written_full_marks"`
	WrittenPassMarks   float64 `json:"written_pass_marks"`
	McqFullMarks       float64 `json:"mcq_full_marks"`
	McqPassMarks       float64 `json:"mcq_pass_marks"`
	PracticalFullMarks float64 `json:"practical_full_marks"`
	PracticalPassMarks float64 `json:"practical_pass_marks"`
	Status             int     `json:"status"`
	CreatedAt          int64   `json:"created_at"`
	UpdatedAt          int64   `json:"updated_at"`
}

type ExamSubjectInput struct {
	SubjectID          int64   `json:"subject_id"`
	WrittenFullMarks   float64 `json:"written_full_marks"`
	WrittenPassMarks   float64 `json:"written_pass_marks"`
	McqFullMarks       float64 `json:"mcq_full_marks"`
	McqPassMarks       float64 `json:"mcq_pass_marks"`
	PracticalFullMarks float64 `json:"practical_full_marks"`
	PracticalPassMarks float64 `json:"practical_pass_marks"`
	Status             *int    `json:"status"`
}

type ExamSubjectsRequest struct {
	Subjects []ExamSubjectInput `json:"subjects"`
}

type ExamResult struct {
	ID               int64    `json:"id"`
	ExamSubjectID    int64    `json:"exam_subject_id"`
	SubjectID        int64    `json:"subject_id"`
	SubjectName      string   `json:"subject_name"`
	StudentHistoryID int64    `json:"student_history_id"`
	RollNumber       int      `json:"roll_number"`
	StudentName      string   `json:"student_name"`
	WrittenMarks     float64  `json:"written_marks"`
	McqMarks         float64  `json:"mcq_marks"`
	PracticalMarks   float64  `json:"practical_marks"`
	TotalMarks       float64  `json:"total_obtained_marks"`
	GradePoint       *float64 `json:"grade_point"`
	EnteredBy        int64    `json:"entered_by"`
	UpdatedBy        *int64   `json:"updated_by"`
	CreatedAt        int64    `json:"created_at"`
	UpdatedAt        int64    `json:"updated_at"`
}

type ExamResultInput struct {
	ExamSubjectID    int64   `json:"exam_subject_id"`
	StudentHistoryID int64   `json:"student_history_id"`
	WrittenMarks     float64 `json:"written_marks"`
	McqMarks         float64 `json:"mcq_marks"`
	PracticalMarks   float64 `json:"practical_marks"`
}

type ExamResultsRequest struct {
	Results []ExamResultInput `json:"results"`
}

type ExamFinalResult struct {
	ID                 int64           `json:"id"`
	ExamID             int64           `json:"exam_id"`
	ExamTitle          string          `json:"exam_title"`
	AcademicYearID     int64           `json:"academic_year_id"`
	ClassID            int64           `json:"class_id"`
	StudentHistoryID   int64           `json:"student_history_id"`
	RollNumber         int             `json:"roll_number"`
	StudentName        string          `json:"student_name"`
	ClassName          string          `json:"class_name"`
	SectionName        *string         `json:"section_name"`
	GroupName          *string         `json:"group_name"`
	SubjectResults     json.RawMessage `json:"subject_results"`
	TotalFullMarks     float64         `json:"total_full_marks"`
	TotalObtainedMarks float64         `json:"total_obtained_marks"`
	GPA                float64         `json:"gpa"`
	PassStatus         int             `json:"pass_status"`
	CreatedAt          int64           `json:"created_at"`
	UpdatedAt          int64           `json:"updated_at"`
}

type FinalSubjectResult struct {
	SubjectID      int64   `json:"subject_id"`
	SubjectName    string  `json:"subject_name"`
	WrittenMarks   float64 `json:"written_marks"`
	McqMarks       float64 `json:"mcq_marks"`
	PracticalMarks float64 `json:"practical_marks"`
	TotalMarks     float64 `json:"total_marks"`
	FullMarks      float64 `json:"full_marks"`
	GradePoint     float64 `json:"grade_point"`
	Grade          string  `json:"grade"`
	Passed         bool    `json:"passed"`
}
