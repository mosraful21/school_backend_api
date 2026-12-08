package routes

import (
	"database/sql"
	"net/http"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"school-backend-api/config"
	"school-backend-api/controllers"
	appmw "school-backend-api/middleware"
	"school-backend-api/redis"
)

func Setup(db *sql.DB, cfg *config.Config, redisClient *redis.Client) http.Handler {
	r := chi.NewRouter()

	r.Use(appmw.CORS(cfg.CORSAllowedOrigins))
	r.Use(chimw.RequestID)
	r.Use(chimw.RealIP)
	r.Use(chimw.Recoverer)
	r.Use(securityHeaders)

	r.Handle("/storage/*", http.StripPrefix(
		"/storage/",
		http.FileServer(http.Dir(cfg.StoragePath)),
	))

	authRecoveryController := &controllers.AuthRecoveryController{
		DB:  db,
		Cfg: cfg,
		RDB: redisClient.RDB,
	}

	adminController := &controllers.AdminController{
		DB:                     db,
		Cfg:                    cfg,
		AuthRecoveryController: authRecoveryController,
	}

	studentController := &controllers.StudentController{
		DB:                     db,
		Cfg:                    cfg,
		AuthRecoveryController: authRecoveryController,
	}

	fileController := &controllers.FileController{
		DB:  db,
		Cfg: cfg,
	}

	class := controllers.Class(db)
	notice := controllers.Notice(db, cfg)
	gallery := controllers.Gallery(db, cfg)
	attendance := controllers.NewAttendanceController(db, cfg)
	academicYear := controllers.AcademicYear(db)
	subject := controllers.Subject(db)
	section := controllers.Section(db)
	group := controllers.Group(db)
	classAccess := controllers.ClassAccess(db)
	studentHistory := controllers.NewStudentHistoryController(db, cfg)
	exam := controllers.NewExamController(db, cfg)

	auth := appmw.Require(cfg, db)
	studentOnly := appmw.RequireType(config.TypeStudent)

	adminAndHeadTeacher := appmw.RequireAdminRole(
		config.AdminRoleAdmin,
		config.AdminRoleHeadTeacher,
	)

	adminOnly := appmw.RequireAdminRole(config.AdminRoleAdmin)

	allAdminRoles := appmw.RequireAdminRole(
		config.AdminRoleAdmin,
		config.AdminRoleHeadTeacher,
		config.AdminRoleTeacher,
	)

	r.Route("/api/v1", func(r chi.Router) {

		r.Route("/admin", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Post("/login", adminController.Login)
				r.Post("/forgot-password", adminController.ForgotPassword)
				r.Post("/verify-otp", adminController.VerifyOTP)
				r.Post("/reset-password", adminController.ResetPassword)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, allAdminRoles)
				r.Post("/logout", adminController.Logout)
				r.Get("/me", adminController.GetMe)
				r.Put("/me", adminController.UpdateMe)
				r.Post("/password/change", adminController.ChangePassword)
				r.Get("/", adminController.GetAdmin)
				r.Get("/{id}", adminController.GetAdminByID)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, adminAndHeadTeacher)
				r.Post("/create", adminController.CreateAdmin)
				r.Put("/{id}", adminController.Update)
				r.Patch("/status/{id}", adminController.UpdateStatus)
				r.Delete("/{id}", adminController.Delete)
			})
		})

		r.Route("/students", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Post("/login", studentController.Login)
				r.Post("/forgot-password", studentController.ForgotPassword)
				r.Post("/verify-otp", studentController.VerifyOTP)
				r.Post("/reset-password", studentController.ResetPassword)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, studentOnly)
				r.Post("/logout", studentController.Logout)
				r.Get("/me", studentController.GetMe)
				r.Put("/me", studentController.UpdateMe)
				r.Post("/password/change", studentController.ChangePassword)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, allAdminRoles)
				r.Post("/", studentController.CreateStudent)
				r.Get("/", studentController.GetStudents)
				r.Get("/{id}", studentController.GetStudentByID)
				r.Put("/{id}", studentController.Update)
				r.Patch("/status/{id}", studentController.UpdateStatus)
				r.Delete("/{id}", studentController.Delete)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, adminAndHeadTeacher)
				r.Post("/force-logout", studentController.ForceAllLogout)
			})
		})

		r.Route("/student-history", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Use(auth, allAdminRoles)
				r.Get("/", studentHistory.GetAll)
				r.Get("/{id}", studentHistory.GetByID)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, adminAndHeadTeacher)
				r.Post("/", studentHistory.Create)
				r.Post("/promote", studentHistory.Promote)
				r.Put("/{id}", studentHistory.Update)
				r.Patch("/status/{id}", studentHistory.UpdateStatus)
			})
		})

		r.Route("/files", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Use(auth, allAdminRoles)
				r.Get("/", fileController.GetAll)
				r.Post("/upload", fileController.Upload)
				r.Post("/folder", fileController.CreateFolder)
				r.Patch("/{id}/rename", fileController.Rename)
				r.Patch("/{id}/move", fileController.Move)
				r.Delete("/{id}", fileController.Delete)
			})
		})

		r.Route("/academic-sessions", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Use(auth)
				r.Get("/", academicYear.GetAll)
				r.Get("/{id}", academicYear.GetByID)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, adminAndHeadTeacher)
				r.Post("/", academicYear.Create)
				r.Put("/{id}", academicYear.Update)
				r.Patch("/status/{id}", academicYear.UpdateStatus)
				r.Delete("/{id}", academicYear.Delete)
			})
		})

		r.Route("/classes", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Use(auth, allAdminRoles)
				r.Get("/", class.GetAll)
				r.Get("/{id}", class.GetByID)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, adminAndHeadTeacher)
				r.Post("/", class.Create)
				r.Put("/{id}", class.Update)
				r.Patch("/status/{id}", class.UpdateStatus)
				r.Delete("/{id}", class.Delete)
			})
		})

		r.Route("/sections", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Use(auth, allAdminRoles)
				r.Get("/", section.GetAll)
				r.Get("/{id}", section.GetByID)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, adminAndHeadTeacher)
				r.Post("/", section.Create)
				r.Put("/{id}", section.Update)
				r.Patch("/status/{id}", section.UpdateStatus)
				r.Delete("/{id}", section.Delete)
			})
		})

		r.Route("/groups", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Use(auth, allAdminRoles)
				r.Get("/", group.GetAll)
				r.Get("/{id}", group.GetByID)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, adminAndHeadTeacher)
				r.Post("/", group.Create)
				r.Put("/{id}", group.Update)
				r.Patch("/status/{id}", group.UpdateStatus)
				r.Delete("/{id}", group.Delete)
			})
		})

		r.Route("/subjects", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Use(auth)
				r.Get("/", subject.GetAll)
				r.Get("/{id}", subject.GetByID)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, adminAndHeadTeacher)
				r.Post("/", subject.Create)
				r.Put("/{id}", subject.Update)
				r.Patch("/status/{id}", subject.UpdateStatus)
				r.Delete("/{id}", subject.Delete)
			})
		})

		r.Route("/class-access", func(r chi.Router) {
			r.Use(auth, adminAndHeadTeacher)
			r.Get("/", classAccess.GetAll)
			r.Get("/{id}", classAccess.GetByID)
			r.Post("/", classAccess.Create)
			r.Put("/{id}", classAccess.Update)
			r.Patch("/status/{id}", classAccess.UpdateStatus)
			r.Delete("/{id}", classAccess.Delete)
		})

		r.Route("/notices", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Get("/", notice.PublicGetAll)
				r.Get("/{id}", notice.PublicGetByID)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, allAdminRoles)
				r.Post("/", notice.Create)
				r.Get("/manage", notice.GetAll)
				r.Get("/manage/{id}", notice.GetByID)
				r.Put("/{id}", notice.Update)
				r.Patch("/status/{id}", notice.UpdateStatus)
				r.Delete("/{id}", notice.Delete)
			})
		})

		r.Route("/galleries", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Get("/", gallery.PublicGetAll)
				r.Get("/{id}", gallery.PublicGetByID)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, allAdminRoles)
				r.Post("/", gallery.Create)
				r.Get("/manage", gallery.GetAll)
				r.Get("/manage/{id}", gallery.GetByID)
				r.Put("/{id}", gallery.Update)
				r.Patch("/status/{id}", gallery.UpdateStatus)
				r.Delete("/{id}", gallery.Delete)
			})
		})

		r.Route("/exams", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Use(auth, studentOnly)
				r.Get("/me/results", exam.GetMyResults)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, allAdminRoles)
				r.Get("/", exam.GetAll)
				r.Get("/{id}", exam.GetByID)
				r.Get("/{id}/subjects", exam.GetSubjects)
				r.Get("/{id}/results", exam.GetResults)
				r.Put("/{id}/results", exam.SaveResults)
				r.Get("/{id}/final-results", exam.GetFinalResults)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, adminAndHeadTeacher)
				r.Post("/", exam.Create)
				r.Put("/{id}", exam.Update)
				r.Patch("/status/{id}", exam.UpdateStatus)
				r.Put("/{id}/subjects", exam.SaveSubjects)
				r.Post("/{id}/classes", exam.AddClass)
				r.Patch("/{id}/classes/{scopeID}/status", exam.UpdateClassStatus)
				r.Delete("/{id}/classes/{scopeID}", exam.DeleteClass)
				r.Delete("/subjects/{id}", exam.DeleteSubject)
				r.Post("/{id}/final-results/generate", exam.GenerateFinalResults)
				r.Post("/{id}/publish", exam.Publish)
				r.Post("/{id}/unpublish", exam.Unpublish)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, adminOnly)
				r.Delete("/{id}", exam.Delete)
			})
		})

		r.Route("/attendances", func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Use(auth, studentOnly)
				r.Get("/me", attendance.GetMine)
			})

			r.Group(func(r chi.Router) {
				r.Use(auth, allAdminRoles)
				r.Post("/", attendance.Create)
				r.Get("/", attendance.GetAll)
				r.Get("/records", attendance.GetRecords)
				r.Patch("/records/{id}", attendance.UpdateRecord)
				r.Patch("/status/{id}", attendance.UpdateStatus)
				r.Get("/{id}", attendance.GetByID)
				r.Put("/{id}/records", attendance.MarkRecords)
				r.Delete("/{id}", attendance.Delete)
			})
		})
	})

	return r
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
