package controllers

import (
	"database/sql"
	"net/http"

	"school-backend-api/config"
	"school-backend-api/crud"
	"school-backend-api/models"
)

type AcademicYearController struct {
	CRUD *crud.Handler[
		models.AcademicYear,
		models.AcademicYearCreateRequest,
		models.AcademicYearUpdateRequest,
	]
}

func AcademicYear(db *sql.DB) *AcademicYearController {
	h, err := crud.New(crud.Config[
		models.AcademicYear,
		models.AcademicYearCreateRequest,
		models.AcademicYearUpdateRequest,
	]{
		DB:     db,
		Table:  "academic_sessions",
		Select: "id, academic_year, status, created_at, updated_at",

		SearchColumns: []string{"academic_year"},
		SortColumns:   []string{"id", "academic_year", "status", "created_at"},

		ListKey:        "academic_years",
		UpdateStatus:   true,
		CreateDefaults: map[string]any{"status": config.StatusActive},

		CreateMessage:       "Academic year created successfully",
		ListMessage:         "Academic years fetched successfully",
		GetMessage:          "Academic year fetched successfully",
		UpdateMessage:       "Academic year updated successfully",
		UpdateStatusMessage: "Academic year status updated successfully",
		DeleteMessage:       "Academic year deleted successfully",

		Scan: func(s crud.Scanner) (models.AcademicYear, error) {
			var y models.AcademicYear
			err := s.Scan(&y.ID, &y.AcademicYear, &y.Status, &y.CreatedAt, &y.UpdatedAt)
			return y, err
		},
	})
	if err != nil {
		panic(err)
	}
	return &AcademicYearController{CRUD: h}
}

func (c *AcademicYearController) GetAll(w http.ResponseWriter, r *http.Request) {
	c.CRUD.List(w, r)
}

func (c *AcademicYearController) GetByID(w http.ResponseWriter, r *http.Request) {
	c.CRUD.ListByID(w, r)
}

func (c *AcademicYearController) Create(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Create(w, r)
}

func (c *AcademicYearController) Update(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Update(w, r)
}

func (c *AcademicYearController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.UpdateStatus(w, r)
}

func (c *AcademicYearController) Delete(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Delete(w, r)
}
