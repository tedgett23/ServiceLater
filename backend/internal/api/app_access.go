package api

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// Who sees a custom app's records (docs/apps-platform.md §9.6, migration 00020_private_types). A custom app's record
// types are private: the wildcard records:<verb>:* covers them only for people holding one of the roles its admins
// chose (admin, until they choose), or for everyone holding it once they say so. Grants that name a type (an app's
// own roles usually do) always count. It is per app, never one switch for every app.

const (
	accessRoles    = "roles"    // only the chosen roles see its records through the wildcard
	accessEveryone = "everyone" // whoever holds the wildcard (agents, admins) does
)

// appAccessDTO is who sees an app's records.
type appAccessDTO struct {
	App string `json:"app"`
	// Types are the record types the app defines (the setting is about them); empty for an app that defines none.
	Types []sectionTypeDTO `json:"types"`
	// Visibility is roles (only Roles see its records through records:<verb>:*) or everyone (whoever holds it does).
	Visibility string `json:"visibility"`
	// Roles are the roles that see them when Visibility is roles. People granted a permission that names a type see
	// it whatever this says.
	Roles []string `json:"roles"`
	// Set says an admin chose this; false while the default (admins only) applies.
	Set       bool       `json:"set"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

func (h *handlers) appAccess(r *http.Request, q *dbgen.Queries, app string) (appAccessDTO, error) {
	out := appAccessDTO{App: app, Types: []sectionTypeDTO{}, Visibility: accessRoles, Roles: []string{"admin"}}
	types, err := q.ListAppOwnTypes(r.Context(), pgtype.Text{String: app, Valid: true})
	if err != nil {
		return out, err
	}
	for _, t := range types {
		out.Types = append(out.Types, sectionTypeDTO{Type: t.Type, Label: t.Label, Plural: t.Plural})
	}
	a, err := q.GetAppRecordAccess(r.Context(), app)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return out, nil
	case err != nil:
		return out, err
	}
	out.Visibility, out.Roles, out.Set, out.UpdatedAt = a.Visibility, a.Roles, true, &a.UpdatedAt.Time
	if out.Roles == nil {
		out.Roles = []string{}
	}
	return out, nil
}

// GET /apps/{name}/record-access (apps:manage): who sees the records of the types an app defines.
func (h *handlers) getAppAccess(w http.ResponseWriter, r *http.Request) {
	app := chi.URLParam(r, "name")
	if !h.installed(app) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var out appAccessDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		var err error
		out, err = h.appAccess(r, q, app)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// appAccessRequest says who sees an app's records.
type appAccessRequest struct {
	// Visibility is roles or everyone.
	Visibility string `json:"visibility"`
	// Roles are the roles that see them when Visibility is roles (at least one; admin is usually among them).
	Roles []string `json:"roles"`
}

// PUT /apps/{name}/record-access (apps:manage and roles:manage) with {"visibility", "roles"}: choose who sees the
// records of the types an app defines through records:<verb>:* — only people holding one of the roles, or everyone
// who holds it. It changes who sees records, so it needs roles:manage, as restricting a group does; it applies at once.
func (h *handlers) putAppAccess(w http.ResponseWriter, r *http.Request) {
	app := chi.URLParam(r, "name")
	var req appAccessRequest
	if !decode(w, r, &req) {
		return
	}
	if !h.installed(app) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var out appAccessDTO
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		switch req.Visibility {
		case accessEveryone:
			req.Roles = []string{}
		case accessRoles:
			known, err := q.RoleNames(r.Context())
			if err != nil {
				return err
			}
			if len(req.Roles) == 0 {
				return invalid("choose at least one role, or let everyone who works every record type see them")
			}
			for _, role := range req.Roles {
				if !slices.Contains(known, role) {
					return invalid("there is no role " + role)
				}
			}
			slices.Sort(req.Roles)
			req.Roles = slices.Compact(req.Roles)
		default:
			return invalid("visibility must be roles or everyone")
		}
		if !p.Can(authz.RolesManage) {
			return forbidden("choosing who sees an app's records changes what people can see, so it needs the roles:manage permission")
		}
		if err := q.UpsertAppRecordAccess(r.Context(), dbgen.UpsertAppRecordAccessParams{AppName: app, Visibility: req.Visibility, Roles: req.Roles}); err != nil {
			return err
		}
		var err error
		out, err = h.appAccess(r, q, app)
		return err
	}) {
		return
	}
	h.perms.Forget()
	writeJSON(w, http.StatusOK, out)
}

// installed reports whether an app is installed.
func (h *handlers) installed(app string) bool {
	return slices.ContainsFunc(h.apps.Apps(), func(a apps.Installed) bool { return a.Name == app })
}
