package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/records"
)

// Organizations (docs/apps-platform.md §8.8): customers. People, groups and records may belong to one; none means
// the provider (the instance's own staff). Someone in an organization sees only its people, groups and memberships
// and the provider's (RLS, 00002_people); the provider's people see everything. Apps add fields to them
// (organization_fields); the customers app builds on them.

// organizationDTO is an organization.
type organizationDTO struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	// Fields are the values of the fields apps add to organizations (GET /organizations/fields), by name.
	Fields map[string]any `json:"fields"`
	// RefLabels are the names to show for its reference fields' values, by id (single organizations).
	RefLabels map[string]string `json:"ref_labels,omitempty"`
	// People and Groups are how many active people and groups belong to it (lists).
	People    int64     `json:"people"`
	Groups    int64     `json:"groups"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func toOrganization(o dbgen.Organization) organizationDTO {
	return organizationDTO{ID: o.ID, Name: o.Name, Fields: records.DecodeFields(o.Fields), CreatedAt: o.CreatedAt.Time, UpdatedAt: o.UpdatedAt.Time}
}

// setOrganization moves someone or a group to an organization (nil: the provider's), which needs
// organizations:manage: it decides who sees whom in the directory.
func setOrganization(ctx context.Context, q *dbgen.Queries, p auth.Principal, org *uuid.UUID, set func(uuid.NullUUID) error) error {
	if !p.Can(authz.OrganizationsManage) {
		return forbidden("saying which organization someone or a group belongs to needs the organizations:manage permission")
	}
	v := uuid.NullUUID{}
	if org != nil {
		if _, err := q.GetOrganization(ctx, *org); errors.Is(err, pgx.ErrNoRows) {
			return invalid("there is no such organization")
		} else if err != nil {
			return err
		}
		v = uuid.NullUUID{UUID: *org, Valid: true}
	}
	return set(v)
}

func orgConflict(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "23505":
			return &apiError{http.StatusConflict, "there is already an organization of that name"}
		case "23503":
			return &apiError{http.StatusConflict, "people, groups or records still belong to it: move them first"}
		}
	}
	return err
}

func cleanOrgName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || len([]rune(s)) > 200 {
		return "", invalid("an organization's name is 1 to 200 characters")
	}
	return s, nil
}

// GET /organizations?q=&limit= (signed in): the organizations the caller sees, by name (the provider's people: all;
// anyone else: their own), with how many people and groups belong to each.
func (h *handlers) listOrganizations(w http.ResponseWriter, r *http.Request) {
	limit := int32(200)
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			writeError(w, http.StatusBadRequest, "limit must be 1 to 1000")
			return
		}
		limit = int32(n) //nolint:gosec // bounded above
	}
	args := dbgen.ListOrganizationsParams{Lim: limit}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		args.Q = pgtype.Text{String: likeEscape(q), Valid: true}
	}
	out := []organizationDTO{}
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		rows, err := q.ListOrganizations(r.Context(), args)
		for _, o := range rows {
			d := toOrganization(dbgen.Organization{ID: o.ID, Name: o.Name, Fields: o.Fields, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt})
			d.People, d.Groups = o.People, o.Groups
			out = append(out, d)
		}
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// organizationDetailDTO is an organization with who belongs to it.
type organizationDetailDTO struct {
	organizationDTO
	// Members are its people (at most 500), for those who may read the directory's details (users:read).
	Members []orgMemberDTO `json:"members"`
	// GroupList are its groups.
	GroupList []groupRefDTO `json:"group_list"`
}

type orgMemberDTO struct {
	ID            uuid.UUID  `json:"id"`
	Name          string     `json:"name"`
	Email         string     `json:"email"`
	Role          string     `json:"role"`
	DeactivatedAt *time.Time `json:"deactivated_at"`
}

// GET /organizations/{id} (signed in, an organization the caller sees): it, its groups and (users:read) its people.
func (h *handlers) getOrganization(w http.ResponseWriter, r *http.Request) {
	id, ok := urlUUID(w, r, "id")
	if !ok {
		return
	}
	var out organizationDetailDTO
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		o, err := q.GetOrganization(r.Context(), id)
		if err != nil {
			return err
		}
		out.organizationDTO = toOrganization(o)
		if out.RefLabels, err = records.ReferenceLabels(r.Context(), q, h.apps.OrganizationFieldList(), out.Fields); err != nil {
			return err
		}
		out.Members, out.GroupList = []orgMemberDTO{}, []groupRefDTO{}
		if p.Perms.Has(authz.UsersRead) {
			people, err := q.ListOrganizationPeople(r.Context(), uuid.NullUUID{UUID: id, Valid: true})
			if err != nil {
				return err
			}
			for _, u := range people {
				m := orgMemberDTO{ID: u.ID, Name: u.Name, Email: u.Email, Role: u.Role}
				if u.DeactivatedAt.Valid {
					m.DeactivatedAt = &u.DeactivatedAt.Time
				}
				out.Members = append(out.Members, m)
			}
		}
		groups, err := q.ListOrganizationGroups(r.Context(), uuid.NullUUID{UUID: id, Valid: true})
		for _, g := range groups {
			out.GroupList = append(out.GroupList, groupRefDTO{ID: g.ID, Name: g.Name})
		}
		out.People, out.Groups = int64(len(out.Members)), int64(len(out.GroupList))
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// checkOrgFields applies changes to an organization's added fields, checked against the installed apps' definitions.
func (h *handlers) checkOrgFields(ctx context.Context, q *dbgen.Queries, stored, changes map[string]any) ([]byte, error) {
	defs := h.apps.OrganizationFieldList()
	fields, msg := apps.ApplyFieldValues("Organizations", defs, stored, changes)
	if msg != "" {
		return nil, invalid(msg)
	}
	if err := records.CheckReferences(ctx, q, defs, stored, fields); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(fields)
	return raw, nil
}

// POST /organizations (organizations:manage) with {"name", "fields"?}: add an organization (a customer).
func (h *handlers) createOrganization(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		// Fields are values of the fields apps add to organizations, by name.
		Fields map[string]any `json:"fields"`
	}
	if !decode(w, r, &req) {
		return
	}
	var out organizationDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		name, err := cleanOrgName(req.Name)
		if err != nil {
			return err
		}
		raw, err := h.checkOrgFields(r.Context(), q, map[string]any{}, req.Fields)
		if err != nil {
			return err
		}
		o, err := q.CreateOrganization(r.Context(), dbgen.CreateOrganizationParams{Name: name, Fields: raw})
		if err != nil {
			return orgConflict(err)
		}
		out = toOrganization(o)
		return nil
	}) {
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// PATCH /organizations/{id} (organizations:manage) with {"name"?, "fields"?}: rename it, or change the fields given
// (null clears one).
func (h *handlers) updateOrganization(w http.ResponseWriter, r *http.Request) {
	id, ok := urlUUID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Name *string `json:"name"`
		// Fields changes the fields apps add to organizations, by name; null clears one.
		Fields map[string]any `json:"fields"`
	}
	if !decode(w, r, &req) {
		return
	}
	var out organizationDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		o, err := q.GetOrganization(r.Context(), id)
		if err != nil {
			return err
		}
		name := o.Name
		if req.Name != nil {
			if name, err = cleanOrgName(*req.Name); err != nil {
				return err
			}
		}
		raw, err := h.checkOrgFields(r.Context(), q, records.DecodeFields(o.Fields), req.Fields)
		if err != nil {
			return err
		}
		o, err = q.UpdateOrganization(r.Context(), dbgen.UpdateOrganizationParams{ID: id, Name: name, Fields: raw})
		if err != nil {
			return orgConflict(err)
		}
		out = toOrganization(o)
		out.RefLabels, err = records.ReferenceLabels(r.Context(), q, h.apps.OrganizationFieldList(), out.Fields)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// DELETE /organizations/{id} (organizations:manage): remove an organization nobody, no group and no record belongs
// to (409 otherwise).
func (h *handlers) deleteOrganization(w http.ResponseWriter, r *http.Request) {
	id, ok := urlUUID(w, r, "id")
	if !ok {
		return
	}
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		n, err := q.DeleteOrganization(r.Context(), id)
		if err == nil && n == 0 {
			return notFound()
		}
		return orgConflict(err)
	}) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /organizations/fields (signed in): the fields installed apps add to organizations, set by set.
func (h *handlers) listOrganizationFields(w http.ResponseWriter, _ *http.Request) {
	out := []personFieldsDTO{}
	for _, pf := range h.apps.OrganizationFields() {
		out = append(out, personFieldsDTO{App: pf.App, Name: pf.Name, Section: pf.Section, Fields: pf.Fields})
	}
	writeJSON(w, http.StatusOK, out)
}
