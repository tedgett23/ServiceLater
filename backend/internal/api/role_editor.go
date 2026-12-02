package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// roleSaveRequest is a role as the role editor sends it.
type roleSaveRequest struct {
	// App is the app a new role goes in (any installed app); a role that exists stays in its own app.
	App         string   `json:"app"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

// roleApp is the app that defines a role, or "" for none.
func (h *handlers) roleApp(r *http.Request, name string) (string, error) {
	var app string
	err := db.WithSystem(r.Context(), h.pool, func(tx pgx.Tx) error {
		x, err := dbgen.New(tx).GetRole(r.Context(), name)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		app = x.AppName.String
		return err
	})
	return app, err
}

// PUT /roles/{name} (roles:manage) with {"app", "label", "description", "permissions"}: create a role, or change one,
// in its app's studio layer (a new one in the app given), and install it at once, as an app would ship it: edits made
// here are kept apart from the app, as only what they change, and can be exported as the app's local/ files. Every
// problem is listed (422) and nothing changes. Built-in base roles cannot be defined.
func (h *handlers) putRole(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	var req roleSaveRequest
	if !decode(w, r, &req) {
		return
	}
	if slices.Contains(apps.BuiltInRoles, name) {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("%s is a built-in base role: it is set on people, not defined", name))
		return
	}
	if !apps.ValidName(name) {
		writeError(w, http.StatusUnprocessableEntity, "a role's name is lower case letters, digits and dashes, such as change-manager")
		return
	}
	owner, err := h.roleApp(r, name)
	if err != nil {
		writeDBError(w, err)
		return
	}
	app := owner
	switch {
	case owner != "" && req.App != "" && req.App != owner:
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("the role %s belongs to the app %s", name, owner))
		return
	case owner == "" && req.App == "":
		writeError(w, http.StatusUnprocessableEntity, `a new role needs "app": the app it goes in`)
		return
	case owner == "":
		app = req.App
	}
	want, err := apps.RoleYAML(&apps.Role{Name: name, Label: req.Label, Description: req.Description, Permissions: req.Permissions})
	if err == nil {
		_, err = h.storeDefinition(r, "role", defKinds["role"], app, name, want, false)
	}
	if err != nil {
		writeStudioError(w, err)
		return
	}
	out, err := h.roleNow(r, name)
	if err != nil {
		writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// DELETE /roles/{name}/edits (roles:manage): take away the edits made here to a role: one its app ships goes back to
// the app's version (200 with it); one created here is removed with its grants (204).
func (h *handlers) resetRole(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	app, err := h.roleApp(r, name)
	if err != nil {
		writeDBError(w, err)
		return
	}
	if app == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err := h.undoDefinition(r, "role", app, name); err != nil {
		writeStudioError(w, err)
		return
	}
	if still, err := h.roleApp(r, name); err != nil || still == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	out, err := h.roleNow(r, name)
	if err != nil {
		writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// roleNow is a role as it is now, read as the system (whoever saved it may read roles).
func (h *handlers) roleNow(r *http.Request, name string) (roleDTO, error) {
	var out roleDTO
	err := db.WithSystem(r.Context(), h.pool, func(tx pgx.Tx) error {
		x, err := dbgen.New(tx).GetRole(r.Context(), name)
		out = roleDTO{Name: x.Name, Label: x.Label, Description: x.Description, Permissions: x.Permissions, App: x.AppName.String}
		return err
	})
	if err != nil {
		return out, err
	}
	edited, err := h.editedRoles(r)
	out.Edited = edited[name]
	return out, err
}

// editedRoles are the roles with edits made here (a file under roles/ in their app's studio layer).
func (h *handlers) editedRoles(r *http.Request) (map[string]bool, error) {
	out := map[string]bool{}
	err := db.WithSystem(r.Context(), h.pool, func(tx pgx.Tx) error {
		rows, err := dbgen.New(tx).ListStudioPaths(r.Context(), "roles/")
		for _, x := range rows {
			out[strings.TrimSuffix(strings.TrimPrefix(x.Path, "roles/"), ".yaml")] = true
		}
		return err
	})
	return out, err
}
