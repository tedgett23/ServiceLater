package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"gopkg.in/yaml.v3"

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

// roleFileYAML is a role definition as written into an app's studio layer.
type roleFileYAML struct {
	Kind        string   `yaml:"kind"`
	Name        string   `yaml:"name"`
	Label       string   `yaml:"label,omitempty"`
	Description *string  `yaml:"description,omitempty"`
	Permissions []string `yaml:"permissions,omitempty"`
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
	s, err := h.loadStudioApp(r.Context(), app)
	if err != nil {
		writeStudioError(w, err)
		return
	}
	path := "roles/" + name + ".yaml"
	if d, ok := s.definitionOf("role", name); ok {
		path = d.Path
	}
	perms := slices.Clone(req.Permissions)
	slices.Sort(perms)
	want := roleFileYAML{Kind: "role", Name: name, Label: strings.TrimSpace(req.Label), Description: &req.Description, Permissions: perms}
	content, err := roleOverride(s.bundle, path, want)
	if err != nil {
		writeDBError(w, err)
		return
	}
	if _, err := h.installStudio(r, app, path, content, "the role cannot be saved"); err != nil {
		writeStudioError(w, err)
		return
	}
	h.perms.Forget()
	out, err := h.roleNow(r, name)
	if err != nil {
		writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// roleOverride is what the studio layer keeps for a role: over one the app ships, only the keys that differ (nil when
// nothing does); a new one whole.
func roleOverride(b *apps.Bundle, path string, want roleFileYAML) ([]byte, error) {
	base, below, err := b.Below(path)
	if err != nil {
		return nil, err
	}
	if !below {
		return yaml.Marshal(want)
	}
	var was roleFileYAML
	if err := yaml.Unmarshal(base, &was); err != nil {
		return nil, err
	}
	slices.Sort(was.Permissions)
	over := roleFileYAML{Kind: "role", Name: want.Name}
	changed := false
	if want.Label != was.Label {
		over.Label, changed = want.Label, true
	}
	wasDesc := ""
	if was.Description != nil {
		wasDesc = *was.Description
	}
	if *want.Description != wasDesc {
		over.Description, changed = want.Description, true
	}
	if !slices.Equal(want.Permissions, was.Permissions) {
		over.Permissions, changed = want.Permissions, true
	}
	if !changed {
		return nil, nil
	}
	return yaml.Marshal(over)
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
	s, err := h.loadStudioApp(r.Context(), app)
	if err != nil {
		writeStudioError(w, err)
		return
	}
	d, ok := s.definitionOf("role", name)
	if !ok || !slices.Contains(d.Layers, "studio") {
		writeError(w, http.StatusNotFound, fmt.Sprintf("%s has no edits made here", name))
		return
	}
	if _, err := h.installStudio(r, app, d.Path, nil, "the edits cannot be undone"); err != nil {
		writeStudioError(w, err)
		return
	}
	h.perms.Forget()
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
