package controllers

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/go-sql-driver/mysql"

	"school-backend-api/config"
	"school-backend-api/models"
	"school-backend-api/utils"
)

const (
	fileKindFolder    = "folder"
	fileKindFile      = "file"
	filesFolder       = "files"
	maxFilesPerUpload = 20
	maxFileNameLen    = 255
)

var allowedFileTypes = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
	".bmp":  "image/bmp",
	".ico":  "image/x-icon",
	".pdf":  "application/pdf",
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls":  "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt":  "application/vnd.ms-powerpoint",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".csv":  "text/csv",
	".txt":  "text/plain",
	".md":   "text/plain",
	".zip":  "application/zip",
	".rar":  "application/vnd.rar",
	".7z":   "application/x-7z-compressed",
	".mp4":  "video/mp4",
	".webm": "video/webm",
	".mov":  "video/quicktime",
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
}

type FileController struct {
	DB  *sql.DB
	Cfg *config.Config
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

const fileSelect = `
	SELECT
		id,
		parent_id,
		name,
		type,
		mime_type,
		size,
		stored_name,
		created_at,
		updated_at
	FROM file_manager
`

func scanFile(s rowScanner, f *models.File) error {
	var stored sql.NullString
	if err := s.Scan(
		&f.ID,
		&f.ParentID,
		&f.Name,
		&f.Type,
		&f.FileType,
		&f.Size,
		&stored,
		&f.CreatedAt,
		&f.UpdatedAt,
	); err != nil {
		return err
	}

	f.Path = nil
	if stored.Valid && stored.String != "" {
		p := filesFolder + "/" + stored.String
		f.Path = &p
	}
	return nil
}

func (c *FileController) maxFileBytes() int64 {
	mb := c.Cfg.MaxUploadMB
	if mb <= 0 {
		mb = 20
	}
	return int64(mb) << 20
}

func cleanFileName(name string) (string, error) {
	name = strings.TrimSpace(name)

	if name == "" {
		return "", errors.New("name is required")
	}
	if !utf8.ValidString(name) {
		return "", errors.New("name is not valid text")
	}
	if len(name) > maxFileNameLen {
		return "", fmt.Errorf("name must not exceed %d bytes", maxFileNameLen)
	}
	if name == "." || name == ".." {
		return "", errors.New("invalid name")
	}
	if strings.ContainsAny(name, `/\`) {
		return "", errors.New(`name must not contain "/" or "\"`)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("name contains invalid characters")
		}
	}
	return name, nil
}

func parseFileID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	return id, err == nil && id > 0
}

func parseParentID(v string) (*int64, error) {
	v = strings.TrimSpace(v)
	if v == "" || v == "null" || v == "undefined" || v == "0" {
		return nil, nil
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id <= 0 {
		return nil, errors.New("invalid parentId")
	}
	return &id, nil
}

func isDuplicateOrDeadlock(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && (me.Number == 1062 || me.Number == 1213)
}

func lockFolder(ctx context.Context, q querier, id int64) (status int, msg string) {
	var kind string

	err := q.QueryRowContext(ctx,
		`SELECT type FROM file_manager WHERE id = ? FOR UPDATE`, id,
	).Scan(&kind)

	if errors.Is(err, sql.ErrNoRows) {
		return http.StatusNotFound, "parent folder not found"
	}
	if err != nil {
		return http.StatusInternalServerError, "failed to check parent folder"
	}
	if kind != fileKindFolder {
		return http.StatusBadRequest, "parent must be a folder"
	}
	return 0, ""
}

func nameTaken(ctx context.Context, q querier, parentID *int64, name string, excludeID int64) (bool, error) {
	var one int

	err := q.QueryRowContext(ctx,
		`SELECT 1 FROM file_manager
		 WHERE parent_id <=> ? AND name = ? AND id <> ?
		 LIMIT 1 FOR UPDATE`,
		parentID, name, excludeID,
	).Scan(&one)

	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func uniqueName(ctx context.Context, q querier, parentID *int64, name string) (string, error) {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	candidate := name

	for i := 1; i <= 1000; i++ {
		taken, err := nameTaken(ctx, q, parentID, candidate, 0)
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
	return "", errors.New("could not find a free file name")
}

func (c *FileController) getByID(ctx context.Context, q querier, id int64) (models.File, error) {
	var f models.File
	err := scanFile(q.QueryRowContext(ctx, fileSelect+` WHERE id = ?`, id), &f)
	return f, err
}

func (c *FileController) removeStored(names []string) {
	for _, n := range names {
		_ = utils.DeleteImage(c.Cfg.StoragePath, filesFolder, n)
	}
}

func (c *FileController) GetAll(w http.ResponseWriter, r *http.Request) {
	rows, err := c.DB.QueryContext(r.Context(), fileSelect+` ORDER BY id ASC`)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch files")
		return
	}
	defer rows.Close()

	items := make([]models.File, 0)

	for rows.Next() {
		var f models.File
		if err := scanFile(rows, &f); err != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to read files")
			return
		}
		items = append(items, f)
	}

	if err := rows.Err(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to read files")
		return
	}

	utils.Success(w, http.StatusOK, "files fetched successfully", items)
}

func (c *FileController) Upload(w http.ResponseWriter, r *http.Request) {
	maxFile := c.maxFileBytes()

	r.Body = http.MaxBytesReader(w, r.Body, maxFile*maxFilesPerUpload+(1<<20))

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			utils.Error(w, http.StatusRequestEntityTooLarge, "upload is too large")
			return
		}
		utils.Error(w, http.StatusBadRequest, "invalid form data")
		return
	}
	defer r.MultipartForm.RemoveAll()

	headers := r.MultipartForm.File["files"]

	if len(headers) == 0 {
		utils.Error(w, http.StatusBadRequest, "no files uploaded (field name: files)")
		return
	}
	if len(headers) > maxFilesPerUpload {
		utils.Error(w, http.StatusBadRequest, fmt.Sprintf("at most %d files per upload", maxFilesPerUpload))
		return
	}

	parentID, err := parseParentID(r.FormValue("parentId"))
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	type saved struct {
		displayName string
		storedName  string
		mimeType    string
		size        int64
	}

	savedFiles := make([]saved, 0, len(headers))
	storedNames := make([]string, 0, len(headers))

	cleanup := func() { c.removeStored(storedNames) }

	for _, h := range headers {
		name, err := cleanFileName(filepath.Base(strings.ReplaceAll(h.Filename, `\`, "/")))
		if err != nil {
			cleanup()
			utils.Error(w, http.StatusBadRequest, "invalid file name: "+err.Error())
			return
		}

		ext := strings.ToLower(filepath.Ext(name))
		mimeType, ok := allowedFileTypes[ext]
		if !ok {
			cleanup()
			utils.Error(w, http.StatusBadRequest, fmt.Sprintf("file type %q is not allowed", ext))
			return
		}

		if h.Size > maxFile {
			cleanup()
			utils.Error(w, http.StatusRequestEntityTooLarge,
				fmt.Sprintf("%s is larger than %d MB", name, maxFile>>20))
			return
		}

		storedName, size, err := c.saveUpload(h, ext, maxFile)
		if err != nil {
			cleanup()
			var ve validationError
			if errors.As(err, &ve) {
				utils.Error(w, http.StatusBadRequest, name+": "+ve.Error())
				return
			}
			utils.Error(w, http.StatusInternalServerError, "failed to save file")
			return
		}

		storedNames = append(storedNames, storedName)
		savedFiles = append(savedFiles, saved{name, storedName, mimeType, size})
	}

	tx, err := c.DB.BeginTx(r.Context(), nil)
	if err != nil {
		cleanup()
		utils.Error(w, http.StatusInternalServerError, "upload failed")
		return
	}
	defer tx.Rollback()

	if parentID != nil {
		if status, msg := lockFolder(r.Context(), tx, *parentID); status != 0 {
			cleanup()
			utils.Error(w, status, msg)
			return
		}
	}

	now := time.Now().Unix()
	ids := make([]int64, 0, len(savedFiles))

	for _, s := range savedFiles {
		name, err := uniqueName(r.Context(), tx, parentID, s.displayName)
		if err != nil {
			cleanup()
			if isDuplicateOrDeadlock(err) {
				utils.Error(w, http.StatusConflict, "please retry the upload")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "upload failed")
			return
		}

		res, err := tx.ExecContext(r.Context(),
			`INSERT INTO file_manager
				(parent_id, name, type, mime_type, size, stored_name, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			parentID, name, fileKindFile, s.mimeType, s.size, s.storedName, now, now,
		)
		if err != nil {
			cleanup()
			if isDuplicateOrDeadlock(err) {
				utils.Error(w, http.StatusConflict, "please retry the upload")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "upload failed")
			return
		}

		id, err := res.LastInsertId()
		if err != nil {
			cleanup()
			utils.Error(w, http.StatusInternalServerError, "upload failed")
			return
		}
		ids = append(ids, id)
	}

	items := make([]models.File, 0, len(ids))
	for _, id := range ids {
		f, err := c.getByID(r.Context(), tx, id)
		if err != nil {
			cleanup()
			utils.Error(w, http.StatusInternalServerError, "files uploaded but could not be loaded")
			return
		}
		items = append(items, f)
	}

	if err := tx.Commit(); err != nil {
		cleanup()
		utils.Error(w, http.StatusInternalServerError, "upload failed")
		return
	}

	utils.Success(w, http.StatusCreated, "files uploaded successfully", items)
}

type validationError string

func (e validationError) Error() string { return string(e) }

func (c *FileController) saveUpload(h *multipart.FileHeader, ext string, maxBytes int64) (string, int64, error) {
	src, err := h.Open()
	if err != nil {
		return "", 0, err
	}
	defer src.Close()

	head := make([]byte, 512)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", 0, err
	}
	head = head[:n]

	detected := http.DetectContentType(head)

	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".ico":
		if !strings.HasPrefix(detected, "image/") {
			return "", 0, validationError("file content is not a valid image")
		}
	case ".pdf":
		if !strings.HasPrefix(string(head), "%PDF") {
			return "", 0, validationError("file content is not a valid PDF")
		}
	}

	rnd := make([]byte, 16)
	if _, err := rand.Read(rnd); err != nil {
		return "", 0, err
	}
	storedName := hex.EncodeToString(rnd) + ext

	dir := filepath.Join(c.Cfg.StoragePath, filesFolder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", 0, err
	}

	path := filepath.Join(dir, storedName)
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", 0, err
	}

	written, copyErr := io.Copy(dst, io.LimitReader(io.MultiReader(bytes.NewReader(head), src), maxBytes+1))
	closeErr := dst.Close()

	if copyErr != nil || closeErr != nil {
		_ = os.Remove(path)
		if copyErr != nil {
			return "", 0, copyErr
		}
		return "", 0, closeErr
	}

	if written > maxBytes {
		_ = os.Remove(path)
		return "", 0, validationError(fmt.Sprintf("file is larger than %d MB", maxBytes>>20))
	}

	return storedName, written, nil
}

func (c *FileController) CreateFolder(w http.ResponseWriter, r *http.Request) {
	var q models.FileFolderRequest
	if !decodeJSON(w, r, &q) {
		return
	}

	name, err := cleanFileName(q.Name)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	tx, err := c.DB.BeginTx(r.Context(), nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to create folder")
		return
	}
	defer tx.Rollback()

	if q.ParentID != nil {
		if *q.ParentID <= 0 {
			utils.Error(w, http.StatusBadRequest, "invalid parentId")
			return
		}
		if status, msg := lockFolder(r.Context(), tx, *q.ParentID); status != 0 {
			utils.Error(w, status, msg)
			return
		}
	}

	taken, err := nameTaken(r.Context(), tx, q.ParentID, name, 0)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to create folder")
		return
	}
	if taken {
		utils.Error(w, http.StatusConflict, "a file or folder with this name already exists here")
		return
	}

	now := time.Now().Unix()

	res, err := tx.ExecContext(r.Context(),
		`INSERT INTO file_manager
			(parent_id, name, type, size, created_at, updated_at)
		 VALUES (?, ?, ?, 0, ?, ?)`,
		q.ParentID, name, fileKindFolder, now, now,
	)
	if err != nil {
		if isDuplicateOrDeadlock(err) {
			utils.Error(w, http.StatusConflict, "a file or folder with this name already exists here")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "failed to create folder")
		return
	}

	id, err := res.LastInsertId()
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to create folder")
		return
	}

	f, err := c.getByID(r.Context(), tx, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "folder created but could not be loaded")
		return
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to create folder")
		return
	}

	utils.Success(w, http.StatusCreated, "folder created successfully", f)
}

func (c *FileController) Rename(w http.ResponseWriter, r *http.Request) {
	id, ok := parseFileID(r)
	if !ok {
		utils.Error(w, http.StatusBadRequest, "invalid file id")
		return
	}

	var q models.FileRenameRequest
	if !decodeJSON(w, r, &q) {
		return
	}

	name, err := cleanFileName(q.Name)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	tx, err := c.DB.BeginTx(r.Context(), nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "rename failed")
		return
	}
	defer tx.Rollback()

	var parentID *int64
	err = tx.QueryRowContext(r.Context(),
		`SELECT parent_id FROM file_manager WHERE id = ? FOR UPDATE`, id,
	).Scan(&parentID)

	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "file not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "rename failed")
		return
	}

	taken, err := nameTaken(r.Context(), tx, parentID, name, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "rename failed")
		return
	}
	if taken {
		utils.Error(w, http.StatusConflict, "a file or folder with this name already exists here")
		return
	}

	if _, err := tx.ExecContext(r.Context(),
		`UPDATE file_manager SET name = ?, updated_at = ? WHERE id = ?`,
		name, time.Now().Unix(), id,
	); err != nil {
		if isDuplicateOrDeadlock(err) {
			utils.Error(w, http.StatusConflict, "a file or folder with this name already exists here")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "rename failed")
		return
	}

	f, err := c.getByID(r.Context(), tx, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "renamed but could not be loaded")
		return
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "rename failed")
		return
	}

	utils.Success(w, http.StatusOK, "renamed successfully", f)
}

func (c *FileController) Move(w http.ResponseWriter, r *http.Request) {
	id, ok := parseFileID(r)
	if !ok {
		utils.Error(w, http.StatusBadRequest, "invalid file id")
		return
	}

	var q models.FileMoveRequest
	if !decodeJSON(w, r, &q) {
		return
	}

	if q.ParentID != nil && *q.ParentID <= 0 {
		q.ParentID = nil
	}

	tx, err := c.DB.BeginTx(r.Context(), nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "move failed")
		return
	}
	defer tx.Rollback()

	var (
		kind     string
		name     string
		oldPlace *int64
	)

	err = tx.QueryRowContext(r.Context(),
		`SELECT type, name, parent_id FROM file_manager WHERE id = ? FOR UPDATE`, id,
	).Scan(&kind, &name, &oldPlace)

	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "file not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "move failed")
		return
	}

	same := (oldPlace == nil && q.ParentID == nil) ||
		(oldPlace != nil && q.ParentID != nil && *oldPlace == *q.ParentID)

	if !same {
		if q.ParentID != nil {
			if status, msg := lockFolder(r.Context(), tx, *q.ParentID); status != 0 {
				utils.Error(w, status, msg)
				return
			}

			if kind == fileKindFolder {
				cur := q.ParentID
				for hops := 0; cur != nil; hops++ {
					if *cur == id || hops > 1000 {
						utils.Error(w, http.StatusBadRequest, "a folder cannot be moved into itself or its subfolder")
						return
					}

					var next *int64
					if err := tx.QueryRowContext(r.Context(),
						`SELECT parent_id FROM file_manager WHERE id = ?`, *cur,
					).Scan(&next); err != nil {
						utils.Error(w, http.StatusInternalServerError, "move failed")
						return
					}
					cur = next
				}
			}
		}

		taken, err := nameTaken(r.Context(), tx, q.ParentID, name, id)
		if err != nil {
			utils.Error(w, http.StatusInternalServerError, "move failed")
			return
		}
		if taken {
			utils.Error(w, http.StatusConflict, "a file or folder with this name already exists in the destination")
			return
		}

		if _, err := tx.ExecContext(r.Context(),
			`UPDATE file_manager SET parent_id = ?, updated_at = ? WHERE id = ?`,
			q.ParentID, time.Now().Unix(), id,
		); err != nil {
			if isDuplicateOrDeadlock(err) {
				utils.Error(w, http.StatusConflict, "a file or folder with this name already exists in the destination")
				return
			}
			utils.Error(w, http.StatusInternalServerError, "move failed")
			return
		}
	}

	f, err := c.getByID(r.Context(), tx, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "moved but could not be loaded")
		return
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "move failed")
		return
	}

	utils.Success(w, http.StatusOK, "moved successfully", f)
}

func (c *FileController) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := parseFileID(r)
	if !ok {
		utils.Error(w, http.StatusBadRequest, "invalid file id")
		return
	}

	tx, err := c.DB.BeginTx(r.Context(), nil)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "delete failed")
		return
	}
	defer tx.Rollback()

	var (
		kind   string
		stored sql.NullString
	)

	err = tx.QueryRowContext(r.Context(),
		`SELECT type, stored_name FROM file_manager WHERE id = ? FOR UPDATE`, id,
	).Scan(&kind, &stored)

	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "file not found")
		return
	}
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "delete failed")
		return
	}

	storedNames := make([]string, 0)
	if stored.Valid && stored.String != "" {
		storedNames = append(storedNames, stored.String)
	}

	levels := [][]int64{{id}}

	if kind == fileKindFolder {
		current := []int64{id}

		for depth := 0; len(current) > 0; depth++ {
			if depth > 1000 {
				utils.Error(w, http.StatusBadRequest, "folder tree is too deep")
				return
			}

			next := make([]int64, 0)

			for _, parent := range current {
				rows, err := tx.QueryContext(r.Context(),
					`SELECT id, stored_name FROM file_manager WHERE parent_id = ? FOR UPDATE`, parent)
				if err != nil {
					utils.Error(w, http.StatusInternalServerError, "delete failed")
					return
				}

				for rows.Next() {
					var childID int64
					var childStored sql.NullString

					if err := rows.Scan(&childID, &childStored); err != nil {
						rows.Close()
						utils.Error(w, http.StatusInternalServerError, "delete failed")
						return
					}

					next = append(next, childID)
					if childStored.Valid && childStored.String != "" {
						storedNames = append(storedNames, childStored.String)
					}
				}

				err = rows.Err()
				rows.Close()
				if err != nil {
					utils.Error(w, http.StatusInternalServerError, "delete failed")
					return
				}
			}

			if len(next) > 0 {
				levels = append(levels, next)
			}
			current = next
		}
	}

	for i := len(levels) - 1; i >= 0; i-- {
		ids := levels[i]

		for start := 0; start < len(ids); start += 500 {
			end := start + 500
			if end > len(ids) {
				end = len(ids)
			}
			chunk := ids[start:end]

			args := make([]any, len(chunk))
			for j, v := range chunk {
				args[j] = v
			}

			if _, err := tx.ExecContext(r.Context(),
				`DELETE FROM file_manager WHERE id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")+`)`,
				args...,
			); err != nil {
				utils.Error(w, http.StatusInternalServerError, "delete failed")
				return
			}
		}
	}

	if err := tx.Commit(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "delete failed")
		return
	}

	c.removeStored(storedNames)

	utils.Success(w, http.StatusOK, "deleted successfully", nil)
}
