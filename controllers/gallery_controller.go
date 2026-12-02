package controllers

import (
	"database/sql"
	"net/http"

	"school-backend-api/config"
	"school-backend-api/crud"
	"school-backend-api/models"
)

type GalleryController struct {
	CRUD *crud.Handler[
		models.Gallery,
		models.GalleryCreateRequest,
		models.GalleryUpdateRequest,
	]
}

func Gallery(db *sql.DB, cfg *config.Config) *GalleryController {
	h, err := crud.New(crud.Config[
		models.Gallery,
		models.GalleryCreateRequest,
		models.GalleryUpdateRequest,
	]{
		DB:     db,
		Table:  "galleries",
		Select: "id, title, description, image, status, created_at, updated_at",

		Uploads:          []crud.UploadField{crud.Single("image")},
		ImageStoragePath: cfg.StoragePath,
		ImageFolder:      "galleries",

		SearchColumns: []string{"title", "description"},
		SortColumns:   []string{"id", "title", "status", "created_at"},

		ListKey:        "galleries",
		UpdateStatus:   true,
		CreateDefaults: map[string]any{"status": config.StatusActive},

		CreateMessage:       "Gallery item created successfully",
		ListMessage:         "Gallery fetched successfully",
		GetMessage:          "Gallery item fetched successfully",
		UpdateMessage:       "Gallery item updated successfully",
		UpdateStatusMessage: "Gallery status updated successfully",
		DeleteMessage:       "Gallery item deleted successfully",

		Scan: func(s crud.Scanner) (models.Gallery, error) {
			var g models.Gallery

			err := s.Scan(
				&g.ID,
				&g.Title,
				&g.Description,
				&g.Image,
				&g.Status,
				&g.CreatedAt,
				&g.UpdatedAt,
			)

			return g, err
		},
	})

	if err != nil {
		panic(err)
	}

	return &GalleryController{CRUD: h}
}

func (c *GalleryController) PublicGetAll(w http.ResponseWriter, r *http.Request) {
	c.CRUD.PublicList(w, r)
}

func (c *GalleryController) PublicGetByID(w http.ResponseWriter, r *http.Request) {
	c.CRUD.PublicListByID(w, r)
}

func (c *GalleryController) GetAll(w http.ResponseWriter, r *http.Request) {
	c.CRUD.List(w, r)
}

func (c *GalleryController) GetByID(w http.ResponseWriter, r *http.Request) {
	c.CRUD.ListByID(w, r)
}

func (c *GalleryController) Create(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Create(w, r)
}

func (c *GalleryController) Update(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Update(w, r)
}

func (c *GalleryController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.UpdateStatus(w, r)
}

func (c *GalleryController) Delete(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Delete(w, r)
}
