package pantry

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
)

type condition struct {
	Field  string `json:"field"`
	Op     string `json:"op"`
	Value  any    `json:"value,omitempty"`
	Values []any  `json:"values,omitempty"`
}

type conditionGroup struct {
	Op         string      `json:"op"`
	Conditions []condition `json:"conditions"`
}

var opMap = map[string]string{
	"eq": "eq", "neq": "ne", "ne": "ne", "gt": "gt", "gte": "gte", "lt": "lt",
	"lte": "lte", "like": "like", "ilike": "like", "in": "in", "nin": "nin",
	"is": "eq", "isnot": "ne",
}

// QueryBuilder is a Supabase-style builder for one collection. Call Execute
// (or Fetch) to run a select, ByID for a single row.
type QueryBuilder struct {
	h          *httpClient
	table      string
	conds      []condition
	groupOp    string // "" (and) | "or"
	sorts      []sortField
	rangeFrom  *int
	rangeCount *int
	singleID   string
	mode       string // select | insert | update | delete
	payload    any
}

type sortField struct {
	field string
	desc  bool
}

func (q *QueryBuilder) add(field, op string, value any, values []any) *QueryBuilder {
	mapped := opMap[op]
	if mapped == "" {
		mapped = op
	}
	if mapped == "in" || mapped == "nin" {
		if values == nil {
			if arr, ok := value.([]any); ok {
				values = arr
			} else {
				values = []any{value}
			}
		}
		q.conds = append(q.conds, condition{Field: field, Op: mapped, Values: values})
	} else {
		q.conds = append(q.conds, condition{Field: field, Op: mapped, Value: value})
	}
	return q
}

// Eq adds a field = value filter.
func (q *QueryBuilder) Eq(field string, value any) *QueryBuilder {
	return q.add(field, "eq", value, nil)
}

// Neq adds a field != value filter.
func (q *QueryBuilder) Neq(field string, value any) *QueryBuilder {
	return q.add(field, "neq", value, nil)
}

// Gt adds a field > value filter.
func (q *QueryBuilder) Gt(field string, value any) *QueryBuilder {
	return q.add(field, "gt", value, nil)
}

// Gte adds a field >= value filter.
func (q *QueryBuilder) Gte(field string, value any) *QueryBuilder {
	return q.add(field, "gte", value, nil)
}

// Lt adds a field < value filter.
func (q *QueryBuilder) Lt(field string, value any) *QueryBuilder {
	return q.add(field, "lt", value, nil)
}

// Lte adds a field <= value filter.
func (q *QueryBuilder) Lte(field string, value any) *QueryBuilder {
	return q.add(field, "lte", value, nil)
}

// Like adds a field LIKE pattern filter.
func (q *QueryBuilder) Like(field, pattern string) *QueryBuilder {
	return q.add(field, "like", pattern, nil)
}

// ILike adds a case-insensitive LIKE pattern filter.
func (q *QueryBuilder) ILike(field, pattern string) *QueryBuilder {
	return q.add(field, "like", pattern, nil)
}

// In adds a field IN (...) filter.
func (q *QueryBuilder) In(field string, values []any) *QueryBuilder {
	return q.add(field, "in", nil, values)
}

// Is adds a field IS value filter (maps to eq server-side).
func (q *QueryBuilder) Is(field string, value any) *QueryBuilder {
	return q.add(field, "is", value, nil)
}

// IsNot adds a field IS NOT value filter.
func (q *QueryBuilder) IsNot(field string, value any) *QueryBuilder {
	return q.add(field, "isnot", value, nil)
}

// Or combines every condition with OR instead of AND. The API filter is one
// flat group, so this flips the whole group; there is no mixed AND/OR.
func (q *QueryBuilder) Or() *QueryBuilder {
	q.groupOp = "or"
	return q
}

// Order sorts by field. ascending=false sorts descending.
func (q *QueryBuilder) Order(field string, ascending bool) *QueryBuilder {
	q.sorts = append(q.sorts, sortField{field: field, desc: !ascending})
	return q
}

// Limit caps the number of rows.
func (q *QueryBuilder) Limit(n int) *QueryBuilder { q.rangeCount = &n; return q }

// Range sets offset/limit from an inclusive [from,to] window.
func (q *QueryBuilder) Range(from, to int) *QueryBuilder {
	q.rangeFrom = &from
	n := to - from + 1
	q.rangeCount = &n
	return q
}

// Select is a Supabase-compatibility no-op: Pantry returns rows directly.
func (q *QueryBuilder) Select(_ ...string) *QueryBuilder { return q }

// Insert sets insert mode with one row, or a slice of rows. The API creates
// one row per call, so a slice is inserted row by row in order at Execute
// time; a failure midway leaves earlier rows in place.
func (q *QueryBuilder) Insert(values any) *QueryBuilder {
	q.mode = "insert"
	q.payload = values
	return q
}

// Update sets update mode. Without ByID it resolves matching rows first and
// PATCHes each one (the API has no bulk update) — same as the JS SDK.
func (q *QueryBuilder) Update(values any) *QueryBuilder {
	q.mode = "update"
	q.payload = values
	return q
}

// Delete sets delete mode.
func (q *QueryBuilder) Delete() *QueryBuilder { q.mode = "delete"; return q }

// ByID targets one row: fetch it in select mode, or use it as the target for
// Update/Delete. In select mode it executes immediately.
func (q *QueryBuilder) ByID(ctx context.Context, id string) (Row, error) {
	q.singleID = id
	q.mode = "select"
	var row Row
	if err := q.h.doJSON(ctx, http.MethodGet, q.rowsPath("/"+escapePath(id)), nil, &row); err != nil {
		return nil, err
	}
	return row, nil
}

// Execute runs the built query and returns the matching rows.
func (q *QueryBuilder) Execute(ctx context.Context) ([]Row, error) {
	switch q.mode {
	case "insert":
		created := []Row{}
		for _, value := range insertValues(q.payload) {
			var row Row
			if err := q.h.doJSON(ctx, http.MethodPost, q.rowsPath(""), value, &row); err != nil {
				return nil, err
			}
			created = append(created, row)
		}
		return created, nil
	case "update":
		if q.singleID != "" {
			var updated Row
			if err := q.h.doJSON(ctx, http.MethodPatch, q.rowsPath("/"+escapePath(q.singleID)), q.payload, &updated); err != nil {
				return nil, err
			}
			return []Row{updated}, nil
		}
		listed, err := q.listForUpdate(ctx)
		if err != nil {
			return nil, err
		}
		updated := make([]Row, 0, len(listed))
		for _, row := range listed {
			id := fmt.Sprint(row["_id"])
			var u Row
			if err := q.h.doJSON(ctx, http.MethodPatch, q.rowsPath("/"+escapePath(id)), q.payload, &u); err != nil {
				return nil, err
			}
			updated = append(updated, u)
		}
		return updated, nil
	case "delete":
		if q.singleID != "" {
			if err := q.h.doJSON(ctx, http.MethodDelete, q.rowsPath("/"+escapePath(q.singleID)), nil, nil); err != nil {
				// doJSON with nil out still decodes the envelope for errors.
				return nil, err
			}
			return []Row{}, nil
		}
		listed, err := q.listForUpdate(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range listed {
			id := fmt.Sprint(row["_id"])
			if err := q.h.doJSON(ctx, http.MethodDelete, q.rowsPath("/"+escapePath(id)), nil, nil); err != nil {
				return nil, err
			}
		}
		return []Row{}, nil
	}
	list, err := q.ExecuteList(ctx)
	if err != nil {
		return nil, err
	}
	return list.Items, nil
}

// ExecuteList runs a select and returns the full list envelope, including the
// server-side total of rows matching the filters.
func (q *QueryBuilder) ExecuteList(ctx context.Context) (ListResult, error) {
	var list ListResult
	if err := q.h.doJSON(ctx, http.MethodGet, q.rowsPath("")+q.queryString(), nil, &list); err != nil {
		return ListResult{}, err
	}
	return list, nil
}

// Count returns the server-side total of rows matching the current filters.
// Pagination and sorting do not affect the total, so they are dropped for the
// count request (the filtered set is what the server counts).
func (q *QueryBuilder) Count(ctx context.Context) (int, error) {
	from, count, sorts := q.rangeFrom, q.rangeCount, q.sorts
	q.rangeFrom, q.rangeCount, q.sorts = nil, nil, nil
	defer func() { q.rangeFrom, q.rangeCount, q.sorts = from, count, sorts }()
	list, err := q.ExecuteList(ctx)
	if err != nil {
		return 0, err
	}
	return list.Total, nil
}

// insertValues expands a slice payload into one value per row. A non-slice
// payload is a single row.
func insertValues(payload any) []any {
	switch arr := payload.(type) {
	case []any:
		return arr
	case []map[string]any: // []Row is this same type (Row is an alias).
		out := make([]any, len(arr))
		for i, row := range arr {
			out[i] = row
		}
		return out
	}
	v := reflect.ValueOf(payload)
	if v.Kind() == reflect.Slice && v.Type().Elem().Kind() != reflect.Uint8 {
		out := make([]any, v.Len())
		for i := range out {
			out[i] = v.Index(i).Interface()
		}
		return out
	}
	return []any{payload}
}

// Fetch is an alias for Execute.
func (q *QueryBuilder) Fetch(ctx context.Context) ([]Row, error) { return q.Execute(ctx) }

func (q *QueryBuilder) listForUpdate(ctx context.Context) ([]Row, error) {
	var list ListResult
	if err := q.h.doJSON(ctx, http.MethodGet, q.rowsPath("")+q.queryString(), nil, &list); err != nil {
		return nil, err
	}
	return list.Items, nil
}

func (q *QueryBuilder) rowsPath(suffix string) string {
	return q.h.projectURL("database", "/collections/"+escapePath(q.table)+"/rows"+suffix)
}

func (q *QueryBuilder) queryString() string {
	vals := url.Values{}
	if len(q.conds) > 0 {
		op := q.groupOp
		if op == "" {
			op = "and"
		}
		raw, _ := json.Marshal(conditionGroup{Op: op, Conditions: q.conds})
		vals.Set("filter", string(raw))
	}
	if len(q.sorts) > 0 {
		parts := make([]string, len(q.sorts))
		for i, s := range q.sorts {
			prefix := ""
			if s.desc {
				prefix = "-"
			}
			parts[i] = prefix + s.field
		}
		vals.Set("sort", strings.Join(parts, ","))
	}
	if q.rangeCount != nil {
		vals.Set("limit", fmt.Sprint(*q.rangeCount))
	}
	if q.rangeFrom != nil {
		vals.Set("offset", fmt.Sprint(*q.rangeFrom))
	}
	if enc := vals.Encode(); enc != "" {
		return "?" + enc
	}
	return ""
}
