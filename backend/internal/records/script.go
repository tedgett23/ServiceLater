package records

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/expr"
	"github.com/servicelater/servicelater/backend/internal/ruleruns"
	"github.com/servicelater/servicelater/backend/internal/rules"
	"github.com/servicelater/servicelater/backend/internal/script"
)

// maxChildren is the most records children() hands a script at once.
const maxChildren = 500

var referenceRE = regexp.MustCompile(`^([A-Za-z]{2,5})([0-9]+)$`)

// ScriptReader is how a script reads records other than its own: through q, so as whoever the transaction runs as,
// under their RLS. A record they cannot see is not there.
func ScriptReader(q *dbgen.Queries) script.Reader { return scriptReader{q} }

type scriptReader struct{ q *dbgen.Queries }

func (r scriptReader) Children(ctx context.Context, parentID string, open bool) ([]*expr.Record, error) {
	id, err := uuid.Parse(parentID)
	if err != nil {
		return nil, nil
	}
	rows, err := r.q.ListChildTasks(ctx, uuid.NullUUID{UUID: id, Valid: true})
	if err != nil {
		return nil, err
	}
	var out []*expr.Record
	for _, row := range rows {
		if open && row.Task.StateCategory != "open" && row.Task.StateCategory != "waiting" {
			continue
		}
		if len(out) == maxChildren {
			return nil, fmt.Errorf("more than %d records are under it", maxChildren)
		}
		t, err := Load(ctx, r.q, row.Task.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, t.ExprRecord())
	}
	return out, nil
}

func (r scriptReader) Person(ctx context.Context, email string) (*expr.User, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil, nil
	}
	rows, err := r.q.FindPersonByEmail(ctx, email)
	if err != nil || len(rows) != 1 {
		return nil, err // none, ambiguous, or no users:read
	}
	u := rows[0]
	return &expr.User{ID: u.ID.String(), Name: u.Name, Email: u.Email, Role: u.Role}, nil
}

func (r scriptReader) Group(ctx context.Context, name string) (*expr.Group, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	g, err := r.q.GetGroupByName(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &expr.Group{ID: g.ID.String(), Name: g.Name, Restricted: g.Restricted}, nil
}

func (r scriptReader) InGroup(ctx context.Context, name, userID string) (bool, error) {
	id, err := uuid.Parse(userID)
	if err != nil {
		return false, nil
	}
	return r.q.IsMemberOfGroupNamed(ctx, dbgen.IsMemberOfGroupNamedParams{Name: strings.TrimSpace(name), UserID: id})
}

func (r scriptReader) Row(ctx context.Context, table, id string) (*expr.Row, error) {
	rid, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return nil, nil
	}
	row, err := r.q.GetRow(ctx, dbgen.GetRowParams{TableName: table, ID: rid})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &expr.Row{ID: row.ID.String(), Name: row.Display, Fields: DecodeFields(row.Fields)}, nil
}

func (r scriptReader) FindRow(ctx context.Context, table, name string) (*expr.Row, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	row, err := r.q.GetRowByDisplay(ctx, dbgen.GetRowByDisplayParams{TableName: table, Display: name})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &expr.Row{ID: row.ID.String(), Name: row.Display, Fields: DecodeFields(row.Fields)}, nil
}

func (r scriptReader) Organization(ctx context.Context, id string) (*expr.Row, error) {
	oid, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return nil, nil
	}
	return orgRow(r.q.GetOrganization(ctx, oid))
}

func (r scriptReader) FindOrganization(ctx context.Context, name string) (*expr.Row, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	return orgRow(r.q.GetOrganizationByName(ctx, name))
}

func orgRow(o dbgen.Organization, err error) (*expr.Row, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &expr.Row{ID: o.ID.String(), Name: o.Name, Fields: DecodeFields(o.Fields)}, nil
}

func (r scriptReader) Get(ctx context.Context, ref string) (*expr.Record, error) {
	id, err := r.resolve(ctx, ref)
	if err != nil || id == uuid.Nil {
		return nil, err
	}
	t, err := Load(ctx, r.q, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return t.ExprRecord(), nil
}

// resolve finds a record's id from its id or reference; uuid.Nil when there is none to see.
func (r scriptReader) resolve(ctx context.Context, ref string) (uuid.UUID, error) {
	if id, err := uuid.Parse(ref); err == nil {
		return id, nil
	}
	m := referenceRE.FindStringSubmatch(strings.TrimSpace(ref))
	if m == nil {
		return uuid.Nil, nil
	}
	n, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil || n < 1 {
		return uuid.Nil, nil
	}
	t, err := r.q.GetTaskByReference(ctx, dbgen.GetTaskByReferenceParams{Prefix: strings.ToUpper(m[1]), Number: n})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	return t.ID, err
}

// ScriptError is a change a script asked for that the save path refused: which record, and why.
type ScriptError struct {
	Reference string
	Err       error
}

func (e *ScriptError) Error() string { return fmt.Sprintf("%s: %v", e.Reference, e.Err) }
func (e *ScriptError) Unwrap() error { return e.Err }

// ApplyScript makes the changes a script asked for, in order, through the save path as a: for each update, the
// fields as one edit, then the move to a status (guards and all), then its comment; then the comments. A refused
// change is a *ScriptError naming the record, and the caller's transaction undoes the rest.
func (s *Service) ApplyScript(ctx context.Context, q *dbgen.Queries, a Actor, cause ruleruns.Cause, res *script.Result) error {
	// Directory data first (rows, groups, people, memberships): the records may name them.
	if err := s.applyDirectory(ctx, q, a, res); err != nil {
		return err
	}
	// Records the script created come next, in order: its updates and comments may name them by their new: ref.
	made := map[string]uuid.UUID{}
	idOf := func(ref string) (uuid.UUID, error) {
		if script.NewRef(ref) {
			if id, ok := made[ref]; ok {
				return id, nil
			}
			return uuid.Nil, fmt.Errorf("script: %s is not a record it created", ref)
		}
		if id, err := uuid.Parse(ref); err == nil {
			return id, nil
		}
		id, err := scriptReader{q}.resolve(ctx, ref)
		if err == nil && id == uuid.Nil {
			err = fmt.Errorf("script: there is no record %s, or it cannot be seen", ref)
		}
		return id, err
	}
	// A quiet create takes the script's updates to it as its steps, filed with it in one write; they are not saved
	// again below.
	quietSteps := map[string][]QuietStep{}
	quiet := map[string]bool{}
	for _, c := range res.Creates {
		if c.Quiet {
			quiet[c.Ref] = true
		}
	}
	updates := res.Updates[:0:0]
	for _, u := range res.Updates {
		if quiet[u.Record] {
			if u.Comment != "" {
				return &ScriptError{Reference: "a quiet import", Err: fmt.Errorf("a record filed quietly takes no comment in its update()s")}
			}
			quietSteps[u.Record] = append(quietSteps[u.Record], QuietStep{Fields: u.Fields, Status: u.Status, At: u.At})
			continue
		}
		updates = append(updates, u)
	}
	for _, c := range res.Creates {
		in := CreateInput{Type: c.Type, Title: c.Title, Description: c.Description, Fields: c.Fields, CreatedAt: c.CreatedAt}
		if c.AssignmentGroup != "" {
			g, err := q.GetGroupByName(ctx, c.AssignmentGroup)
			if err != nil {
				return &ScriptError{Reference: "a new " + c.Type + " (" + c.Title + ")", Err: fmt.Errorf("there is no group %q: %w", c.AssignmentGroup, err)}
			}
			in.AssignmentGroupID = &g.ID
		}
		if c.AssigneeID != "" {
			id, err := uuid.Parse(c.AssigneeID)
			if err != nil {
				return &ScriptError{Reference: "a new " + c.Type + " (" + c.Title + ")", Err: fmt.Errorf("assignee_id %q is not a user id", c.AssigneeID)}
			}
			in.AssigneeID = &id
		}
		if c.Parent != "" {
			parent, err := idOf(c.Parent)
			if err != nil {
				return &ScriptError{Reference: "a new " + c.Type, Err: err}
			}
			in.ParentID = &parent
		}
		var t Ticket
		var err error
		if c.Quiet {
			t, err = s.CreateQuiet(ctx, q, a, in, quietSteps[c.Ref])
		} else {
			t, err = s.Create(ctx, q, a, cause, in)
		}
		if err != nil {
			return &ScriptError{Reference: "a new " + c.Type + " (" + c.Title + ")", Err: err}
		}
		made[c.Ref] = t.ID
	}
	for _, u := range updates {
		id, err := idOf(u.Record)
		if err != nil {
			return err
		}
		t, err := Load(ctx, q, id)
		if err != nil {
			return err
		}
		fail := func(err error) error { return &ScriptError{Reference: t.Reference, Err: err} }
		if len(u.Fields) > 0 {
			rec := t.ExprRecord()
			for name, v := range u.Fields {
				if err := rules.Assign(rec, name, v); err != nil {
					return fail(err)
				}
			}
			want, err := FromRecord(ctx, q, t, rec)
			if err != nil {
				return fail(err)
			}
			if p := PatchBetween(t, want); !p.Empty() {
				p.At = u.At
				saved, err := s.Update(ctx, q, a, cause, t.ID, p)
				if err != nil {
					return fail(err)
				}
				t = saved
			}
		}
		if u.Status != "" && u.Status != t.Status {
			if _, err := s.TransitionAt(ctx, q, a, cause, t.ID, u.Status, u.At); err != nil {
				return fail(err)
			}
		}
		if u.Comment != "" {
			if err := scriptComment(ctx, q, a, t.ID, u.Comment, u.Internal); err != nil {
				return fail(err)
			}
		}
	}
	for _, c := range res.Comments {
		id, err := idOf(c.Record)
		if err != nil {
			return err
		}
		if err := scriptComment(ctx, q, a, id, c.Body, c.Internal); err != nil {
			return &ScriptError{Reference: c.Record, Err: err}
		}
	}
	for _, sh := range res.Shares {
		id, err := idOf(sh.Record)
		if err != nil {
			return err
		}
		if err := s.Share(ctx, q, a, id, sh.Group, sh.Access); err != nil {
			return &ScriptError{Reference: sh.Record, Err: err}
		}
	}
	return nil
}

// Share shares a record with a group (by id or name, any case), to read or to work on, or changes how; access ""
// stops sharing it (docs/apps-platform.md §9.9). The actor must hold records:update for the record's type.
func (s *Service) Share(ctx context.Context, q *dbgen.Queries, a Actor, task uuid.UUID, group, access string) error {
	t, err := q.GetTask(ctx, task)
	if err != nil {
		return err
	}
	if !a.CanRecord(authz.Update, t.Type) {
		return needs("sharing "+t.Type+" records", t.Type, authz.Update)
	}
	gid, err := uuid.Parse(strings.TrimSpace(group))
	if err != nil {
		g, err := q.GetGroupByName(ctx, strings.TrimSpace(group))
		if errors.Is(err, pgx.ErrNoRows) {
			return Invalid(fmt.Sprintf("there is no group %q", group))
		} else if err != nil {
			return err
		}
		gid = g.ID
	} else if _, err := q.GetGroup(ctx, gid); errors.Is(err, pgx.ErrNoRows) {
		return Invalid("there is no group with that id")
	} else if err != nil {
		return err
	}
	switch access {
	case "":
		_, err = q.UnshareTask(ctx, dbgen.UnshareTaskParams{TaskID: task, GroupID: gid})
		return err
	case "read", "work":
		return q.ShareTask(ctx, dbgen.ShareTaskParams{TaskID: task, GroupID: gid, Access: access})
	}
	return Invalid("access must be read or work")
}

func scriptComment(ctx context.Context, q *dbgen.Queries, a Actor, task uuid.UUID, body string, internal bool) error {
	body = strings.TrimSpace(body)
	if body == "" || len(body) > MaxComment {
		return fmt.Errorf("a comment must be 1 to %d characters", MaxComment)
	}
	_, err := q.CreateComment(ctx, dbgen.CreateCommentParams{TaskID: task, AuthorID: a.ID, Body: body, Internal: internal})
	return err
}
