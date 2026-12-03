package api

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

const (
	maxGroupName        = 100
	maxGroupDescription = 1000
)

// groupDTO is a team: what a ticket is routed to, and what group('name') in a workflow resolves to.
type groupDTO struct {
	ID uuid.UUID `json:"id"`
	// Name is unique whatever its case; expressions refer to a group by it.
	Name        string `json:"name"`
	Description string `json:"description"`
	// Restricted keeps the records routed to it to its members (and their requesters, assignees and those who hold
	// restricted:read): other staff do not see them.
	Restricted bool `json:"restricted"`
	// CalendarID is the business calendar the group works by, or null: SLAs that count "the assignment group's
	// calendar" use it for records routed here.
	CalendarID *uuid.UUID `json:"calendar_id"`
	// OrganizationID is the organization (customer) it belongs to; null for the provider's own. Someone in an
	// organization sees only its groups and the provider's.
	OrganizationID *uuid.UUID `json:"organization_id"`
	MemberCount    int64      `json:"member_count"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// memberDTO is one person in a group.
type memberDTO struct {
	ID      uuid.UUID `json:"id"`
	Email   string    `json:"email"`
	Name    string    `json:"name"`
	Role    string    `json:"role"`
	AddedAt time.Time `json:"added_at"`
	// DeactivatedAt is set for someone who can no longer sign in. They stay listed, but group() leaves them out.
	DeactivatedAt *time.Time `json:"deactivated_at"`
}

// groupDetailDTO is a group with everyone in it, and the roles it gives them.
type groupDetailDTO struct {
	groupDTO
	// Members are everyone in it, for those who may read the directory's details (users:read); empty for anyone else,
	// who has member_count.
	Members []memberDTO   `json:"members"`
	Roles   []heldRoleDTO `json:"roles"`
}

func toGroup(g dbgen.Group, members int64) groupDTO {
	out := groupDTO{ID: g.ID, Name: g.Name, Description: g.Description, Restricted: g.Restricted, MemberCount: members, CreatedAt: g.CreatedAt.Time, UpdatedAt: g.UpdatedAt.Time}
	if g.CalendarID.Valid {
		out.CalendarID = &g.CalendarID.UUID
	}
	if g.OrganizationID.Valid {
		out.OrganizationID = &g.OrganizationID.UUID
	}
	return out
}

func validGroupName(s string) error {
	if n := utf8.RuneCountInString(s); n < 1 || n > maxGroupName {
		return invalid("name must be 1 to 100 characters")
	}
	return nil
}

// groupConflict turns a clash on the unique name into a 409 the person can act on.
func groupConflict(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return &apiError{http.StatusConflict, "a group with that name already exists"}
	}
	return err
}

// urlUUID reads a path parameter that must be an id. Anything else cannot name a row, so it is a 404 like a missing one.
func urlUUID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return uuid.Nil, false
	}
	return id, true
}

// GET /groups: every group, by name. Anyone signed in may read them, for pickers and to see who a ticket is with.
func (h *handlers) listGroups(w http.ResponseWriter, r *http.Request) {
	out := []groupDTO{}
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		rows, err := q.ListGroups(r.Context())
		for _, g := range rows {
			out = append(out, toGroup(dbgen.Group{ID: g.ID, Name: g.Name, Description: g.Description, Restricted: g.Restricted, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt, CalendarID: g.CalendarID, OrganizationID: g.OrganizationID}, g.MemberCount))
		}
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// restrictGuard explains why someone may not restrict a group, or lift it: who sees its records would change.
func restrictGuard(p auth.Principal) error {
	if !p.Can(authz.RolesManage) {
		return forbidden("restricting a group, or lifting it, changes who sees its records, so it needs the roles:manage permission")
	}
	return nil
}

// POST /groups (admin) with {"name": "...", "description": "...", "restricted": false, "organization_id"?}. Making it
// restricted needs roles:manage; putting it in an organization, organizations:manage.
func (h *handlers) createGroup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		// Restricted keeps the records routed to the group to its members.
		Restricted bool `json:"restricted"`
		// OrganizationID puts it in an organization (a customer's group); none: the provider's.
		OrganizationID *uuid.UUID `json:"organization_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	var out groupDTO
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		name := strings.TrimSpace(req.Name)
		if err := validGroupName(name); err != nil {
			return err
		}
		if len(req.Description) > maxGroupDescription {
			return invalid("description must be at most 1000 characters")
		}
		if req.Restricted {
			if err := restrictGuard(p); err != nil {
				return err
			}
		}
		g, err := q.CreateGroup(r.Context(), dbgen.CreateGroupParams{Name: name, Description: req.Description, Restricted: req.Restricted})
		if err != nil {
			return groupConflict(err)
		}
		if req.OrganizationID != nil {
			if err := setOrganization(r.Context(), q, p, req.OrganizationID, func(org uuid.NullUUID) error {
				return q.SetGroupOrganization(r.Context(), dbgen.SetGroupOrganizationParams{ID: g.ID, OrganizationID: org})
			}); err != nil {
				return err
			}
			g.OrganizationID = uuid.NullUUID{UUID: *req.OrganizationID, Valid: true}
		}
		out = toGroup(g, 0)
		return nil
	}) {
		return
	}
	w.Header().Set("Location", "/api/v1/groups/"+out.ID.String())
	writeJSON(w, http.StatusCreated, out)
}

// GET /groups/{id}: a group, its roles and (for users:read) its members.
func (h *handlers) getGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := urlUUID(w, r, "id")
	if !ok {
		return
	}
	var out groupDetailDTO
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		g, err := q.GetGroup(r.Context(), id)
		if err != nil {
			return err
		}
		out.groupDTO = toGroup(dbgen.Group{ID: g.ID, Name: g.Name, Description: g.Description, Restricted: g.Restricted, CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt, CalendarID: g.CalendarID, OrganizationID: g.OrganizationID}, g.MemberCount)
		out.Members = []memberDTO{}
		if p.Perms.Has(authz.UsersRead) {
			if out.Members, err = groupMembers(r, q, id); err != nil {
				return err
			}
		}
		out.Roles, err = groupRoles(r, q, id)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func groupMembers(r *http.Request, q *dbgen.Queries, id uuid.UUID) ([]memberDTO, error) {
	rows, err := q.ListGroupMembers(r.Context(), id)
	out := make([]memberDTO, len(rows))
	for i, m := range rows {
		out[i] = memberDTO{ID: m.ID, Email: m.Email, Name: m.Name, Role: m.Role, AddedAt: m.AddedAt.Time}
		if m.DeactivatedAt.Valid {
			out[i].DeactivatedAt = &m.DeactivatedAt.Time
		}
	}
	return out, err
}

// PATCH /groups/{id} (admin) with {"name"?, "description"?, "restricted"?, "calendar_id"?}. Renaming a group breaks any
// expression that names it. Changing restricted needs roles:manage. calendar_id (null for none) is the group's working
// hours; a change applies to its records' SLA clocks from their next save.
func (h *handlers) updateGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := urlUUID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		// Restricted keeps the records routed to the group to its members.
		Restricted *bool `json:"restricted"`
		// CalendarID is the business calendar the group works by; null for none.
		CalendarID nullable[uuid.UUID] `json:"calendar_id"`
		// OrganizationID moves it to an organization (organizations:manage); null: the provider's.
		OrganizationID nullable[uuid.UUID] `json:"organization_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	var out groupDTO
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		args := dbgen.UpdateGroupParams{ID: id}
		if req.Restricted != nil {
			cur, err := q.GetGroup(r.Context(), id)
			if err != nil {
				return err
			}
			if cur.Restricted != *req.Restricted {
				if err := restrictGuard(p); err != nil {
					return err
				}
			}
			args.Restricted = pgtype.Bool{Bool: *req.Restricted, Valid: true}
		}
		if req.Name != nil {
			name := strings.TrimSpace(*req.Name)
			if err := validGroupName(name); err != nil {
				return err
			}
			args.Name = pgtype.Text{String: name, Valid: true}
		}
		if req.Description != nil {
			if len(*req.Description) > maxGroupDescription {
				return invalid("description must be at most 1000 characters")
			}
			args.Description = pgtype.Text{String: *req.Description, Valid: true}
		}
		g, err := q.UpdateGroup(r.Context(), args)
		if err != nil {
			return groupConflict(err)
		}
		if req.CalendarID.Set {
			cal := uuid.NullUUID{}
			if req.CalendarID.Value != nil {
				cal = uuid.NullUUID{UUID: *req.CalendarID.Value, Valid: true}
			}
			if err := q.SetGroupCalendar(r.Context(), dbgen.SetGroupCalendarParams{ID: id, CalendarID: cal}); err != nil {
				var pe *pgconn.PgError
				if errors.As(err, &pe) && pe.Code == "23503" {
					return invalid("calendar_id is not a business calendar")
				}
				return err
			}
		}
		if req.OrganizationID.Set {
			if err := setOrganization(r.Context(), q, p, req.OrganizationID.Value, func(org uuid.NullUUID) error {
				return q.SetGroupOrganization(r.Context(), dbgen.SetGroupOrganizationParams{ID: id, OrganizationID: org})
			}); err != nil {
				return err
			}
		}
		cur, err := q.GetGroup(r.Context(), g.ID)
		out = toGroup(dbgen.Group{ID: cur.ID, Name: cur.Name, Description: cur.Description, CreatedAt: cur.CreatedAt, UpdatedAt: cur.UpdatedAt,
			Restricted: cur.Restricted, CalendarID: cur.CalendarID, OrganizationID: cur.OrganizationID}, cur.MemberCount)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// DELETE /groups/{id} (admin). A group that tickets are assigned to cannot be deleted: move them first.
func (h *handlers) deleteGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := urlUUID(w, r, "id")
	if !ok {
		return
	}
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		n, err := q.DeleteGroup(r.Context(), id)
		var pe *pgconn.PgError
		switch {
		case errors.As(err, &pe) && pe.Code == "23503":
			return &apiError{http.StatusConflict, "tickets or configuration items are assigned to this group; move them to another group first"}
		case err != nil:
			return err
		case n == 0:
			return notFound() // missing, or not an admin: RLS hides the row from the delete
		}
		return nil
	}) {
		return
	}
	h.perms.Forget() // anyone's permissions may have changed
	w.WriteHeader(http.StatusNoContent)
}

// GET /groups/{id}/members (users:read): who is in a group, with their emails and roles (the directory's details).
func (h *handlers) listGroupMembers(w http.ResponseWriter, r *http.Request) {
	id, ok := urlUUID(w, r, "id")
	if !ok {
		return
	}
	var out []memberDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		if _, err := q.GetGroup(r.Context(), id); err != nil {
			return err
		}
		var err error
		out, err = groupMembers(r, q, id)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// PUT /groups/{id}/members/{userId} (admin): add someone. Adding someone already in the group changes nothing.
func (h *handlers) addGroupMember(w http.ResponseWriter, r *http.Request) {
	id, ok := urlUUID(w, r, "id")
	if !ok {
		return
	}
	userID, ok := urlUUID(w, r, "userId")
	if !ok {
		return
	}
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		if _, err := q.GetGroup(r.Context(), id); err != nil {
			return err
		}
		if u, err := q.GetUser(r.Context(), userID); err != nil {
			return err
		} else if u.AppName.Valid {
			return invalid("an app's identity cannot join a group: its permissions come from its manifest")
		}
		if err := membershipGuard(r, q, p, id); err != nil {
			return err
		}
		return q.AddGroupMember(r.Context(), dbgen.AddGroupMemberParams{GroupID: id, UserID: userID})
	}) {
		return
	}
	h.perms.Forget() // anyone's permissions may have changed
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /groups/{id}/members/{userId} (admin): take someone out. Tickets already assigned to them keep their
// assignee; the next change of group is what lets go of them.
func (h *handlers) removeGroupMember(w http.ResponseWriter, r *http.Request) {
	id, ok := urlUUID(w, r, "id")
	if !ok {
		return
	}
	userID, ok := urlUUID(w, r, "userId")
	if !ok {
		return
	}
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		if err := membershipGuard(r, q, p, id); err != nil {
			return err
		}
		n, err := q.RemoveGroupMember(r.Context(), dbgen.RemoveGroupMemberParams{GroupID: id, UserID: userID})
		if err == nil && n == 0 {
			return notFound()
		}
		return err
	}) {
		return
	}
	h.perms.Forget() // anyone's permissions may have changed
	w.WriteHeader(http.StatusNoContent)
}

// membershipGuard explains what RLS would refuse anyway: a group that holds roles gives them to its members, so
// changing who is in it needs roles:manage as well (migrations/00004_access.sql).
func membershipGuard(r *http.Request, q *dbgen.Queries, p auth.Principal, groupID uuid.UUID) error {
	if p.Can(authz.RolesManage) {
		return nil
	}
	roles, err := q.ListGroupRoles(r.Context(), uuid.NullUUID{UUID: groupID, Valid: true})
	if err != nil {
		return err
	}
	if len(roles) > 0 {
		return forbidden("this group holds roles, so changing who is in it needs the roles:manage permission")
	}
	g, err := q.GetGroup(r.Context(), groupID)
	if err != nil {
		return err
	}
	if g.Restricted {
		return forbidden("this group is restricted, so changing who is in it (and so who sees its records) needs the roles:manage permission")
	}
	return nil
}
