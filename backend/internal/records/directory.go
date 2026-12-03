package records

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/script"
)

// Reference data a script brings in (docs/apps-platform.md §6.7, "Directory data"): rows of an app's table, groups,
// people and their memberships, each matched by its natural key (a row's name, a group's name, a person's email) and
// added or brought up to date. An import app (servicenow-sync) uses them for companies, groups and users. Each is
// done as the script's runner, so its manifest must hold data:write:<table>, groups:manage or users:manage; the
// database's own guards (users_guard, app_set_password) apply as for a person.

// applyDirectory makes the rows, groups, people and memberships a script asked for, in that order (a person's company
// may be a row put just before, a membership's group and person too).
func (s *Service) applyDirectory(ctx context.Context, q *dbgen.Queries, a Actor, res *script.Result) error {
	for _, r := range res.Rows {
		if err := s.PutRow(ctx, q, a, r.Table, r.Name, r.Fields); err != nil {
			return &ScriptError{Reference: r.Table + " " + r.Name, Err: err}
		}
	}
	for _, g := range res.Groups {
		if err := putGroup(ctx, q, a, g.Name, g.Description); err != nil {
			return &ScriptError{Reference: "group " + g.Name, Err: err}
		}
	}
	hashes := map[string]string{} // one hash per password a run gives: bcrypt is slow on purpose
	for _, p := range res.People {
		if err := s.putPerson(ctx, q, a, p, hashes); err != nil {
			return &ScriptError{Reference: p.Email, Err: err}
		}
	}
	for _, m := range res.Members {
		if err := addMember(ctx, q, a, m.Group, m.Person); err != nil {
			return &ScriptError{Reference: m.Person + " in " + m.Group, Err: err}
		}
	}
	return nil
}

// PutRow adds a row of an app's table named name, or brings the one of that name (any case) up to date with fields.
func (s *Service) PutRow(ctx context.Context, q *dbgen.Queries, a Actor, table, name string, fields map[string]any) error {
	t := s.Apps.Table(table)
	if t == nil {
		return Invalid(fmt.Sprintf("there is no table %q", table))
	}
	if !a.Perms.CanData(authz.DataWrite, table) {
		return Forbidden("changing " + t.Plural + " needs the " + authz.Data(authz.DataWrite, table) + " permission")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Invalid("a row needs its name")
	}
	changes := map[string]any{}
	for k, v := range fields {
		changes[k] = v
	}
	changes[t.Display] = name
	cur, err := q.GetRowByDisplay(ctx, dbgen.GetRowByDisplayParams{TableName: table, Display: name})
	creating := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !creating {
		return err
	}
	stored := map[string]any{}
	if !creating {
		stored = DecodeFields(cur.Fields)
		changes[t.Display] = cur.Display // the name stays as first written (matching ignores case)
	}
	next, msg := apps.ApplyFieldValues(t.Plural, t.Fields, stored, changes)
	if msg != "" {
		return Invalid(msg)
	}
	if err := CheckReferences(ctx, q, t.Fields, stored, next); err != nil {
		return err
	}
	raw, _ := json.Marshal(next)
	display, _ := next[t.Display].(string)
	if creating {
		_, err = q.CreateRow(ctx, dbgen.CreateRowParams{TableName: table, Display: display, Fields: raw})
		return err
	}
	if sameJSON(cur.Fields, raw) {
		return nil
	}
	_, err = q.UpdateRow(ctx, dbgen.UpdateRowParams{TableName: table, ID: cur.ID, Display: display, Fields: raw})
	return err
}

func sameJSON(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return string(xa) == string(ya)
}

// putGroup adds a group of that name, or gives the one of that name (any case) the description when one is given.
func putGroup(ctx context.Context, q *dbgen.Queries, a Actor, name string, description *string) error {
	if !a.Can(authz.GroupsManage) {
		return Forbidden("adding groups needs the groups:manage permission")
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return Invalid("a group's name is 1 to 200 characters")
	}
	g, err := q.GetGroupByName(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		desc := ""
		if description != nil {
			desc = *description
		}
		_, err = q.CreateGroup(ctx, dbgen.CreateGroupParams{Name: name, Description: desc, Restricted: false})
		return err
	}
	if err != nil || description == nil || g.Description == *description {
		return err
	}
	_, err = q.UpdateGroup(ctx, dbgen.UpdateGroupParams{ID: g.ID, Description: pgtype.Text{String: *description, Valid: true}})
	return err
}

// putPerson adds a person by email, or brings the one with that email up to date: their name, whether they are
// active, their role raised from end user to agent (never lowered, never an admin's touched), and the fields apps add
// to people. A password is set only for someone it creates.
func (s *Service) putPerson(ctx context.Context, q *dbgen.Queries, a Actor, p script.PersonPut, hashes map[string]string) error {
	if !a.Can(authz.UsersManage) {
		return Forbidden("adding people needs the users:manage permission")
	}
	email := strings.ToLower(strings.TrimSpace(p.Email))
	if !strings.Contains(email, "@") || len(email) > 254 {
		return Invalid(fmt.Sprintf("%q is not an email address", p.Email))
	}
	if p.Role != "" && p.Role != "end_user" && p.Role != "agent" {
		return Invalid("a person brought in is an end_user or an agent")
	}
	name := strings.TrimSpace(p.Name)
	u, err := q.GetUserByEmail(ctx, email)
	creating := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !creating {
		return err
	}
	if creating {
		if name == "" {
			name = email
		}
		role := p.Role
		if role == "" {
			role = "end_user"
		}
		made, err := q.CreateUser(ctx, dbgen.CreateUserParams{Email: email, Name: name, Role: role})
		if err != nil {
			return err
		}
		u = made
		if p.Password != "" {
			hash, ok := hashes[p.Password]
			if !ok {
				if hash, err = auth.HashPassword(p.Password); err != nil {
					return Invalid("the password is not one ServiceLater accepts (8 to 72 characters)")
				}
				hashes[p.Password] = hash
			}
			if err := q.SetUserPassword(ctx, dbgen.SetUserPasswordParams{UserID: u.ID, PasswordHash: hash}); err != nil {
				return err
			}
		}
	} else if u.AppName.Valid {
		return Invalid("that address belongs to an app")
	}
	// An admin is never changed by an import, but for the fields apps add: a ServiceNow user sharing an admin's
	// address must not rename or deactivate them.
	if !creating && u.Role == "admin" {
		if len(p.Fields) > 0 {
			return s.SetPersonFields(ctx, q, u.ID, p.Fields)
		}
		return nil
	}
	args := dbgen.UpdateUserParams{ID: u.ID}
	change := false
	if !creating && name != "" && name != u.Name {
		args.Name, change = pgtype.Text{String: name, Valid: true}, true
	}
	if p.Role == "agent" && u.Role == "end_user" {
		args.Role, change = pgtype.Text{String: "agent", Valid: true}, true
	}
	if p.Active != nil && *p.Active == u.DeactivatedAt.Valid {
		args.Deactivated, change = pgtype.Bool{Bool: !*p.Active, Valid: true}, true
	}
	if change {
		saved, err := q.UpdateUser(ctx, args)
		if err != nil {
			return err
		}
		if saved.DeactivatedAt.Valid && !u.DeactivatedAt.Valid {
			if err := q.RevokeUserSessions(ctx, u.ID); err != nil {
				return err
			}
		}
	}
	if len(p.Fields) > 0 {
		return s.SetPersonFields(ctx, q, u.ID, p.Fields)
	}
	return nil
}

// addMember puts a person (by email) in a group (by name); nothing when they are in it already.
func addMember(ctx context.Context, q *dbgen.Queries, a Actor, group, person string) error {
	if !a.Can(authz.GroupsManage) {
		return Forbidden("changing groups' members needs the groups:manage permission")
	}
	g, err := q.GetGroupByName(ctx, strings.TrimSpace(group))
	if errors.Is(err, pgx.ErrNoRows) {
		return Invalid(fmt.Sprintf("there is no group %q", group))
	} else if err != nil {
		return err
	}
	u, err := q.GetUserByEmail(ctx, strings.ToLower(strings.TrimSpace(person)))
	if errors.Is(err, pgx.ErrNoRows) {
		return Invalid(fmt.Sprintf("there is no one with the address %q", person))
	} else if err != nil {
		return err
	}
	return q.AddGroupMember(ctx, dbgen.AddGroupMemberParams{GroupID: g.ID, UserID: u.ID})
}

// SetPersonFields applies changes to a person's added fields, checked against the installed apps' definitions
// (docs/apps-platform.md §8.6).
func (s *Service) SetPersonFields(ctx context.Context, q *dbgen.Queries, id uuid.UUID, changes map[string]any) error {
	defs := s.Apps.PersonFieldList()
	raw, err := q.GetPersonFields(ctx, id)
	if err != nil {
		return err
	}
	stored := DecodeFields(raw)
	fields, msg := apps.ApplyFieldValues("People", defs, stored, changes)
	if msg != "" {
		return Invalid(msg)
	}
	if err := CheckReferences(ctx, q, defs, stored, fields); err != nil {
		return err
	}
	if sameJSON(raw, mustJSON(fields)) {
		return nil
	}
	return q.SetPersonFields(ctx, dbgen.SetPersonFieldsParams{UserID: id, Fields: mustJSON(fields)})
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
