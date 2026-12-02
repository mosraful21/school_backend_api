package crud

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"school-backend-api/utils"

	"github.com/go-chi/chi/v5"
	"github.com/go-playground/validator/v10"
	"github.com/go-sql-driver/mysql"
)

func ValidateStruct(data any) error {
	validate := validator.New()
	err := validate.Struct(data)
	if err == nil {
		return nil
	}

	var validationErrors validator.ValidationErrors
	if !errors.As(err, &validationErrors) {
		return err
	}

	messages := make([]string, 0, len(validationErrors))
	for _, e := range validationErrors {
		field := e.Field()
		var message string

		switch e.Tag() {
		case "required":
			message = field + " is required"

		case "min":
			message = fmt.Sprintf("%s must be at least %s", field, e.Param())

		case "max":
			message = fmt.Sprintf("%s must not exceed %s", field, e.Param())

		case "gte":
			message = fmt.Sprintf("%s must be greater than or equal to %s", field, e.Param())

		case "lte":
			message = fmt.Sprintf("%s must be less than or equal to %s", field, e.Param())

		case "gt":
			message = fmt.Sprintf("%s must be greater than %s", field, e.Param())

		case "lt":
			message = fmt.Sprintf("%s must be less than %s", field, e.Param())

		case "email":
			message = field + " must be a valid email address"

		case "url":
			message = field + " must be a valid URL"

		case "oneof":
			message = fmt.Sprintf("%s must be one of: %s", field, e.Param())

		default:
			message = field + " is invalid"
		}
		messages = append(messages, message)
	}

	return errors.New(strings.Join(messages, ", "))
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil {
		utils.Error(w, http.StatusBadRequest, "Request body is required")
		return false
	}
	defer r.Body.Close()

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody))
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			utils.Error(w, http.StatusRequestEntityTooLarge, "Request body too large")
			return false
		}
		utils.Error(w, http.StatusBadRequest, "Invalid JSON body: "+err.Error())
		return false
	}

	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		utils.Error(w, http.StatusBadRequest, "Request body must contain a single JSON value")
		return false
	}
	return true
}

func readID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		utils.Error(w, http.StatusBadRequest, "Invalid ID")
		return 0, false
	}
	return id, true
}

func placeholders(n int) string {
	p := make([]string, n)
	for i := range p {
		p[i] = "?"
	}
	return strings.Join(p, ", ")
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func parsePositive(raw string, def, max int) (int, error) {
	if raw == "" {
		return def, nil
	}
	v, e := strconv.Atoi(raw)
	if e != nil || v < 1 {
		return 0, errors.New("Invalid positive integer")
	}
	if max > 0 && v > max {
		return max, nil
	}
	return v, nil
}

func structFields(input any, omitNil bool, skip ...string) ([]string, []any, error) {
	v := reflect.ValueOf(input)

	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil, nil, errors.New("Empty request")
		}
		v = v.Elem()
	}

	if v.Kind() != reflect.Struct {
		return nil, nil, errors.New("Request must be a struct")
	}

	t := v.Type()
	fields := []string{}
	values := []any{}

	for i := 0; i < v.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}

		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if name == "" || name == "-" {
			continue
		}

		if contains(skip, name) {
			continue
		}

		if !identifierPattern.MatchString(name) {
			return nil, nil, fmt.Errorf("Invalid JSON field %q", name)
		}

		if name == "id" || name == "created_at" || name == "updated_at" {
			continue
		}

		fv := v.Field(i)
		if fv.Kind() == reflect.Pointer {
			if fv.IsNil() {
				if omitNil {
					continue
				}
				fields = append(fields, name)
				values = append(values, nil)
				continue
			}
			fv = fv.Elem()
		}

		if (fv.Kind() == reflect.Slice || fv.Kind() == reflect.Map) && fv.IsNil() {
			if omitNil {
				continue
			}
			fields = append(fields, name)
			values = append(values, nil)
			continue
		}

		var value any

		switch fv.Kind() {
		case reflect.Slice, reflect.Map:
			if fv.Type() == reflect.TypeOf([]byte{}) {
				value = fv.Interface()
			} else {
				data, err := json.Marshal(fv.Interface())
				if err != nil {
					return nil, nil, fmt.Errorf("Failed to encode %s: %w", name, err)
				}
				value = string(data)
			}

		default:
			value = fv.Interface()
		}

		fields = append(fields, name)
		values = append(values, value)
	}

	return fields, values, nil
}

func dbError(err error, fallback string) (int, string) {
	if err == nil {
		return http.StatusInternalServerError, fallback
	}

	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		switch mysqlErr.Number {

		case 1062:
			field := duplicateField(err.Error())
			if field != "" {
				return http.StatusConflict,
					fmt.Sprintf("%s already exists", field)
			}
			return http.StatusConflict, "A record with this value already exists"

		case 1452:
			return http.StatusBadRequest, "Referenced record does not exist"

		case 1451:
			return http.StatusConflict, "Record is being used by another record"

		case 1406:
			return http.StatusBadRequest, "One or more fields exceed the maximum allowed length"

		case 1048:
			return http.StatusBadRequest, "A required database field is missing"

		case 1366, 1292:
			return http.StatusBadRequest, "Invalid field value"

		case 3819:
			return http.StatusBadRequest, "A value violates a data rule (check dates and status values)"
		}
	}
	return http.StatusInternalServerError, fallback
}

func duplicateField(err string) string {
	re := regexp.MustCompile(`(?i)for key ['"]([^'"]+)['"]`)

	match := re.FindStringSubmatch(err)
	if len(match) < 2 {
		return ""
	}
	key := match[1]
	parts := strings.Split(key, ".")
	field := parts[len(parts)-1]

	field = strings.TrimSuffix(field, "_UNIQUE")
	field = strings.TrimSuffix(field, "_unique")
	return strings.Trim(field, "`'")
}

func checkRelationField(t reflect.Type, key string) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	if t.Kind() != reflect.Struct {
		return fmt.Errorf("%s must be a struct", t)
	}

	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}

		if strings.Split(f.Tag.Get("json"), ",")[0] != key {
			continue
		}

		if f.Type.Kind() != reflect.Pointer || f.Type.Elem().Kind() != reflect.Struct {
			return fmt.Errorf("field %q of %s must be a pointer to a struct", key, t.Name())
		}
		return nil
	}
	return fmt.Errorf("%s has no field with json tag %q", t.Name(), key)
}

func (h *Handler[T, C, U]) decodeInput(w http.ResponseWriter, r *http.Request, dst any) (uploadedFiles, error) {
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "application/json") {
		if !decode(w, r, dst) {
			return nil, errors.New("invalid JSON request")
		}
		return nil, nil
	}

	if strings.HasPrefix(contentType, "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadBody)
		if err := r.ParseMultipartForm(maxUploadBody); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				utils.Error(w, http.StatusRequestEntityTooLarge, "request body too large")
			} else {
				utils.Error(w, http.StatusBadRequest, "invalid multipart form")
			}
			return nil, err
		}

		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}

		skip := append(h.uploadFieldNames(), h.relationKeys()...)
		if err := decodeMultipartFields(r, dst, skip...); err != nil {
			utils.Error(w, http.StatusBadRequest, err.Error())
			return nil, err
		}

		if err := decodeMultipartRelations(r, dst, h.relationKeys()); err != nil {
			utils.Error(w, http.StatusBadRequest, err.Error())
			return nil, err
		}

		uploaded := uploadedFiles{}

		fail := func(status int, msg string, err error) (uploadedFiles, error) {
			h.deleteUploadedFiles(uploaded)
			utils.Error(w, status, msg)
			return nil, err
		}

		for _, up := range h.cfg.Uploads {
			headers := r.MultipartForm.File[up.Field]
			if len(headers) == 0 {
				continue
			}

			if up.Kind == UploadSingle && len(headers) > 1 {
				return fail(
					http.StatusBadRequest,
					fmt.Sprintf("Only one file is allowed for %s", up.Field),
					fmt.Errorf("Multiple files sent for single upload field %q", up.Field),
				)
			}

			for _, header := range headers {
				file, err := header.Open()
				if err != nil {
					return fail(
						http.StatusBadRequest,
						fmt.Sprintf("Failed to read file for %s", up.Field),
						err,
					)
				}

				filename, saveErr := utils.SaveImage(
					file,
					header,
					h.cfg.ImageStoragePath,
					h.cfg.ImageFolder,
				)

				_ = file.Close()

				if saveErr != nil {
					return fail(http.StatusBadRequest, saveErr.Error(), saveErr)
				}

				uploaded[up.Field] = append(uploaded[up.Field], filename)
			}

			if err := setUploadValue(dst, up, uploaded[up.Field]); err != nil {
				return fail(http.StatusBadRequest, err.Error(), err)
			}
		}

		return uploaded, nil
	}

	utils.Error(
		w,
		http.StatusUnsupportedMediaType,
		"Content-Type must be application/json or multipart/form-data",
	)
	return nil, errors.New("unsupported content type")
}

func (h *Handler[T, C, U]) uploadFieldNames() []string {
	names := make([]string, 0, len(h.cfg.Uploads))
	for _, up := range h.cfg.Uploads {
		names = append(names, up.Field)
	}
	return names
}

func (h *Handler[T, C, U]) deleteUploadedFiles(files uploadedFiles) {
	for _, names := range files {
		h.deleteFileNames(names)
	}
}

func (h *Handler[T, C, U]) deleteFileNames(names []string) {
	for _, name := range names {
		if name == "" {
			continue
		}
		_ = utils.DeleteImage(h.cfg.ImageStoragePath, h.cfg.ImageFolder, name)
	}
}

func (h *Handler[T, C, U]) collectFiles(item any) uploadedFiles {
	files := uploadedFiles{}
	for _, up := range h.cfg.Uploads {
		if names := getUploadValues(item, up); len(names) > 0 {
			files[up.Field] = names
		}
	}
	return files
}

func decodeMultipartFields(r *http.Request, dst any, skipFields ...string) error {
	v := reflect.ValueOf(dst)

	if v.Kind() != reflect.Pointer || v.IsNil() {
		return errors.New("destination must be a non-nil pointer")
	}

	v = v.Elem()
	if v.Kind() != reflect.Struct {
		return errors.New("destination must be a struct")
	}

	skip := make(map[string]bool)
	for _, name := range skipFields {
		if name != "" {
			skip[name] = true
		}
	}

	t := v.Type()

	for i := 0; i < t.NumField(); i++ {
		fieldType := t.Field(i)
		fieldValue := v.Field(i)

		if !fieldType.IsExported() || !fieldValue.CanSet() {
			continue
		}

		name := strings.Split(fieldType.Tag.Get("json"), ",")[0]

		if name == "" || name == "-" || skip[name] {
			continue
		}

		values, exists := r.MultipartForm.Value[name]
		if !exists || len(values) == 0 {
			continue
		}

		if err := setStringValue(fieldValue, values[0]); err != nil {
			return fmt.Errorf("Invalid value for %s: %w", name, err)
		}
	}
	return nil
}

func decodeMultipartRelations(r *http.Request, dst any, keys []string) error {
	if len(keys) == 0 {
		return nil
	}

	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return errors.New("destination must be a non-nil pointer")
	}

	v = v.Elem()
	for _, key := range keys {
		values := r.MultipartForm.Value[key]
		if len(values) == 0 || strings.TrimSpace(values[0]) == "" {
			continue
		}

		field, ok := findStructField(v, key)
		if !ok || !field.CanSet() || field.Kind() != reflect.Pointer {
			return fmt.Errorf("relation field %q not found in request struct", key)
		}

		ptr := reflect.New(field.Type().Elem())
		dec := json.NewDecoder(strings.NewReader(values[0]))
		dec.DisallowUnknownFields()

		if err := dec.Decode(ptr.Interface()); err != nil {
			return fmt.Errorf("invalid JSON for %s: %w", key, err)
		}
		field.Set(ptr)
	}
	return nil
}

func setStringValue(field reflect.Value, value string) error {
	if field.Kind() == reflect.Pointer {
		if value == "" {
			return nil
		}

		ptr := reflect.New(field.Type().Elem())
		if err := setStringValue(ptr.Elem(), value); err != nil {
			return err
		}

		field.Set(ptr)
		return nil
	}

	switch field.Kind() {
	case reflect.String:
		field.SetString(value)

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(value, 10, field.Type().Bits())
		if err != nil {
			return err
		}
		field.SetInt(n)

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(value, 10, field.Type().Bits())
		if err != nil {
			return err
		}
		field.SetUint(n)

	case reflect.Float32, reflect.Float64:
		n, err := strconv.ParseFloat(value, field.Type().Bits())
		if err != nil {
			return err
		}
		field.SetFloat(n)

	case reflect.Bool:
		b, err := strconv.ParseBool(value)
		if err != nil {
			return err
		}
		field.SetBool(b)

	default:
		return fmt.Errorf("Unsupported form field type %s", field.Kind())
	}
	return nil
}

func findStructField(v reflect.Value, jsonField string) (reflect.Value, bool) {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return reflect.Value{}, false
		}
		v = v.Elem()
	}

	if !v.IsValid() || v.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}

	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		fieldType := t.Field(i)
		if !fieldType.IsExported() {
			continue
		}

		tag := strings.Split(fieldType.Tag.Get("json"), ",")[0]
		if tag == jsonField || strings.EqualFold(fieldType.Name, jsonField) {
			return v.Field(i), true
		}
	}
	return reflect.Value{}, false
}

func setUploadValue(dst any, up UploadField, filenames []string) error {
	if len(filenames) == 0 {
		return nil
	}

	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return errors.New("destination must be a non-nil pointer")
	}

	v = v.Elem()
	if v.Kind() != reflect.Struct {
		return errors.New("destination must be a struct")
	}

	field, ok := findStructField(v, up.Field)
	if !ok {
		return fmt.Errorf("Upload field %q not found in request struct", up.Field)
	}

	if !field.CanSet() {
		return fmt.Errorf("Upload field %q cannot be set", up.Field)
	}

	switch up.Kind {
	case UploadSingle:
		return setStringValue(field, filenames[0])

	case UploadMultiple:
		if field.Kind() == reflect.Pointer {
			if field.Type().Elem().Kind() != reflect.Slice ||
				field.Type().Elem().Elem().Kind() != reflect.String {
				return fmt.Errorf("%s must be *[]string", up.Field)
			}

			ptr := reflect.New(field.Type().Elem())
			slice := reflect.MakeSlice(field.Type().Elem(), len(filenames), len(filenames))

			for i, filename := range filenames {
				slice.Index(i).SetString(filename)
			}

			ptr.Elem().Set(slice)
			field.Set(ptr)
			return nil
		}

		if field.Kind() == reflect.Slice && field.Type().Elem().Kind() == reflect.String {
			slice := reflect.MakeSlice(field.Type(), len(filenames), len(filenames))

			for i, filename := range filenames {
				slice.Index(i).SetString(filename)
			}

			field.Set(slice)
			return nil
		}
		return fmt.Errorf("%s must be []string or *[]string", up.Field)
	}
	return fmt.Errorf("Invalid upload kind for field %q", up.Field)
}

func getUploadValues(item any, up UploadField) []string {
	if up.Field == "" {
		return nil
	}

	field, ok := findStructField(reflect.ValueOf(item), up.Field)
	if !ok {
		return nil
	}

	for field.IsValid() && (field.Kind() == reflect.Pointer || field.Kind() == reflect.Interface) {
		if field.IsNil() {
			return nil
		}
		field = field.Elem()
	}

	if !field.IsValid() {
		return nil
	}

	switch field.Kind() {
	case reflect.String:
		s := field.String()
		if s == "" {
			return nil
		}

		if up.Kind == UploadMultiple {
			var list []string
			if err := json.Unmarshal([]byte(s), &list); err == nil {
				return list
			}
		}
		return []string{s}

	case reflect.Slice:
		if field.Type().Elem().Kind() != reflect.String {
			return nil
		}

		out := make([]string, 0, field.Len())
		for i := 0; i < field.Len(); i++ {
			out = append(out, field.Index(i).String())
		}
		return out
	}
	return nil
}

func diffFiles(old, current []string) []string {
	keep := make(map[string]bool, len(current))
	for _, name := range current {
		keep[name] = true
	}

	removed := []string{}
	for _, name := range old {
		if name != "" && !keep[name] {
			removed = append(removed, name)
		}
	}
	return removed
}

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}

func isActive(item any) bool {
	field, ok := findStructField(reflect.ValueOf(item), "status")
	if !ok {
		return false
	}

	for field.Kind() == reflect.Pointer {
		if field.IsNil() {
			return false
		}
		field = field.Elem()
	}

	switch field.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return field.Int() == 1
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return field.Uint() == 1
	}
	return false
}
