package controllers

import (
	"database/sql"
	"net/http"

	"school-backend-api/config"
	"school-backend-api/crud"
	"school-backend-api/models"
)

type ClassController struct {
	CRUD *crud.Handler[
		models.Class,
		models.ClassCreateRequest,
		models.ClassUpdateRequest,
	]
}

func Class(db *sql.DB) *ClassController {
	h, err := crud.New(crud.Config[
		models.Class,
		models.ClassCreateRequest,
		models.ClassUpdateRequest,
	]{
		DB:     db,
		Table:  "classes",
		Select: "id, name, capacity, status, created_at, updated_at",

		SearchColumns: []string{"name"},
		SortColumns:   []string{"id", "name", "capacity", "status", "created_at"},

		ListKey:        "classes",
		UpdateStatus:   true,
		CreateDefaults: map[string]any{"status": config.StatusActive},

		CreateMessage:       "Class created successfully",
		ListMessage:         "Classes fetched successfully",
		GetMessage:          "Class fetched successfully",
		UpdateMessage:       "Class updated successfully",
		UpdateStatusMessage: "Class status updated successfully",
		DeleteMessage:       "Class deleted successfully",

		Scan: func(s crud.Scanner) (models.Class, error) {
			var c models.Class
			err := s.Scan(&c.ID, &c.Name, &c.Capacity, &c.Status, &c.CreatedAt, &c.UpdatedAt)
			return c, err
		},
	})
	if err != nil {
		panic(err)
	}
	return &ClassController{CRUD: h}
}

func (c *ClassController) GetAll(w http.ResponseWriter, r *http.Request)  { c.CRUD.List(w, r) }
func (c *ClassController) GetByID(w http.ResponseWriter, r *http.Request) { c.CRUD.ListByID(w, r) }

func (c *ClassController) Create(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Create(w, r)
}

func (c *ClassController) Update(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Update(w, r)
}

func (c *ClassController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.UpdateStatus(w, r)
}

func (c *ClassController) Delete(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Delete(w, r)
}

type SectionController struct {
	CRUD *crud.Handler[
		models.Section,
		models.SectionCreateRequest,
		models.SectionUpdateRequest,
	]
}

func Section(db *sql.DB) *SectionController {
	h, err := crud.New(crud.Config[
		models.Section,
		models.SectionCreateRequest,
		models.SectionUpdateRequest,
	]{
		DB:     db,
		Table:  "sections",
		Select: "id, class_id, name, capacity, status, created_at, updated_at",

		Joins: []crud.Join{
			{Table: "classes", LocalKey: "class_id", ForeignKey: "id", Select: "name"},
		},

		SearchColumns: []string{"name"},
		SortColumns:   []string{"id", "name", "capacity", "class_id", "status", "created_at"},
		FilterColumns: []string{"class_id"},

		ListKey:        "sections",
		UpdateStatus:   true,
		CreateDefaults: map[string]any{"status": config.StatusActive},

		CreateMessage:       "Section created successfully",
		ListMessage:         "Sections fetched successfully",
		GetMessage:          "Section fetched successfully",
		UpdateMessage:       "Section updated successfully",
		UpdateStatusMessage: "Section status updated successfully",
		DeleteMessage:       "Section deleted successfully",

		Scan: func(s crud.Scanner) (models.Section, error) {
			var x models.Section
			err := s.Scan(&x.ID, &x.ClassID, &x.Name, &x.Capacity, &x.Status, &x.CreatedAt, &x.UpdatedAt, &x.ClassName)
			return x, err
		},
	})
	if err != nil {
		panic(err)
	}
	return &SectionController{CRUD: h}
}

func (c *SectionController) GetAll(w http.ResponseWriter, r *http.Request)  { c.CRUD.List(w, r) }
func (c *SectionController) GetByID(w http.ResponseWriter, r *http.Request) { c.CRUD.ListByID(w, r) }

func (c *SectionController) Create(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Create(w, r)
}

func (c *SectionController) Update(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Update(w, r)
}

func (c *SectionController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.UpdateStatus(w, r)
}

func (c *SectionController) Delete(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Delete(w, r)
}

type GroupController struct {
	CRUD *crud.Handler[
		models.Group,
		models.GroupCreateRequest,
		models.GroupUpdateRequest,
	]
}

func Group(db *sql.DB) *GroupController {
	h, err := crud.New(crud.Config[
		models.Group,
		models.GroupCreateRequest,
		models.GroupUpdateRequest,
	]{
		DB:     db,
		Table:  "groups",
		Select: "id, class_id, name, status, created_at, updated_at",

		Joins: []crud.Join{
			{Table: "classes", LocalKey: "class_id", ForeignKey: "id", Select: "name"},
		},

		SearchColumns: []string{"name"},
		SortColumns:   []string{"id", "name", "class_id", "status", "created_at"},
		FilterColumns: []string{"class_id"},

		ListKey:        "groups",
		UpdateStatus:   true,
		CreateDefaults: map[string]any{"status": config.StatusActive},

		CreateMessage:       "Group created successfully",
		ListMessage:         "Groups fetched successfully",
		GetMessage:          "Group fetched successfully",
		UpdateMessage:       "Group updated successfully",
		UpdateStatusMessage: "Group status updated successfully",
		DeleteMessage:       "Group deleted successfully",

		Scan: func(s crud.Scanner) (models.Group, error) {
			var x models.Group
			err := s.Scan(&x.ID, &x.ClassID, &x.Name, &x.Status, &x.CreatedAt, &x.UpdatedAt, &x.ClassName)
			return x, err
		},
	})
	if err != nil {
		panic(err)
	}
	return &GroupController{CRUD: h}
}

func (c *GroupController) GetAll(w http.ResponseWriter, r *http.Request)  { c.CRUD.List(w, r) }
func (c *GroupController) GetByID(w http.ResponseWriter, r *http.Request) { c.CRUD.ListByID(w, r) }

func (c *GroupController) Create(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Create(w, r)
}

func (c *GroupController) Update(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Update(w, r)
}

func (c *GroupController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.UpdateStatus(w, r)
}

func (c *GroupController) Delete(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Delete(w, r)
}

type SubjectController struct {
	CRUD *crud.Handler[
		models.Subject,
		models.SubjectCreateRequest,
		models.SubjectUpdateRequest,
	]
}

func Subject(db *sql.DB) *SubjectController {
	h, err := crud.New(crud.Config[
		models.Subject,
		models.SubjectCreateRequest,
		models.SubjectUpdateRequest,
	]{
		DB:     db,
		Table:  "subjects",
		Select: "id, class_id, group_id, name, status, created_at, updated_at",

		Joins: []crud.Join{
			{Table: "classes", LocalKey: "class_id", ForeignKey: "id", Select: "name"},
			{Table: "groups", LocalKey: "group_id", ForeignKey: "id", Select: "name"},
		},

		SearchColumns: []string{"name"},
		SortColumns:   []string{"id", "name", "class_id", "group_id", "status", "created_at"},
		FilterColumns: []string{"class_id", "group_id"},

		ListKey:        "subjects",
		UpdateStatus:   true,
		CreateDefaults: map[string]any{"status": config.StatusActive},

		CreateMessage:       "Subject created successfully",
		ListMessage:         "Subjects fetched successfully",
		GetMessage:          "Subject fetched successfully",
		UpdateMessage:       "Subject updated successfully",
		UpdateStatusMessage: "Subject status updated successfully",
		DeleteMessage:       "Subject deleted successfully",

		Scan: func(s crud.Scanner) (models.Subject, error) {
			var x models.Subject
			err := s.Scan(
				&x.ID, &x.ClassID, &x.GroupID, &x.Name, &x.Status, &x.CreatedAt, &x.UpdatedAt,
				&x.ClassName, &x.GroupName,
			)
			return x, err
		},
	})
	if err != nil {
		panic(err)
	}
	return &SubjectController{CRUD: h}
}

func (c *SubjectController) GetAll(w http.ResponseWriter, r *http.Request)  { c.CRUD.List(w, r) }
func (c *SubjectController) GetByID(w http.ResponseWriter, r *http.Request) { c.CRUD.ListByID(w, r) }

func (c *SubjectController) Create(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Create(w, r)
}

func (c *SubjectController) Update(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Update(w, r)
}

func (c *SubjectController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.UpdateStatus(w, r)
}

func (c *SubjectController) Delete(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Delete(w, r)
}

type ClassAccessController struct {
	CRUD *crud.Handler[
		models.AdminClassAccess,
		models.AdminClassAccessCreateRequest,
		models.AdminClassAccessUpdateRequest,
	]
}

func ClassAccess(db *sql.DB) *ClassAccessController {
	h, err := crud.New(crud.Config[
		models.AdminClassAccess,
		models.AdminClassAccessCreateRequest,
		models.AdminClassAccessUpdateRequest,
	]{
		DB:     db,
		Table:  "admin_class_access",
		Select: "id, admin_id, class_id, section_id, group_id, subject_id, attendance_access, status, created_at, updated_at",

		Joins: []crud.Join{
			{Table: "admin", LocalKey: "admin_id", ForeignKey: "id", Select: "name"},
			{Table: "classes", LocalKey: "class_id", ForeignKey: "id", Select: "name"},
		},

		SortColumns:   []string{"id", "admin_id", "class_id", "status", "created_at"},
		FilterColumns: []string{"admin_id", "class_id", "section_id", "group_id", "subject_id", "attendance_access"},

		ListKey:        "access",
		UpdateStatus:   true,
		CreateDefaults: map[string]any{"status": config.StatusActive},

		CreateMessage:       "Class access granted successfully",
		ListMessage:         "Class access fetched successfully",
		GetMessage:          "Class access fetched successfully",
		UpdateMessage:       "Class access updated successfully",
		UpdateStatusMessage: "Class access status updated successfully",
		DeleteMessage:       "Class access removed successfully",

		Scan: func(s crud.Scanner) (models.AdminClassAccess, error) {
			var x models.AdminClassAccess
			err := s.Scan(
				&x.ID, &x.AdminID, &x.ClassID, &x.SectionID, &x.GroupID, &x.SubjectID,
				&x.AttendanceAccess, &x.Status, &x.CreatedAt, &x.UpdatedAt,
				&x.AdminName, &x.ClassName,
			)
			return x, err
		},
	})
	if err != nil {
		panic(err)
	}
	return &ClassAccessController{CRUD: h}
}

func (c *ClassAccessController) GetAll(w http.ResponseWriter, r *http.Request) { c.CRUD.List(w, r) }
func (c *ClassAccessController) GetByID(w http.ResponseWriter, r *http.Request) {
	c.CRUD.ListByID(w, r)
}

func (c *ClassAccessController) Create(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Create(w, r)
}

func (c *ClassAccessController) Update(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Update(w, r)
}

func (c *ClassAccessController) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.UpdateStatus(w, r)
}

func (c *ClassAccessController) Delete(w http.ResponseWriter, r *http.Request) {
	if !RequireAdmin(w, r) {
		return
	}
	c.CRUD.Delete(w, r)
}
