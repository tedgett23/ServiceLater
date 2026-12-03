package records

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/rules"
)

// Quiet imports (docs/apps-platform.md §7.8, "Quiet imports"), as ServiceNow's setWorkflow(false): an app holding
// records:create, records:update and records:backdate for a type files a record as it ended up, in one write, with
// the history of how it got there at the times it gives (the same entries the saves would have recorded). No rules,
// workflows, notifications or SLA clocks run: for finished history that is the point, and it makes an import of
// closed records several times faster (one write instead of one per status). The record as it ends up is still
// checked: its fields, its assignment, its form, and that its status is one its lifecycle has.

// QuietStep is one change on the way: fields to set (as update() names them: title, priority, resolution,
// assignment_group, assignee_id, fields.<name>), and a status to move to, at a time (nil: the record's creation).
type QuietStep struct {
	Fields map[string]any
	Status string
	At     *time.Time
}

// historyEntry is one line of an imported record's history, for app_import_history.
type historyEntry struct {
	At     time.Time `json:"at"`
	Action string    `json:"action"`
	Field  string    `json:"field"`
	Old    any       `json:"old"`
	New    any       `json:"new"`
}

// CreateQuiet files a record quietly: in, then each step in order, written once.
func (s *Service) CreateQuiet(ctx context.Context, q *dbgen.Queries, a Actor, in CreateInput, steps []QuietStep) (Ticket, error) {
	for _, v := range []string{authz.Create, authz.Update, authz.Backdate} {
		if !a.CanRecord(v, in.Type) {
			return Ticket{}, needs("a quiet import", in.Type, v)
		}
	}
	if in.CatalogItem != "" {
		return Ticket{}, Invalid("a quiet import files a record directly, not from the catalog")
	}
	created := time.Now()
	if in.CreatedAt != nil {
		created = *in.CreatedAt
	}
	in.CreatedAt = &created
	d, err := s.draftCreate(ctx, q, a, in)
	if err != nil {
		return Ticket{}, err
	}
	cur := d.next
	history := []historyEntry{{At: created, Action: "created", New: map[string]any{
		"title": cur.Title, "status": cur.Status, "priority": cur.Priority, "requester_id": cur.RequesterID}}}

	last := created
	for i, st := range steps {
		at := last
		if st.At != nil {
			at = *st.At
		}
		if err := mayBackdate(a, in.Type, at); err != nil {
			return Ticket{}, err
		}
		if at.Before(last) {
			return Ticket{}, Invalid(fmt.Sprintf("change %d at %s is before the one before it (%s): changes must be given in the order they happened", i+1, stamp(at), stamp(last)))
		}
		last = at
		next := cur
		if len(st.Fields) > 0 {
			rec := cur.ExprRecord()
			for name, v := range st.Fields {
				if err := rules.Assign(rec, name, v); err != nil {
					return Ticket{}, Invalid(err.Error())
				}
			}
			if next, err = FromRecord(ctx, q, cur, rec); err != nil {
				return Ticket{}, err
			}
			if err := s.checkQuietChange(ctx, q, in.Type, cur, next); err != nil {
				return Ticket{}, err
			}
			if next, err = reconcileAssignment(ctx, q, cur, next); err != nil {
				return Ticket{}, err
			}
		}
		if st.Status != "" && st.Status != cur.Status {
			category, ok := d.lc.Category(st.Status)
			if !ok {
				return Ticket{}, Invalid(fmt.Sprintf("%q is not a status of %s records", st.Status, in.Type))
			}
			next.Status, next.StateCategory = st.Status, string(category)
		}
		history = append(history, changesBetween(at, cur, next)...)
		cur = next
	}
	final, err := s.checkForm(ctx, q, a, apps.EventCreate, nil, cur)
	if err != nil {
		return Ticket{}, err
	}

	// One insert, as it ended up: created then, last changed at its last change. The usual history triggers stay quiet
	// for it, and its history is written from the steps.
	newID := uuid.New()
	if err := q.MarkSaving(ctx, newID); err != nil {
		return Ticket{}, err
	}
	if err := q.SetQuietImport(ctx, dbgen.SetQuietImportParams{Task: newID.String(), UpdatedAt: last.UTC().Format(time.RFC3339Nano)}); err != nil {
		return Ticket{}, err
	}
	defer func() {
		_ = q.SetQuietImport(context.WithoutCancel(ctx), dbgen.SetQuietImportParams{})
	}()
	undo, err := setTime(ctx, q, created)
	if err != nil {
		return Ticket{}, err
	}
	defer undo()
	t, err := q.CreateTask(ctx, dbgen.CreateTaskParams{
		ID: uuid.NullUUID{UUID: newID, Valid: true}, Type: final.Type, Title: strings.TrimSpace(final.Title), Description: final.Description,
		Priority: final.Priority, RequesterID: d.requester, Status: final.Status, StateCategory: final.StateCategory,
		AssignmentGroupID: nullUUID(final.AssignmentGroupID), AssigneeID: nullUUID(final.AssigneeID), Fields: EncodeFields(final.Fields),
		ParentID: nullUUID(final.ParentID), OrganizationID: nullUUID(final.OrganizationID)})
	if err != nil {
		return Ticket{}, err
	}
	if t.Type == "incident" {
		// With its values, so nothing touches the task again.
		err = q.CreateIncidentWith(ctx, dbgen.CreateIncidentWithParams{TaskID: t.ID, Resolution: final.Resolution, ProblemID: nullUUID(final.ProblemID)})
	} else {
		err = createExtension(ctx, q, t, "")
	}
	if err != nil {
		return Ticket{}, err
	}
	written, err := Load(ctx, q, t.ID)
	if err != nil {
		return Ticket{}, err
	}
	final.ID = t.ID
	if t.Type != "incident" || len(final.CIs) > 0 {
		if err := writeChanges(ctx, q, written, final); err != nil {
			return Ticket{}, err
		}
	}
	entries, err := json.Marshal(history)
	if err != nil {
		return Ticket{}, err
	}
	if err := q.ImportHistory(ctx, dbgen.ImportHistoryParams{Task: t.ID, Entries: entries}); err != nil {
		return Ticket{}, err
	}
	return Load(ctx, q, t.ID)
}

// checkQuietChange checks a step's changes as an update would: the lengths, the priority, and an assignee who may
// work records of the type and is active.
func (s *Service) checkQuietChange(ctx context.Context, q *dbgen.Queries, recordType string, cur, next Ticket) error {
	if next.Title != cur.Title {
		if err := validTitle(next.Title); err != nil {
			return err
		}
	}
	if len(next.Description) > MaxDescription {
		return Invalid("description too long")
	}
	if len(next.Resolution) > MaxResolution {
		return Invalid("resolution notes are too long")
	}
	if err := validPriority(next.Priority); err != nil {
		return err
	}
	if next.AssigneeID != nil && !sameUUID(next.AssigneeID, cur.AssigneeID) {
		u, err := q.GetUser(ctx, *next.AssigneeID)
		if err != nil {
			return Invalid("assignee does not exist")
		}
		if ok, err := assignable(ctx, q, u.ID, recordType); err != nil {
			return err
		} else if !ok {
			return Invalid("assignee must be someone who works tickets of this type")
		}
		if u.DeactivatedAt.Valid {
			return Invalid("assignee is deactivated")
		}
	}
	return nil
}

// changesBetween are the history entries a save from cur to next records (as tasks_history and incidents_history
// would), at at.
func changesBetween(at time.Time, cur, next Ticket) []historyEntry {
	var out []historyEntry
	add := func(field string, old, new any) {
		out = append(out, historyEntry{At: at, Action: "changed", Field: field, Old: old, New: new})
	}
	if cur.Title != next.Title {
		add("title", cur.Title, next.Title)
	}
	if cur.Description != next.Description {
		add("description", cur.Description, next.Description)
	}
	if cur.Status != next.Status {
		add("status", cur.Status, next.Status)
	}
	if cur.Priority != next.Priority {
		add("priority", cur.Priority, next.Priority)
	}
	if !sameUUID(cur.AssigneeID, next.AssigneeID) {
		add("assignee_id", uuidOrNil(cur.AssigneeID), uuidOrNil(next.AssigneeID))
	}
	if !sameUUID(cur.AssignmentGroupID, next.AssignmentGroupID) {
		add("assignment_group_id", uuidOrNil(cur.AssignmentGroupID), uuidOrNil(next.AssignmentGroupID))
	}
	if !sameUUID(cur.OrganizationID, next.OrganizationID) {
		add("organization_id", uuidOrNil(cur.OrganizationID), uuidOrNil(next.OrganizationID))
	}
	keys := map[string]bool{}
	for k := range cur.Fields {
		keys[k] = true
	}
	for k := range next.Fields {
		keys[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		old, had := cur.Fields[k]
		v, has := next.Fields[k]
		if had != has || (has && !sameValue(old, v)) {
			add("fields."+k, old, v)
		}
	}
	if cur.Resolution != next.Resolution {
		add("resolution", cur.Resolution, next.Resolution)
	}
	if !sameUUID(cur.ProblemID, next.ProblemID) {
		add("problem_id", uuidOrNil(cur.ProblemID), uuidOrNil(next.ProblemID))
	}
	return out
}

func uuidOrNil(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return id.String()
}
