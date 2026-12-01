package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/query"
)

// maxQueryMatches is the most records a filter may match: they are then sorted and paged as GET /tickets does.
const maxQueryMatches = 10_000

// recordQueryRequest is a structured search over records.
type recordQueryRequest struct {
	// Where is the filter, the grammar of saved views' rows: {"and": [...]}, {"or": [...]}, {"not": {...}} or
	// {"column": {"op": value}} with eq, ne, lt, lte, gt, gte, in, not_in, between, like, ilike, is_null, and contains
	// (on fields, JSON). Columns: id, reference, number, type, title, description, status, state_category, priority,
	// requester_id, assignee_id, assignment_group_id, parent_id, created_at, updated_at, fields, and fields.<name> for
	// the form fields of the types searched (numbers and true/false compare as such, the rest as text).
	Where json.RawMessage `json:"where"`
	// Types limits it to these record types (default: every type in use).
	Types []string `json:"types"`
	// Sort and Dir order it as GET /tickets?sort=&dir= do.
	Sort string `json:"sort"`
	Dir  string `json:"dir"`
	// Limit (1-200, default 50) and Offset page it.
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

// recordColumns are the record's own columns a filter may name, with their types and how the query reads them.
var recordColumns = []struct{ name, typ, expr string }{
	{"id", "uuid", "t.id"},
	{"reference", "text", "(tt.prefix || t.number::text)"},
	{"number", "int8", "t.number"},
	{"type", "text", "t.type"},
	{"title", "text", "t.title"},
	{"description", "text", "t.description"},
	{"status", "text", "t.status"},
	{"state_category", "text", "t.state_category"},
	{"priority", "int2", "t.priority"},
	{"requester_id", "uuid", "t.requester_id"},
	{"assignee_id", "uuid", "t.assignee_id"},
	{"assignment_group_id", "uuid", "t.assignment_group_id"},
	{"parent_id", "uuid", "t.parent_id"},
	{"created_at", "timestamptz", "t.created_at"},
	{"updated_at", "timestamptz", "t.updated_at"},
	{"fields", "jsonb", "t.fields"},
}

// filterColumns are the columns a record filter may name for these types: the record's own, and every form field of
// the types (fields.<name>), read from the JSON as a number or true/false when the forms say so (and the stored value
// is one), else as text. A name two forms type differently is read as text.
func filterColumns(reg *apps.Registry, types []string) ([]query.Column, map[string]string) {
	cols := make([]query.Column, 0, len(recordColumns)+16)
	exprs := map[string]string{}
	for _, c := range recordColumns {
		cols = append(cols, query.Column{Name: c.name, Type: c.typ})
		exprs[c.name] = c.expr
	}
	fieldTypes := map[string]string{}
	for _, t := range types {
		f := reg.Form(t)
		for _, fd := range f.Fields {
			if _, ok := f.Extra(fd.Name); !ok {
				continue
			}
			typ := "text"
			switch fd.Type {
			case apps.FieldNumber:
				typ = "numeric"
			case apps.FieldBoolean:
				typ = "bool"
			}
			if was, ok := fieldTypes[fd.Name]; ok && was != typ {
				typ = "text"
			}
			fieldTypes[fd.Name] = typ
		}
	}
	for name, typ := range fieldTypes {
		col := "fields." + name
		lit := pgQuote(name)
		cols = append(cols, query.Column{Name: col, Type: typ})
		switch typ {
		case "numeric":
			exprs[col] = fmt.Sprintf("(CASE WHEN jsonb_typeof(t.fields->%s) = 'number' THEN (t.fields->>%s)::numeric END)", lit, lit)
		case "bool":
			exprs[col] = fmt.Sprintf("(CASE WHEN jsonb_typeof(t.fields->%s) = 'boolean' THEN (t.fields->>%s)::boolean END)", lit, lit)
		default:
			exprs[col] = fmt.Sprintf("(t.fields->>%s)", lit)
		}
	}
	return cols, exprs
}

// pgQuote is a string as an SQL literal. Field names are lowercase letters, digits and underscores (checked at
// install), so this is belt and braces.
func pgQuote(s string) string {
	out := []byte{'\''}
	for i := 0; i < len(s); i++ {
		if s[i] == '\'' {
			out = append(out, '\'')
		}
		out = append(out, s[i])
	}
	return string(append(out, '\''))
}

// QUERY /tickets (and POST /tickets/query, for networks that drop QUERY): records matching a structured filter, as
// the caller may see them, sorted and paged like GET /tickets and in the same shape. See recordQueryRequest for the
// filter; at most 10,000 records may match (422 beyond that: narrow the filter).
func (h *handlers) queryTickets(w http.ResponseWriter, r *http.Request) {
	var req recordQueryRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Limit == 0 {
		req.Limit = defaultLimit
	}
	if req.Limit < 1 || req.Limit > maxLimit || req.Offset < 0 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("limit must be 1 to %d and offset 0 or more", maxLimit))
		return
	}
	inUse := h.apps.RecordTypes()
	types := req.Types
	for _, t := range types {
		if !slices.Contains(inUse, t) {
			writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("%q is not a record type in use", t))
			return
		}
	}
	if len(types) == 0 {
		types = inUse
	}
	cols, exprs := filterColumns(h.apps, types)
	cond, params, err := query.FilterSQL(cols, exprs, req.Where)
	var fe *query.FilterError
	if errors.As(err, &fe) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "the filter cannot be used", "problems": []string{fe.Error()}})
		return
	}
	if err != nil {
		writeDBError(w, err)
		return
	}
	args := dbgen.ListTicketsParams{Limit: int32(req.Limit + 1), Offset: int32(req.Offset)} //nolint:gosec // bounded above
	if req.Types != nil {
		args.Types = req.Types
	}
	if !listSort(url.Values{"sort": {req.Sort}, "dir": {req.Dir}}, &args) {
		writeError(w, http.StatusBadRequest, `sort must be created, updated, number, priority, status, title, requester, assignee, group, type, due or fields.<name>, and dir asc or desc`)
		return
	}

	sql := "SELECT t.id FROM tasks t JOIN task_types tt ON tt.type = t.type WHERE tt.retired_at IS NULL AND t.type = ANY(" + pgQuoteArray(types) + ")"
	if cond != "" {
		sql += " AND " + cond
	}
	sql += " LIMIT " + strconv.Itoa(maxQueryMatches+1)
	p, _ := auth.PrincipalFrom(r.Context())
	var rows []dbgen.ListTicketsRow
	tooMany := false
	err = db.WithUser(r.Context(), h.pool, p.UserID, func(tx pgx.Tx) error {
		ids, err := matchingIDs(r.Context(), tx, sql, params)
		if err != nil {
			return err
		}
		if len(ids) > maxQueryMatches {
			tooMany = true
			return nil
		}
		args.Ids = ids
		rows, err = dbgen.New(tx).ListTickets(r.Context(), args)
		return err
	})
	var pgErr interface{ SQLState() string }
	switch {
	case errors.As(err, &pgErr) && (pgErr.SQLState()[:2] == "22" || pgErr.SQLState() == "42883"):
		// A value that is not one of the column's (a date that is not a date, text compared as a number).
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "the filter cannot be used", "problems": []string{err.Error()}})
		return
	case err != nil:
		writeDBError(w, err)
		return
	case tooMany:
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("more than %d records match: narrow the filter", maxQueryMatches))
		return
	}
	more := len(rows) > req.Limit
	if more {
		rows = rows[:req.Limit]
	}
	items := make([]ticketDTO, len(rows))
	for i, t := range rows {
		items[i] = toTicket(t.Task, t.TypePrefix, t.Reference, t.RequesterName, t.AssigneeName, t.AssignmentGroupName, "")
		if t.SlaDueAt.Valid {
			due := t.SlaDueAt.Time
			items[i].SLADueAt = &due
		}
		items[i].SLABreached = t.SlaBreached
		items[i].OpenIncidents, items[i].LinkedChanges = t.OpenIncidents, t.LinkedChanges
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "limit": req.Limit, "offset": req.Offset, "has_more": more})
}

// matchingIDs runs the filter's SELECT, its parameters text that Postgres reads as the type each one meets.
func matchingIDs(ctx context.Context, tx pgx.Tx, sql string, params []string) ([]uuid.UUID, error) {
	args := make([]any, 0, len(params)+1)
	args = append(args, pgx.QueryExecModeDescribeExec)
	for _, p := range params {
		args = append(args, p)
	}
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func pgQuoteArray(xs []string) string {
	out := "ARRAY["
	for i, x := range xs {
		if i > 0 {
			out += ","
		}
		out += pgQuote(x)
	}
	return out + "]::text[]"
}
