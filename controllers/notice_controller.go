package controllers

import (
	"database/sql"
	"net/http"

	"school-backend-api/config"
	"school-backend-api/crud"
	"school-backend-api/middleware"
	"school-backend-api/models"
)

type NoticeController struct {
	CRUD *crud.Handler[
		models.Notice,
		models.NoticeCreateRequest,
		models.NoticeUpdateRequest,
	]
}

func Notice(db *sql.DB, cfg *config.Config) *NoticeController {
	h, err := crud.New(crud.Config[
		models.Notice,
		models.NoticeCreateRequest,
		models.NoticeUpdateRequest,
	]{
		DB:     db,
		Table:  "notices",
		Select: "id, title, content, file, type, created_by, status, created_at, updated_at",

		Uploads:          []crud.UploadField{crud.Single("file")},
		ImageStoragePath: cfg.StoragePath,
		ImageFolder:      "notice",

		Joins: []crud.Join{
			{Table: "admin", LocalKey: "created_by", ForeignKey: "id", Select: "name"},
		},

		SearchColumns: []string{"title", "content"},
		SortColumns:   []string{"id", "title", "type", "status", "created_at"},

		ListKey:        "notices",
		UpdateStatus:   true,
		CreateDefaults: map[string]any{"status": config.StatusActive},
		CreateInject: func(r *http.Request) map[string]any {
			return map[string]any{"created_by": middleware.ID(r)}
		},

		CreateMessage:       "Notice created successfully",
		ListMessage:         "Notices fetched successfully",
		GetMessage:          "Notice fetched successfully",
		UpdateMessage:       "Notice updated successfully",
		UpdateStatusMessage: "Notice status updated successfully",
		DeleteMessage:       "Notice deleted successfully",

		Scan: func(s crud.Scanner) (models.Notice, error) {
			var n models.Notice

			err := s.Scan(
				&n.ID,
				&n.Title,
				&n.Content,
				&n.File,
				&n.Type,
				&n.CreatedBy,
				&n.Status,
				&n.CreatedAt,
				&n.UpdatedAt,
				&n.CreatedByName,
			)

			return n, err
		},
	})

	if err != nil {
		panic(err)
	}

	return &NoticeController{CRUD: h}
}

func (c *NoticeController) PublicGetAll(w http.ResponseWriter, r *http.Request) {
	c.CRUD.PublicList(w, r)
}

func (c *NoticeController) PublicGetByID(w http.ResponseWriter, r *http.Request) {
	c.CRUD.PublicListByID(w, r)
}

func (c *NoticeController) GetAll(w http.ResponseWriter, r *http.Request) {
	c.CRUD.List(w, r)
}

func (c *NoticeController) GetByID(w http.ResponseWriter, r *http.Request) {
	c.CRUD.ListByID(w, r)
}

func (c *NoticeController) Create(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Create(w, r)
}

func (c *NoticeController) Update(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Update(w, r)
}

func (c *NoticeController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.UpdateStatus(w, r)
}

func (c *NoticeController) Delete(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Delete(w, r)
}
