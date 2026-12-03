package api

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// The queue's list, in two steps so it stays fast however many records there are: listTicketIDs finds one page of ids
// with a plain WHERE and ORDER BY written for the filters and the sort asked for, which Postgres serves from an index
// (tasks_type_created_idx and the rest: newest first walks the index and stops after the page); then
// ListTicketsByIDs works out each row as the list shows it (names, references, its SLA summary) for that page only.
// One query that handled every sort in a CASE could use no index, so every page sorted every record: with 500,000
// incidents a page of 25 took over 30 seconds. Both steps run as the reader, so row-level security decides what is
// listed, as before.

// ticketFilter is what a list asks for: the filters (each unset when absent), the sort, and the page.
type ticketFilter struct {
	Types             []string
	Status            pgtype.Text
	Priorities        []int16
	Categories        []string
	CreatedAfter      pgtype.Timestamptz
	CreatedBefore     pgtype.Timestamptz
	UpdatedAfter      pgtype.Timestamptz
	UpdatedBefore     pgtype.Timestamptz
	AssigneeID        uuid.NullUUID
	RequesterID       uuid.NullUUID
	OpenOnly          bool
	Unassigned        bool
	AssignmentGroupID uuid.NullUUID
	NoGroup           bool
	MyGroups          bool
	// OrganizationID keeps one organization's records; NoOrganization the provider's own.
	OrganizationID uuid.NullUUID
	NoOrganization bool
	// Search is a title's text, already escaped for LIKE (likeEscape).
	Search   pgtype.Text
	Breached bool
	// Fields is a JSON object the record's extra fields must contain.
	Fields []byte
	// Ids limits the list to these records (QUERY /tickets found them).
	Ids []uuid.UUID
	// OwnOrShared limits it to the caller's own records and those shared with a group they are in: everything
	// someone who reads no type may see (RLS still decides), found by index instead of judging every record.
	OwnOrShared bool
	// Sort is one of listSort's names; SortField the extra field for "field".
	Sort      string
	SortDesc  bool
	SortField string
	Offset    int32
	Limit     int32
}

// sortClauses are the ORDER BY of each sort, ascending and descending. Ties go newest first. The text sorts follow
// the database's collation.
var sortClauses = map[string][2]string{
	"created":  {"t.created_at ASC, t.id ASC", "t.created_at DESC, t.id DESC"},
	"updated":  {"t.updated_at ASC, t.id ASC", "t.updated_at DESC, t.id DESC"},
	"number":   {"t.number ASC", "t.number DESC"},
	"priority": {"t.priority ASC", "t.priority DESC"},
	"status": {"(CASE t.state_category WHEN 'open' THEN '1' WHEN 'waiting' THEN '2' WHEN 'done' THEN '3' ELSE '4' END) || t.status ASC NULLS LAST",
		"(CASE t.state_category WHEN 'open' THEN '1' WHEN 'waiting' THEN '2' WHEN 'done' THEN '3' ELSE '4' END) || t.status DESC NULLS LAST"},
	"title":        {"lower(t.title) ASC NULLS LAST", "lower(t.title) DESC NULLS LAST"},
	"requester":    {"lower(r.name) ASC NULLS LAST", "lower(r.name) DESC NULLS LAST"},
	"assignee":     {"lower(a.name) ASC NULLS LAST", "lower(a.name) DESC NULLS LAST"},
	"group":        {"lower(g.name) ASC NULLS LAST", "lower(g.name) DESC NULLS LAST"},
	"organization": {"lower(og.name) ASC NULLS LAST", "lower(og.name) DESC NULLS LAST"},
	"type":         {"t.type ASC", "t.type DESC"},
	// Breached first, then the soonest due; the direction does not apply.
	"due":   {"NOT COALESCE(sla.breached, false), sla.due_at ASC NULLS LAST", "NOT COALESCE(sla.breached, false), sla.due_at ASC NULLS LAST"},
	"field": {"t.fields -> @sort_field ASC NULLS LAST", "t.fields -> @sort_field DESC NULLS LAST"},
}

// ticketIDQuery is the SQL that finds a page of ids, with its arguments: only the filters set, joined to only what
// the sort reads.
func ticketIDQuery(f ticketFilter) (string, pgx.NamedArgs) {
	args := pgx.NamedArgs{"limit": f.Limit, "offset": f.Offset}
	var where []string
	add := func(cond, name string, v any) {
		where = append(where, cond)
		if name != "" {
			args[name] = v
		}
	}
	where = append(where, "tt.retired_at IS NULL")
	switch {
	case len(f.Types) == 1:
		// One type (an app's list): an equality, which the type-first indexes can serve in order (= ANY cannot).
		add("t.type = @type", "type", f.Types[0])
	case f.Types != nil:
		add("t.type = ANY(@types::text[])", "types", f.Types)
	}
	if f.Status.Valid {
		add("t.status = @status", "status", f.Status.String)
	}
	if f.Priorities != nil {
		add("t.priority = ANY(@priorities::smallint[])", "priorities", f.Priorities)
	}
	if f.Categories != nil {
		add("t.state_category = ANY(@categories::text[])", "categories", f.Categories)
	}
	for _, t := range []struct {
		cond, name string
		v          pgtype.Timestamptz
	}{{"t.created_at >= @created_after", "created_after", f.CreatedAfter}, {"t.created_at < @created_before", "created_before", f.CreatedBefore},
		{"t.updated_at >= @updated_after", "updated_after", f.UpdatedAfter}, {"t.updated_at < @updated_before", "updated_before", f.UpdatedBefore}} {
		if t.v.Valid {
			add(t.cond, t.name, t.v.Time)
		}
	}
	if f.AssigneeID.Valid {
		add("t.assignee_id = @assignee_id", "assignee_id", f.AssigneeID.UUID)
	}
	if f.RequesterID.Valid {
		add("t.requester_id = @requester_id", "requester_id", f.RequesterID.UUID)
	}
	if f.OpenOnly {
		add("t.state_category IN ('open', 'waiting')", "", nil)
	}
	if f.OwnOrShared {
		add("(t.requester_id = app_current_user_id() OR t.id = ANY ((SELECT app_shared_task_ids())::uuid[]))", "", nil)
	}
	if f.Unassigned {
		add("t.assignee_id IS NULL", "", nil)
	}
	if f.AssignmentGroupID.Valid {
		add("t.assignment_group_id = @assignment_group_id", "assignment_group_id", f.AssignmentGroupID.UUID)
	}
	if f.NoGroup {
		add("t.assignment_group_id IS NULL", "", nil)
	}
	if f.OrganizationID.Valid {
		add("t.organization_id = @organization_id", "organization_id", f.OrganizationID.UUID)
	}
	if f.NoOrganization {
		add("t.organization_id IS NULL", "", nil)
	}
	if f.MyGroups {
		add("t.assignment_group_id IN (SELECT m.group_id FROM group_members m WHERE m.user_id = app_current_user_id())", "", nil)
	}
	if f.Search.Valid {
		add(`t.title ILIKE '%' || @search || '%' ESCAPE '\'`, "search", f.Search.String)
	}
	if f.Breached {
		// As the list's summary says breached: a clock in force (not cancelled) has breached.
		add("EXISTS (SELECT 1 FROM task_slas s WHERE s.task_id = t.id AND s.stage <> 'cancelled' AND s.breached_at IS NOT NULL)", "", nil)
	}
	if f.Fields != nil {
		add("t.fields @> @fields::jsonb", "fields", string(f.Fields))
	}
	if f.Ids != nil {
		add("t.id = ANY(@ids::uuid[])", "ids", f.Ids)
	}

	clauses, ok := sortClauses[f.Sort]
	if !ok {
		clauses = sortClauses["created"]
		f.SortDesc = true
	}
	order := clauses[0]
	if f.SortDesc {
		order = clauses[1]
	}
	if f.Sort == "field" {
		args["sort_field"] = f.SortField
	}
	if f.Sort != "created" && f.Sort != "updated" {
		order += ", t.created_at DESC, t.id DESC"
	}

	var b strings.Builder
	b.WriteString("SELECT t.id FROM tasks t JOIN task_types tt ON tt.type = t.type")
	switch f.Sort {
	case "requester":
		b.WriteString(" JOIN users r ON r.id = t.requester_id")
	case "assignee":
		b.WriteString(" LEFT JOIN users a ON a.id = t.assignee_id")
	case "group":
		b.WriteString(" LEFT JOIN groups g ON g.id = t.assignment_group_id")
	case "organization":
		b.WriteString(" LEFT JOIN organizations og ON og.id = t.organization_id")
	case "due":
		b.WriteString(` LEFT JOIN LATERAL (
    SELECT min(s.due_at) FILTER (WHERE s.stage = 'running' AND s.breached_at IS NULL) AS due_at,
           bool_or(s.breached_at IS NOT NULL) AS breached
    FROM task_slas s WHERE s.task_id = t.id AND s.stage <> 'cancelled') sla ON true`)
	}
	b.WriteString(" WHERE " + strings.Join(where, " AND "))
	b.WriteString(" ORDER BY " + order + " LIMIT @limit OFFSET @offset")
	return b.String(), args
}

// listTicketRows is a page of the queue as the reader may see it, in order: its ids, then its rows.
func listTicketRows(ctx context.Context, tx pgx.Tx, f ticketFilter) ([]dbgen.ListTicketsByIDsRow, error) {
	sql, args := ticketIDQuery(f)
	rows, err := tx.Query(ctx, sql, args)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(ids) == 0 {
		return []dbgen.ListTicketsByIDsRow{}, err
	}
	return dbgen.New(tx).ListTicketsByIDs(ctx, ids)
}
