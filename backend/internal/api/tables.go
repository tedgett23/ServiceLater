package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/cmdb"
	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/records"
)

// Apps' tables (docs/apps-platform.md §8.5): reference data an app defines, such as the customers app's companies.
// The definitions come from the registry; the rows from app_rows, read and written as the caller (data:read:<table>,
// data:write:<table>, row-level security). A row's fields are checked against its table here, as a CMDB item's are
// against its class.

// tableDTO is a table as the pages and pickers use it.
type tableDTO struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Plural      string `json:"plural"`
	Description string `json:"description,omitempty"`
	App         string `json:"app"`
	// Display is the field that names a row.
	Display string           `json:"display"`
	Fields  []apps.FormField `json:"fields"`
	// CanWrite says the reader may add, change and delete rows.
	CanWrite bool `json:"can_write"`
}

// rowDTO is one row of a table.
type rowDTO struct {
	ID    uuid.UUID `json:"id"`
	Table string    `json:"table"`
	// Display is the row's name: its display field's value.
	Display string         `json:"display"`
	Fields  map[string]any `json:"fields"`
	// RefLabels are the names to show for its reference fields' values, by id (single rows).
	RefLabels map[string]string `json:"ref_labels,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

func toTableDTO(t *apps.Table, p auth.Principal) tableDTO {
	return tableDTO{Name: t.Name, Label: t.Label, Plural: t.Plural, Description: t.Description, App: t.App, Display: t.Display,
		Fields: t.Fields, CanWrite: p.Perms.CanData(authz.DataWrite, t.Name)}
}

func toRowDTO(r dbgen.AppRow) rowDTO {
	fields := map[string]any{}
	_ = json.Unmarshal(r.Fields, &fields)
	return rowDTO{ID: r.ID, Table: r.TableName, Display: r.Display, Fields: fields, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time}
}

// tableFor is the table a request names, when the reader may read its rows (verb write: change them). A table the
// reader may not read is as missing as one that does not exist.
func (h *handlers) tableFor(r *http.Request, verb string) (*apps.Table, error) {
	t := h.apps.Table(chi.URLParam(r, "table"))
	p, _ := auth.PrincipalFrom(r.Context())
	if t == nil || !p.Perms.CanData(authz.DataRead, t.Name) {
		return nil, notFound()
	}
	if verb == authz.DataWrite && !p.Perms.CanData(authz.DataWrite, t.Name) {
		return nil, forbidden(fmt.Sprintf("changing %s needs the %s permission", strings.ToLower(t.Plural), authz.Data(authz.DataWrite, t.Name)))
	}
	return t, nil
}

// GET /tables: the apps' tables the reader may read, by label, with their fields.
func (h *handlers) listTables(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	out := []tableDTO{}
	for _, t := range h.apps.Tables() {
		if p.Perms.CanData(authz.DataRead, t.Name) {
			out = append(out, toTableDTO(t, p))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// GET /tables/{table} (data:read:<table>): one table and its fields.
func (h *handlers) getTable(w http.ResponseWriter, r *http.Request) {
	t, err := h.tableFor(r, authz.DataRead)
	if err != nil {
		writeDBError(w, err)
		return
	}
	p, _ := auth.PrincipalFrom(r.Context())
	writeJSON(w, http.StatusOK, toTableDTO(t, p))
}

// GET /tables/{table}/rows?q=&limit=&offset= (data:read:<table>): a table's rows by name, those whose name contains q
// when given, with how many there are.
func (h *handlers) listRows(w http.ResponseWriter, r *http.Request) {
	t, err := h.tableFor(r, authz.DataRead)
	if err != nil {
		writeDBError(w, err)
		return
	}
	qs := r.URL.Query()
	limit, offset := defaultLimit, 0
	if !intParam(w, qs.Get("limit"), "limit", 1, maxLimit, &limit) || !intParam(w, qs.Get("offset"), "offset", 0, 1<<30, &offset) {
		return
	}
	var search pgtype.Text
	if s := strings.TrimSpace(qs.Get("q")); s != "" {
		search = pgtype.Text{String: likeEscape(s), Valid: true}
	}
	out := []rowDTO{}
	var total int64
	labels := map[string]string{}
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		rows, err := q.ListRows(r.Context(), dbgen.ListRowsParams{TableName: t.Name, Q: search, Lim: int32(limit), Off: int32(offset)}) //nolint:gosec // bounded above
		if err != nil {
			return err
		}
		for _, x := range rows {
			out = append(out, toRowDTO(x))
		}
		if total, err = q.CountRows(r.Context(), dbgen.CountRowsParams{TableName: t.Name, Q: search}); err != nil {
			return err
		}
		values := make([]map[string]any, len(out))
		for i := range out {
			values[i] = out[i].Fields
		}
		labels, err = records.ReferenceLabels(r.Context(), q, t.Fields, values...)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "total": total, "has_more": int64(offset+len(out)) < total, "ref_labels": labels})
}

// rowRequest is a row's fields as sent: on a change, only the fields that change (null or "" clears one).
type rowRequest struct {
	Fields map[string]any `json:"fields"`
}

// checkRow merges changes into a row's stored fields and checks them against its table; the display field names it.
func checkRow(t *apps.Table, stored, changes map[string]any) (map[string]any, string, error) {
	out, msg := apps.ApplyFieldValues(t.Plural, t.Fields, stored, changes)
	if msg != "" {
		return nil, "", invalid(msg)
	}
	display, _ := out[t.Display].(string)
	display = strings.TrimSpace(display)
	if n := len([]rune(display)); n == 0 || n > 200 {
		return nil, "", invalid(fmt.Sprintf("%s must be 1 to 200 characters", displayLabel(t)))
	}
	return out, display, nil
}

func displayLabel(t *apps.Table) string {
	if fd, ok := t.Field(t.Display); ok && fd.Label != "" {
		return fd.Label
	}
	return t.Display
}

// rowError explains a write that broke the table's rule that names are unique.
func rowError(t *apps.Table, err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return &apiError{http.StatusConflict, fmt.Sprintf("%s already has one with that %s", t.Plural, strings.ToLower(displayLabel(t)))}
	}
	return err
}

// POST /tables/{table}/rows (data:write:<table>) with {"fields"}: add a row. 201 with it; 409 when the name is taken.
func (h *handlers) createRow(w http.ResponseWriter, r *http.Request) {
	t, err := h.tableFor(r, authz.DataWrite)
	if err != nil {
		writeDBError(w, err)
		return
	}
	var req rowRequest
	if !decode(w, r, &req) {
		return
	}
	fields, display, err := checkRow(t, nil, req.Fields)
	if err != nil {
		writeDBError(w, err)
		return
	}
	var out rowDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		if err := records.CheckReferences(r.Context(), q, t.Fields, nil, fields); err != nil {
			return err
		}
		raw, _ := json.Marshal(fields)
		row, err := q.CreateRow(r.Context(), dbgen.CreateRowParams{TableName: t.Name, Display: display, Fields: raw})
		if err != nil {
			return rowError(t, err)
		}
		out = toRowDTO(row)
		out.RefLabels, err = records.ReferenceLabels(r.Context(), q, t.Fields, out.Fields)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// rowID is the row a request names.
func rowID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return uuid.Nil, false
	}
	return id, true
}

// GET /tables/{table}/rows/{id} (data:read:<table>): one row.
func (h *handlers) getRow(w http.ResponseWriter, r *http.Request) {
	t, err := h.tableFor(r, authz.DataRead)
	if err != nil {
		writeDBError(w, err)
		return
	}
	id, ok := rowID(w, r)
	if !ok {
		return
	}
	var out rowDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		row, err := q.GetRow(r.Context(), dbgen.GetRowParams{TableName: t.Name, ID: id})
		if err != nil {
			return err
		}
		out = toRowDTO(row)
		out.RefLabels, err = records.ReferenceLabels(r.Context(), q, t.Fields, out.Fields)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// PATCH /tables/{table}/rows/{id} (data:write:<table>) with {"fields"}: change the fields sent (null clears one).
func (h *handlers) updateRow(w http.ResponseWriter, r *http.Request) {
	t, err := h.tableFor(r, authz.DataWrite)
	if err != nil {
		writeDBError(w, err)
		return
	}
	id, ok := rowID(w, r)
	if !ok {
		return
	}
	var req rowRequest
	if !decode(w, r, &req) {
		return
	}
	var out rowDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		row, err := q.GetRow(r.Context(), dbgen.GetRowParams{TableName: t.Name, ID: id})
		if err != nil {
			return err
		}
		stored := toRowDTO(row).Fields
		fields, display, err := checkRow(t, stored, req.Fields)
		if err != nil {
			return err
		}
		if err := records.CheckReferences(r.Context(), q, t.Fields, stored, fields); err != nil {
			return err
		}
		raw, _ := json.Marshal(fields)
		row, err = q.UpdateRow(r.Context(), dbgen.UpdateRowParams{TableName: t.Name, ID: id, Display: display, Fields: raw})
		if err != nil {
			return rowError(t, err)
		}
		out = toRowDTO(row)
		out.RefLabels, err = records.ReferenceLabels(r.Context(), q, t.Fields, out.Fields)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// DELETE /tables/{table}/rows/{id} (data:write:<table>): delete a row. Its history stays.
func (h *handlers) deleteRow(w http.ResponseWriter, r *http.Request) {
	t, err := h.tableFor(r, authz.DataWrite)
	if err != nil {
		writeDBError(w, err)
		return
	}
	id, ok := rowID(w, r)
	if !ok {
		return
	}
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		n, err := q.DeleteRow(r.Context(), dbgen.DeleteRowParams{TableName: t.Name, ID: id})
		if err == nil && n == 0 {
			return pgx.ErrNoRows
		}
		return err
	}) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// rowHistoryDTO is one change to a row.
type rowHistoryDTO struct {
	At     time.Time `json:"at"`
	Action string    `json:"action"`
	// Field is the field that changed (fields.<name>, or display), empty for created and deleted.
	Field string `json:"field,omitempty"`
	Old   any    `json:"old,omitempty"`
	New   any    `json:"new,omitempty"`
	Actor string `json:"actor"`
}

// GET /tables/{table}/rows/{id}/history (data:read:<table>): what changed on a row, oldest first.
func (h *handlers) rowHistory(w http.ResponseWriter, r *http.Request) {
	t, err := h.tableFor(r, authz.DataRead)
	if err != nil {
		writeDBError(w, err)
		return
	}
	id, ok := rowID(w, r)
	if !ok {
		return
	}
	out := []rowHistoryDTO{}
	labels := map[string]string{}
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		if _, err := q.GetRow(r.Context(), dbgen.GetRowParams{TableName: t.Name, ID: id}); err != nil {
			return err
		}
		rows, err := q.ListRowHistory(r.Context(), id)
		if err != nil {
			return err
		}
		var values []map[string]any
		for _, x := range rows {
			e := rowHistoryDTO{At: x.At.Time, Action: x.Action, Field: x.Field, Actor: x.ActorName}
			_ = json.Unmarshal(x.Old, &e.Old)
			_ = json.Unmarshal(x.New, &e.New)
			out = append(out, e)
			name := strings.TrimPrefix(x.Field, "fields.")
			values = append(values, map[string]any{name: e.Old}, map[string]any{name: e.New})
		}
		labels, err = records.ReferenceLabels(r.Context(), q, t.Fields, values...)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "ref_labels": labels})
}

// The CSV of a table: a column per field (named by the field's name or label), the display field first. Exported with
// every row; imported row by row, each matched by its name to update, or added.

const maxRowImport = 50000

// tableHeader is a table's CSV columns: the display field first, then the rest in order.
func tableHeader(t *apps.Table) []apps.FormField {
	var out []apps.FormField
	if fd, ok := t.Field(t.Display); ok {
		out = append(out, *fd)
	}
	for _, fd := range t.Fields {
		if fd.Name != t.Display {
			out = append(out, fd)
		}
	}
	return out
}

// GET /tables/{table}/csv?template= (data:read:<table>): the table's rows as CSV (template=true: the header only).
func (h *handlers) exportRows(w http.ResponseWriter, r *http.Request) {
	t, err := h.tableFor(r, authz.DataRead)
	if err != nil {
		writeDBError(w, err)
		return
	}
	cols := tableHeader(t)
	header := make([]string, len(cols))
	for i, fd := range cols {
		header[i] = fd.Name
	}
	lines := [][]string{header}
	if r.URL.Query().Get("template") != "true" {
		if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
			rows, err := q.ListRows(r.Context(), dbgen.ListRowsParams{TableName: t.Name, Lim: maxRowImport, Off: 0})
			if err != nil {
				return err
			}
			values := make([]map[string]any, len(rows))
			for i, x := range rows {
				values[i] = toRowDTO(x).Fields
			}
			keys, err := records.ReferenceKeys(r.Context(), q, t.Fields, values...)
			for _, fields := range values {
				line := make([]string, len(cols))
				for i, fd := range cols {
					line[i] = cellText(fd, fields[fd.Name], keys)
				}
				lines = append(lines, line)
			}
			return err
		}) {
			return
		}
	}
	var buf bytes.Buffer
	if err := cmdb.WriteCSV(&buf, lines); err != nil {
		writeDBError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+t.Name+`.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

// rowImportDTO is what an import did, or would do.
type rowImportDTO struct {
	Added     int `json:"added"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	// Problems are the rows that cannot be brought in, by line (the header is line 1).
	Problems []rowProblemDTO `json:"problems"`
	// Applied says the import was made, not only checked.
	Applied bool `json:"applied"`
}

type rowProblemDTO struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

// POST /tables/{table}/csv?apply=&skip_errors= (data:write:<table>) with a CSV as the body: bring rows in, each matched
// by its name (the display field, any case) to change, or added. Without apply=true it only says what it would do. A
// file with problems is refused (422 with every problem) unless skip_errors=true, which brings in the rest. Blank
// cells leave a field as it is; rows are never deleted.
//
// Body: text/csv
func (h *handlers) importRows(w http.ResponseWriter, r *http.Request) {
	t, err := h.tableFor(r, authz.DataWrite)
	if err != nil {
		writeDBError(w, err)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<20))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "the file is larger than 32 MB")
		return
	}
	header, lines, err := cmdb.ReadCSV(data)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if len(lines) > maxRowImport {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("a file may hold at most %d rows", maxRowImport))
		return
	}
	cols := map[int]*apps.FormField{}
	displayCol := -1
	for i, hcell := range header {
		key := strings.ToLower(strings.TrimSpace(hcell))
		j := slices.IndexFunc(t.Fields, func(f apps.FormField) bool { return f.Name == key || strings.ToLower(f.Label) == key })
		if j < 0 {
			if key != "" {
				writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("column %q is not a field of %s", hcell, strings.ToLower(t.Plural)))
				return
			}
			continue
		}
		cols[i] = &t.Fields[j]
		if t.Fields[j].Name == t.Display {
			displayCol = i
		}
	}
	if displayCol < 0 {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("the file needs a %s column, which names each row", t.Display))
		return
	}
	apply := r.URL.Query().Get("apply") == "true"
	skip := r.URL.Query().Get("skip_errors") == "true"
	out := rowImportDTO{Problems: []rowProblemDTO{}}
	refused := false
	err = h.withTx(r, func(q *dbgen.Queries) error {
		seen := map[string]int{}
		for n, line := range lines {
			lineNo := n + 2
			problem := func(msg string) { out.Problems = append(out.Problems, rowProblemDTO{lineNo, msg}) }
			changes := map[string]any{}
			bad := false
			for i, fd := range cols {
				cell := strings.TrimSpace(line.Cell(i))
				if cell == "" {
					continue
				}
				var v any
				var msg string
				if fd.Type == apps.FieldReference {
					v, msg, err = referenceCell(r.Context(), q, fd, cell)
					if err != nil {
						return err
					}
				} else {
					v, msg = cmdb.FieldCell(fd, cell)
				}
				if msg != "" {
					problem(fmt.Sprintf("%s: %s", fd.Label, msg))
					bad = true
					break
				}
				changes[fd.Name] = v
			}
			if bad {
				continue
			}
			name := strings.TrimSpace(line.Cell(displayCol))
			if name == "" {
				problem(fmt.Sprintf("%s is empty", displayLabel(t)))
				continue
			}
			if first, dup := seen[strings.ToLower(name)]; dup {
				problem(fmt.Sprintf("%q is also on line %d", name, first))
				continue
			}
			seen[strings.ToLower(name)] = lineNo
			existing, err := q.GetRowByDisplay(r.Context(), dbgen.GetRowByDisplayParams{TableName: t.Name, Display: name})
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				fields, display, err := checkRow(t, nil, changes)
				if err != nil {
					problem(err.Error())
					continue
				}
				out.Added++
				if apply {
					raw, _ := json.Marshal(fields)
					if _, err := q.CreateRow(r.Context(), dbgen.CreateRowParams{TableName: t.Name, Display: display, Fields: raw}); err != nil {
						return err
					}
				}
			case err != nil:
				return err
			default:
				// Matched by name whatever its case: a difference only in case does not rename the row.
				changes[t.Display] = existing.Display
				stored := toRowDTO(existing).Fields
				fields, display, err := checkRow(t, stored, changes)
				if err != nil {
					problem(err.Error())
					continue
				}
				raw, _ := json.Marshal(fields)
				was, _ := json.Marshal(stored)
				if bytes.Equal(raw, was) && display == existing.Display {
					out.Unchanged++
					continue
				}
				out.Updated++
				if apply {
					if _, err := q.UpdateRow(r.Context(), dbgen.UpdateRowParams{TableName: t.Name, ID: existing.ID, Display: display, Fields: raw}); err != nil {
						return err
					}
				}
			}
		}
		if len(out.Problems) > 0 && !skip && apply {
			refused = true
			return errRollback
		}
		return nil
	})
	switch {
	case refused:
		writeJSON(w, http.StatusUnprocessableEntity, out)
		return
	case err != nil:
		writeDBError(w, err)
		return
	}
	out.Applied = apply
	writeJSON(w, http.StatusOK, out)
}

// errRollback ends a transaction withTx runs without it being an error: what it wrote is undone.
var errRollback = errors.New("roll back")

// withTx runs fn in one transaction as the caller (under row-level security); fn returning errRollback undoes it.
func (h *handlers) withTx(r *http.Request, fn func(q *dbgen.Queries) error) error {
	p, _ := auth.PrincipalFrom(r.Context())
	err := db.WithUser(r.Context(), h.pool, p.UserID, func(tx pgx.Tx) error { return fn(dbgen.New(tx)) })
	if errors.Is(err, errRollback) {
		return nil
	}
	return err
}

// referenceCell is the id a CSV cell names for a reference field: a person by email, a group or a table's row by
// name (any case), or an id as it is. The message says when it names nothing (or someone ambiguous).
func referenceCell(ctx context.Context, q *dbgen.Queries, fd *apps.FormField, cell string) (any, string, error) {
	if id, err := uuid.Parse(cell); err == nil {
		return id.String(), "", nil
	}
	switch fd.To {
	case apps.RefPerson:
		people, err := q.FindPersonByEmail(ctx, cell)
		if err != nil || len(people) != 1 {
			return nil, fmt.Sprintf("no one active has the address %q", cell), err
		}
		return people[0].ID.String(), "", nil
	case apps.RefGroup:
		g, err := q.GetGroupByName(ctx, cell)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Sprintf("there is no group %q", cell), nil
		}
		return g.ID.String(), "", err
	}
	row, err := q.GetRowByDisplay(ctx, dbgen.GetRowByDisplayParams{TableName: apps.RefTable(fd.To), Display: cell})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Sprintf("%q is not in %s", cell, apps.RefTable(fd.To)), nil
	}
	return row.ID.String(), "", err
}

// cellText is a stored field value as a CSV cell: a reference as what an import reads back (a person's email, a
// group's or row's name; its id when it points at nothing any more).
func cellText(fd apps.FormField, v any, keys map[string]string) string {
	if s, ok := v.(string); ok && fd.Type == apps.FieldReference {
		if k, ok := keys[s]; ok {
			return k
		}
	}
	return cmdb.FieldText(v)
}

// referenceOptionDTO is one thing a reference field may point at.
type referenceOptionDTO struct {
	ID    uuid.UUID `json:"id"`
	Label string    `json:"label"`
	// Detail tells apart two of the same name: a person's email.
	Detail string `json:"detail,omitempty"`
}

// GET /references?to=&q= (signed in): what a reference field pointing at to (person, group or table:<name>) may be
// set to, whose name contains q, at most 20, as the reader may see them. People: by name or email with their email
// for users:read; for anyone else by name only (q of 3 characters or more), names only. Groups: everyone. A table's
// rows take data:read:<table>.
func (h *handlers) listReferenceOptions(w http.ResponseWriter, r *http.Request) {
	to, search := r.URL.Query().Get("to"), strings.TrimSpace(r.URL.Query().Get("q"))
	const most = 20
	table := ""
	switch {
	case to == apps.RefPerson, to == apps.RefGroup, to == apps.RefOrganization:
	case strings.HasPrefix(to, apps.RefTablePrefix):
		table = apps.RefTable(to)
		if p, _ := auth.PrincipalFrom(r.Context()); h.apps.Table(table) == nil || !p.Perms.CanData(authz.DataRead, table) {
			writeError(w, http.StatusNotFound, "there is no such table: see GET /tables")
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "to must be person, group, organization or table:<name>")
		return
	}
	out := []referenceOptionDTO{}
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		switch to {
		case apps.RefPerson:
			// The directory's details (emails) are for users:read (security review M4). Anyone else (an end user
			// filling in a person field) finds people by name only, three characters at least, and sees names.
			directory := p.Perms.Has(authz.UsersRead)
			if !directory && utf8.RuneCountInString(search) < 3 {
				return nil
			}
			args := dbgen.ListUsersParams{Limit: most}
			if search != "" {
				args.Q = pgtype.Text{String: likeEscape(search), Valid: true}
			}
			people, err := q.ListUsers(r.Context(), args)
			for _, u := range people {
				switch {
				case directory:
					out = append(out, referenceOptionDTO{ID: u.ID, Label: u.Name, Detail: u.Email})
				case strings.Contains(strings.ToLower(u.Name), strings.ToLower(search)):
					out = append(out, referenceOptionDTO{ID: u.ID, Label: u.Name})
				}
			}
			return err
		case apps.RefOrganization:
			args := dbgen.ListOrganizationsParams{Lim: most}
			if search != "" {
				args.Q = pgtype.Text{String: likeEscape(search), Valid: true}
			}
			orgs, err := q.ListOrganizations(r.Context(), args)
			for _, o := range orgs {
				out = append(out, referenceOptionDTO{ID: o.ID, Label: o.Name})
			}
			return err
		case apps.RefGroup:
			groups, err := q.ListGroups(r.Context())
			for _, g := range groups {
				if len(out) < most && strings.Contains(strings.ToLower(g.Name), strings.ToLower(search)) {
					out = append(out, referenceOptionDTO{ID: g.ID, Label: g.Name})
				}
			}
			return err
		}
		rows, err := q.ListRows(r.Context(), dbgen.ListRowsParams{TableName: table, Q: pgtype.Text{String: search, Valid: search != ""}, Lim: most, Off: 0})
		for _, x := range rows {
			out = append(out, referenceOptionDTO{ID: x.ID, Label: x.Display})
		}
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}
