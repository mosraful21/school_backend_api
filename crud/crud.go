package crud

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"school-backend-api/config"
	"school-backend-api/utils"
)

const (
	maxJSONBody   = 5 << 20
	maxUploadBody = 10 << 20
)

var identifierPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

type Scanner interface{ Scan(dest ...any) error }

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type UploadKind int

const (
	UploadSingle   UploadKind = 1
	UploadMultiple UploadKind = 2
)

type UploadField struct {
	Field string
	Kind  UploadKind
}

func Single(field string) UploadField   { return UploadField{Field: field, Kind: UploadSingle} }
func Multiple(field string) UploadField { return UploadField{Field: field, Kind: UploadMultiple} }

type uploadedFiles map[string][]string

type Relation struct {
	Table      string
	ForeignKey string
	Key        string
	Select     string
	Fields     []string
	Required   bool
}

type Join struct {
	Table      string
	LocalKey   string
	ForeignKey string
	Select     string
}

type Config[T any, C any, U any] struct {
	DB     *sql.DB
	Table  string
	Select string

	Relations []Relation
	Joins     []Join

	Uploads          []UploadField
	ImageStoragePath string
	ImageFolder      string

	SearchColumns []string
	SortColumns   []string

	FilterColumns []string

	UpdateStatus bool
	ListKey      string

	CreateMessage       string
	ListMessage         string
	GetMessage          string
	UpdateMessage       string
	UpdateStatusMessage string
	DeleteMessage       string

	CreateDefaults map[string]any

	CreateInject func(r *http.Request) map[string]any

	ValidateCreate func(*C) error
	ValidateUpdate func(*U) error

	Scan func(Scanner) (T, error)
}

type Handler[T any, C any, U any] struct {
	cfg             Config[T, C, U]
	selectSQL       string
	fromSQL         string
	paginationLimit int
}

func relAlias(i int) string  { return fmt.Sprintf("rel%d", i) }
func joinAlias(i int) string { return fmt.Sprintf("join%d", i) }

func checkStructJSONField(t reflect.Type, name string) error {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return fmt.Errorf("expected a struct request type")
	}

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" {
			continue
		}

		jsonName := strings.Split(field.Tag.Get("json"), ",")[0]
		if jsonName == "" {
			jsonName = field.Name
		}
		if jsonName == "-" {
			continue
		}
		if jsonName == name {
			return nil
		}
	}

	return fmt.Errorf("field %q not found in request struct", name)
}

func splitColumns(list string) ([]string, error) {
	parts := strings.Split(list, ",")
	cols := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if !identifierPattern.MatchString(p) {
			return nil, fmt.Errorf("invalid column %q", p)
		}
		cols = append(cols, p)
	}
	return cols, nil
}

func qualifyColumns(alias string, cols []string) string {
	out := make([]string, 0, len(cols))
	for _, c := range cols {
		out = append(out, "`"+alias+"`.`"+c+"`")
	}
	return strings.Join(out, ", ")
}

func New[T any, C any, U any](cfg Config[T, C, U]) (*Handler[T, C, U], error) {
	if cfg.DB == nil || cfg.Scan == nil {
		return nil, errors.New("crud: DB and Scan are required")
	}

	if !identifierPattern.MatchString(cfg.Table) {
		return nil, errors.New("crud: invalid table identifier")
	}

	if strings.TrimSpace(cfg.Select) == "" {
		return nil, errors.New("crud: Select is required")
	}

	for _, col := range append(append(append([]string{}, cfg.SearchColumns...), cfg.SortColumns...), cfg.FilterColumns...) {
		if !identifierPattern.MatchString(col) {
			return nil, fmt.Errorf("crud: invalid column identifier %q", col)
		}
	}

	for col := range cfg.CreateDefaults {
		if !identifierPattern.MatchString(col) {
			return nil, fmt.Errorf("crud: invalid create default column %q", col)
		}
	}

	if len(cfg.Uploads) > 0 {
		if cfg.ImageStoragePath == "" {
			return nil, errors.New("crud: ImageStoragePath is required when Uploads is set")
		}

		seen := make(map[string]bool, len(cfg.Uploads))
		hasMultiple := false

		for _, up := range cfg.Uploads {
			if !identifierPattern.MatchString(up.Field) {
				return nil, fmt.Errorf("crud: invalid upload field %q", up.Field)
			}

			if up.Kind != UploadSingle && up.Kind != UploadMultiple {
				return nil, fmt.Errorf("crud: invalid upload kind for field %q", up.Field)
			}

			if seen[up.Field] {
				return nil, fmt.Errorf("crud: duplicate upload field %q", up.Field)
			}
			seen[up.Field] = true

			if up.Kind == UploadMultiple {
				hasMultiple = true
			}
		}

		if hasMultiple && cfg.ImageFolder == "" {
			return nil, errors.New("crud: ImageFolder is required when a Multiple upload is set")
		}
	}

	appConfig, err := config.Load()
	if err != nil {
		return nil, err
	}

	h := &Handler[T, C, U]{
		cfg:             cfg,
		paginationLimit: appConfig.PaginationLimit,
	}

	h.selectSQL = cfg.Select
	h.fromSQL = "`" + cfg.Table + "`"

	if len(cfg.Relations) > 0 || len(cfg.Joins) > 0 {
		mainCols, err := splitColumns(cfg.Select)
		if err != nil {
			return nil, fmt.Errorf("crud: Select must be plain columns when Relations or Joins are used: %w", err)
		}

		selectParts := []string{qualifyColumns(cfg.Table, mainCols)}
		seenKeys := make(map[string]bool, len(cfg.Relations))

		createType := reflect.TypeOf((*C)(nil)).Elem()
		updateType := reflect.TypeOf((*U)(nil)).Elem()

		for i, rel := range cfg.Relations {
			if !identifierPattern.MatchString(rel.Table) {
				return nil, fmt.Errorf("crud: invalid relation table %q", rel.Table)
			}

			if !identifierPattern.MatchString(rel.ForeignKey) {
				return nil, fmt.Errorf("crud: invalid relation foreign key %q", rel.ForeignKey)
			}

			if len(rel.Fields) == 0 {
				if !identifierPattern.MatchString(rel.Key) {
					return nil, fmt.Errorf("crud: invalid relation key %q", rel.Key)
				}

				if seenKeys[rel.Key] {
					return nil, fmt.Errorf("crud: duplicate relation key %q", rel.Key)
				}
				seenKeys[rel.Key] = true

				if err := checkRelationField(createType, rel.Key); err != nil {
					return nil, fmt.Errorf("crud: create request: %w", err)
				}

				if err := checkRelationField(updateType, rel.Key); err != nil {
					return nil, fmt.Errorf("crud: update request: %w", err)
				}
			} else {
				seenFields := make(map[string]bool, len(rel.Fields))

				for _, field := range rel.Fields {
					if !identifierPattern.MatchString(field) {
						return nil, fmt.Errorf("crud: invalid flat relation field %q", field)
					}

					if seenFields[field] {
						return nil, fmt.Errorf("crud: duplicate flat relation field %q", field)
					}
					seenFields[field] = true

					if err := checkStructJSONField(createType, field); err != nil {
						return nil, fmt.Errorf("crud: create request: %w", err)
					}

					if err := checkStructJSONField(updateType, field); err != nil {
						return nil, fmt.Errorf("crud: update request: %w", err)
					}
				}
			}

			cols, err := splitColumns(rel.Select)
			if err != nil {
				return nil, fmt.Errorf("crud: relation Select: %w", err)
			}

			alias := relAlias(i)

			selectParts = append(selectParts, qualifyColumns(alias, cols))

			h.fromSQL += " LEFT JOIN `" + rel.Table + "` `" + alias + "` ON `" +
				alias + "`.`" + rel.ForeignKey + "` = `" + cfg.Table + "`.`id`"
		}

		for i, j := range cfg.Joins {
			if !identifierPattern.MatchString(j.Table) {
				return nil, fmt.Errorf("crud: invalid join table %q", j.Table)
			}

			if !identifierPattern.MatchString(j.LocalKey) {
				return nil, fmt.Errorf("crud: invalid join local key %q", j.LocalKey)
			}

			foreignKey := j.ForeignKey
			if foreignKey == "" {
				foreignKey = "id"
			}

			if !identifierPattern.MatchString(foreignKey) {
				return nil, fmt.Errorf("crud: invalid join foreign key %q", foreignKey)
			}

			cols, err := splitColumns(j.Select)
			if err != nil {
				return nil, fmt.Errorf("crud: join %q Select: %w", j.Table, err)
			}

			alias := joinAlias(i)

			selectParts = append(selectParts, qualifyColumns(alias, cols))

			h.fromSQL += " LEFT JOIN `" + j.Table + "` `" + alias + "` ON `" +
				alias + "`.`" + foreignKey + "` = `" + cfg.Table + "`.`" + j.LocalKey + "`"
		}
		h.selectSQL = strings.Join(selectParts, ", ")
	}

	return h, nil
}

func (h *Handler[T, C, U]) find(r *http.Request, id int64) (T, error) {
	return h.cfg.Scan(
		h.cfg.DB.QueryRowContext(
			r.Context(),
			"SELECT "+h.selectSQL+" FROM "+h.fromSQL+
				" WHERE `"+h.cfg.Table+"`.`id` = ?", id),
	)
}

func (h *Handler[T, C, U]) message(custom, fallback string) string {
	if strings.TrimSpace(custom) != "" {
		return custom
	}
	return fallback
}

func (h *Handler[T, C, U]) relationKeys() []string {
	var keys []string
	for _, rel := range h.cfg.Relations {
		if len(rel.Fields) == 0 && rel.Key != "" {
			keys = append(keys, rel.Key)
		}
	}
	return keys
}

func (h *Handler[T, C, U]) parentExcludedFields() []string {
	fields := h.relationKeys()
	for _, rel := range h.cfg.Relations {
		if len(rel.Fields) > 0 {
			fields = append(fields, rel.Fields...)
		}
	}
	return fields
}

type relationInput struct {
	present bool
	fields  []string
	values  []any
}

func (h *Handler[T, C, U]) relationInputs(input any) ([]relationInput, error) {
	out := make([]relationInput, len(h.cfg.Relations))
	allFields, allValues, err := structFields(input, true)
	if err != nil {
		return nil, err
	}

	for i, rel := range h.cfg.Relations {
		if len(rel.Fields) > 0 {
			allowed := make(map[string]bool, len(rel.Fields))
			for _, name := range rel.Fields {
				allowed[name] = true
			}

			var fields []string
			var values []any

			for j, name := range allFields {
				if allowed[name] {
					fields = append(fields, name)
					values = append(values, allValues[j])
				}
			}

			if len(fields) > 0 {
				out[i] = relationInput{
					present: true,
					fields:  fields,
					values:  values,
				}
			}
			continue
		}

		field, ok := findStructField(reflect.ValueOf(input), rel.Key)
		if !ok || field.Kind() != reflect.Pointer || field.IsNil() {
			continue
		}

		fields, values, err := structFields(field.Interface(), true, rel.ForeignKey)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", rel.Key, err)
		}

		out[i] = relationInput{
			present: true,
			fields:  fields,
			values:  values,
		}
	}
	return out, nil
}

func anyPresent(rels []relationInput) bool {
	for _, r := range rels {
		if r.present {
			return true
		}
	}
	return false
}

func (h *Handler[T, C, U]) insertChild(ctx context.Context, ex execer, rel Relation, parentID int64, in relationInput) error {
	now := time.Now().Unix()
	fields := append(append([]string{}, in.fields...), rel.ForeignKey, "created_at", "updated_at")
	values := append(append([]any{}, in.values...), parentID, now, now)

	query := "INSERT INTO `" + rel.Table + "` (`" +
		strings.Join(fields, "`, `") +
		"`) VALUES (" + placeholders(len(fields)) + ")"
	_, err := ex.ExecContext(ctx, query, values...)
	return err
}

func (h *Handler[T, C, U]) saveChild(ctx context.Context, ex execer, rel Relation, parentID int64, in relationInput) error {
	var count int
	if err := ex.QueryRowContext(
		ctx,
		"SELECT COUNT(*) FROM `"+rel.Table+"` WHERE `"+rel.ForeignKey+"` = ?",
		parentID,
	).Scan(&count); err != nil {
		return err
	}

	if count == 0 {
		return h.insertChild(ctx, ex, rel, parentID, in)
	}

	if len(in.fields) == 0 {
		return nil
	}

	sets := make([]string, 0, len(in.fields)+1)
	for _, f := range in.fields {
		sets = append(sets, "`"+f+"` = ?")
	}
	sets = append(sets, "`updated_at` = ?")
	values := append(append([]any{}, in.values...), time.Now().Unix(), parentID)
	_, err := ex.ExecContext(
		ctx,
		"UPDATE `"+rel.Table+"` SET "+strings.Join(sets, ", ")+
			" WHERE `"+rel.ForeignKey+"` = ?",
		values...,
	)
	return err
}

func (h *Handler[T, C, U]) Create(w http.ResponseWriter, r *http.Request) {
	var input C

	uploaded, err := h.decodeInput(w, r, &input)
	if err != nil {
		return
	}

	keepFiles := false
	defer func() {
		if !keepFiles {
			h.deleteUploadedFiles(uploaded)
		}
	}()

	if err := ValidateStruct(input); err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	if h.cfg.ValidateCreate != nil {
		if err := h.cfg.ValidateCreate(&input); err != nil {
			utils.Error(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	rels, err := h.relationInputs(input)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	for i, rel := range h.cfg.Relations {
		if rel.Required && !rels[i].present {
			utils.Error(w, http.StatusBadRequest, rel.Key+" is required")
			return
		}
	}

	fields, values, err := structFields(input, true, h.parentExcludedFields()...)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	if h.cfg.CreateInject != nil {
		for key, value := range h.cfg.CreateInject(r) {
			if !identifierPattern.MatchString(key) {
				utils.Error(w, http.StatusInternalServerError, "invalid injected column")
				return
			}
			if i := indexOf(fields, key); i >= 0 {
				values[i] = value
				continue
			}
			fields = append(fields, key)
			values = append(values, value)
		}
	}

	for key, value := range h.cfg.CreateDefaults {
		if !contains(fields, key) {
			fields = append(fields, key)
			values = append(values, value)
		}
	}

	if len(fields) == 0 {
		utils.Error(w, http.StatusBadRequest, "no valid fields provided")
		return
	}

	if !contains(fields, "created_at") {
		fields = append(fields, "created_at")
		values = append(values, time.Now().Unix())
	}

	if !contains(fields, "updated_at") {
		fields = append(fields, "updated_at")
		values = append(values, time.Now().Unix())
	}

	query := "INSERT INTO `" + h.cfg.Table + "` (`" +
		strings.Join(fields, "`, `") +
		"`) VALUES (" + placeholders(len(fields)) + ")"

	var id int64

	err = func() error {
		tx, err := h.cfg.DB.BeginTx(r.Context(), nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		res, err := tx.ExecContext(r.Context(), query, values...)
		if err != nil {
			return err
		}

		id, err = res.LastInsertId()
		if err != nil {
			return err
		}

		for i, rel := range h.cfg.Relations {
			if !rels[i].present {
				continue
			}

			if err := h.insertChild(r.Context(), tx, rel, id, rels[i]); err != nil {
				return err
			}
		}

		return tx.Commit()
	}()

	if err != nil {
		status, msg := dbError(err, "failed to create Data")
		utils.Error(w, status, msg)
		return
	}

	keepFiles = true

	item, err := h.find(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "Data created but could not be loaded")
		return
	}

	utils.Success(
		w,
		http.StatusCreated,
		h.message(h.cfg.CreateMessage, "Created successfully"),
		item,
	)
}

func (h *Handler[T, C, U]) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	table := "`" + h.cfg.Table + "`"

	page, err := parsePositive(q.Get("page"), 1, 1_000_000)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, "page must be a positive integer")
		return
	}

	limit, err := parsePositive(q.Get("limit"), h.paginationLimit, 100)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, "limit must be between 1 and 100")
		return
	}

	sort := q.Get("sort")
	if !contains(h.cfg.SortColumns, sort) {
		sort = "id"
		if !contains(h.cfg.SortColumns, sort) && len(h.cfg.SortColumns) > 0 {
			sort = h.cfg.SortColumns[0]
		}
	}

	order := "ASC"
	if strings.EqualFold(q.Get("order"), "desc") {
		order = "DESC"
	} else if v := q.Get("order"); v != "" && !strings.EqualFold(v, "asc") {
		utils.Error(w, http.StatusBadRequest, "order must be asc or desc")
		return
	}

	where := []string{}
	args := []any{}

	search := strings.TrimSpace(q.Get("search"))
	if search != "" && len(h.cfg.SearchColumns) > 0 {
		pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(search) + "%"
		parts := make([]string, 0, len(h.cfg.SearchColumns))
		for _, col := range h.cfg.SearchColumns {
			parts = append(parts, table+".`"+col+"` LIKE ?")
			args = append(args, pattern)
		}
		where = append(where, "("+strings.Join(parts, " OR ")+")")
	}

	for _, col := range h.cfg.FilterColumns {
		raw := strings.TrimSpace(q.Get(col))
		if raw == "" {
			continue
		}
		n, e := strconv.ParseInt(raw, 10, 64)
		if e != nil || n <= 0 {
			utils.Error(w, http.StatusBadRequest, col+" must be a positive integer")
			return
		}
		where = append(where, table+".`"+col+"` = ?")
		args = append(args, n)
	}

	if status := strings.TrimSpace(q.Get("status")); status != "" {
		if !h.cfg.UpdateStatus {
			utils.Error(w, http.StatusBadRequest, "status filter is not supported")
			return
		}
		v, e := strconv.Atoi(status)
		if e != nil || (v != 1 && v != 2 && v != 3) {
			utils.Error(w, http.StatusBadRequest, "status must be 1, 2, or 3")
			return
		}
		where = append(where, table+".`status` = ?")
		args = append(args, v)
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := h.cfg.DB.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM "+table+whereSQL, args...).Scan(&total); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to count Data")
		return
	}

	orderSQL := " ORDER BY " + table + ".`" + sort + "` " + order
	if sort != "id" {
		orderSQL += ", " + table + ".`id` ASC"
	}

	offset := (page - 1) * limit
	query := "SELECT " + h.selectSQL + " FROM " + h.fromSQL + whereSQL + orderSQL + " LIMIT ? OFFSET ?"
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := h.cfg.DB.QueryContext(r.Context(), query, listArgs...)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to fetch Data")
		return
	}

	defer rows.Close()

	items := make([]T, 0)
	for rows.Next() {
		item, e := h.cfg.Scan(rows)
		if e != nil {
			utils.Error(w, http.StatusInternalServerError, "failed to read Data")
			return
		}
		items = append(items, item)
	}

	if err := rows.Err(); err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to read Data")
		return
	}

	key := h.cfg.ListKey
	if key == "" {
		key = "items"
	}

	utils.Success(
		w,
		http.StatusOK,
		h.message(h.cfg.ListMessage, "Data fetched successfully"),
		map[string]any{
			key:          items,
			"pagination": utils.CalculatePagination(page, limit, total),
		},
	)
}

func (h *Handler[T, C, U]) PublicList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Set("status", "1")
	r.URL.RawQuery = q.Encode()
	h.List(w, r)
}

func (h *Handler[T, C, U]) PublicListByID(w http.ResponseWriter, r *http.Request) {
	h.listByID(w, r, true)
}

func (h *Handler[T, C, U]) ListByID(w http.ResponseWriter, r *http.Request) {
	h.listByID(w, r, false)
}

func (h *Handler[T, C, U]) listByID(w http.ResponseWriter, r *http.Request, activeOnly bool) {
	id, ok := readID(w, r)
	if !ok {
		return
	}

	item, err := h.find(r, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusNotFound, "Data not found")
		} else {
			utils.Error(w, http.StatusInternalServerError, "failed to fetch Data")
		}
		return
	}

	if activeOnly && !isActive(item) {
		utils.Error(w, http.StatusNotFound, "Data not found")
		return
	}

	utils.Success(
		w,
		http.StatusOK,
		h.message(h.cfg.GetMessage, "Data fetched successfully"),
		item,
	)
}

func (h *Handler[T, C, U]) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, r)
	if !ok {
		return
	}

	oldItem, err := h.find(r, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusNotFound, "Data not found")
		} else {
			utils.Error(w, http.StatusInternalServerError, "failed to fetch Data")
		}
		return
	}

	oldFiles := h.collectFiles(oldItem)

	var input U

	uploaded, err := h.decodeInput(w, r, &input)
	if err != nil {
		return
	}

	keepFiles := false
	defer func() {
		if !keepFiles {
			h.deleteUploadedFiles(uploaded)
		}
	}()

	if err := ValidateStruct(input); err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	if h.cfg.ValidateUpdate != nil {
		if err := h.cfg.ValidateUpdate(&input); err != nil {
			utils.Error(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	rels, err := h.relationInputs(input)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	fields, values, err := structFields(input, true, h.parentExcludedFields()...)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	if len(fields) == 0 && !anyPresent(rels) {
		utils.Error(w, http.StatusBadRequest, "no fields to update")
		return
	}

	fields = append(fields, "updated_at")
	values = append(values, time.Now().Unix())

	sets := make([]string, 0, len(fields))
	for _, f := range fields {
		sets = append(sets, "`"+f+"` = ?")
	}

	values = append(values, id)

	query := "UPDATE `" + h.cfg.Table + "` SET " +
		strings.Join(sets, ", ") + " WHERE `id` = ?"

	err = func() error {
		tx, err := h.cfg.DB.BeginTx(r.Context(), nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		if _, err := tx.ExecContext(r.Context(), query, values...); err != nil {
			return err
		}

		for i, rel := range h.cfg.Relations {
			if !rels[i].present {
				continue
			}

			if err := h.saveChild(r.Context(), tx, rel, id, rels[i]); err != nil {
				return err
			}
		}

		return tx.Commit()
	}()

	if err != nil {
		status, msg := dbError(err, "failed to update Data")
		utils.Error(w, status, msg)
		return
	}

	keepFiles = true

	item, err := h.find(r, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusNotFound, "Data not found")
		} else {
			utils.Error(w, http.StatusInternalServerError, "failed to load updated Data")
		}
		return
	}

	newFiles := h.collectFiles(item)
	for field, old := range oldFiles {
		h.deleteFileNames(diffFiles(old, newFiles[field]))
	}

	utils.Success(
		w,
		http.StatusOK,
		h.message(h.cfg.UpdateMessage, "Data updated successfully"),
		item,
	)
}

func (h *Handler[T, C, U]) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	if !h.cfg.UpdateStatus {
		utils.Error(w, http.StatusNotFound, "status update is not supported")
		return
	}

	id, ok := readID(w, r)
	if !ok {
		return
	}

	var input struct {
		Status int `json:"status"`
	}

	if !decode(w, r, &input) {
		return
	}

	if input.Status != 1 && input.Status != 2 && input.Status != 3 {
		utils.Error(w, http.StatusBadRequest, "status must be 1, 2, or 3")
		return
	}

	res, err := h.cfg.DB.ExecContext(
		r.Context(),
		"UPDATE `"+h.cfg.Table+"` SET `status` = ?, `updated_at` = ? WHERE `id` = ?",
		input.Status, time.Now().Unix(), id,
	)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to update status")
		return
	}

	n, err := res.RowsAffected()
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to check status update")
		return
	}

	if n == 0 {
		if _, err := h.find(r, id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				utils.Error(w, http.StatusNotFound, "Data not found")
			} else {
				utils.Error(w, http.StatusInternalServerError, "failed to fetch Data")
			}
			return
		}
	}

	item, err := h.find(r, id)
	if err != nil {
		utils.Error(w, http.StatusInternalServerError, "failed to load updated Data")
		return
	}

	utils.Success(
		w,
		http.StatusOK,
		h.message(h.cfg.UpdateStatusMessage, "Status updated successfully"),
		item,
	)
}

func (h *Handler[T, C, U]) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, r)
	if !ok {
		return
	}

	item, err := h.find(r, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusNotFound, "Data not found")
		} else {
			utils.Error(w, http.StatusInternalServerError, "failed to fetch Data")
		}
		return
	}

	files := h.collectFiles(item)

	var affected int64

	err = func() error {
		tx, err := h.cfg.DB.BeginTx(r.Context(), nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		for _, rel := range h.cfg.Relations {
			if _, err := tx.ExecContext(
				r.Context(),
				"DELETE FROM `"+rel.Table+"` WHERE `"+rel.ForeignKey+"` = ?",
				id,
			); err != nil {
				return err
			}
		}

		res, err := tx.ExecContext(
			r.Context(),
			"DELETE FROM `"+h.cfg.Table+"` WHERE `id` = ?", id,
		)
		if err != nil {
			return err
		}

		affected, err = res.RowsAffected()
		if err != nil {
			return err
		}

		if affected == 0 {
			return nil
		}

		return tx.Commit()
	}()

	if err != nil {
		status, msg := dbError(err, "failed to delete Data")
		utils.Error(w, status, msg)
		return
	}

	if affected == 0 {
		utils.Error(w, http.StatusNotFound, "Data not found")
		return
	}

	h.deleteUploadedFiles(files)
	utils.Success(
		w,
		http.StatusOK,
		h.message(h.cfg.DeleteMessage, "Deleted successfully"),
		nil,
	)
}
