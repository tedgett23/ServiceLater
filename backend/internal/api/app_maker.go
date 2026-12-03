package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// Making apps here (docs/apps-platform.md §4.8): a new app from Admin → Apps, its manifest edited on its page (with
// the definition editor's Form and YAML views), what it defines listed with links to their editors, and a download
// of the whole app, every layer folded into default/, to install elsewhere or keep in a repository.

// newAppRequest is a new app.
type newAppRequest struct {
	// Name is how everything refers to it: lowercase letters, digits and hyphens.
	Name        string `json:"name"`
	Description string `json:"description"`
	Author      string `json:"author"`
	// Dependencies are the apps it builds on, each with a version constraint (">=0.1.0").
	Dependencies []apps.Dependency `json:"dependencies"`
}

// appDefinitionDTO is one thing an app defines.
type appDefinitionDTO struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Edited says this instance changed or added it (local files or the editors).
	Edited bool `json:"edited"`
}

// appDetailDTO is an app with what it defines.
type appDetailDTO struct {
	installedAppDTO
	Definitions []appDefinitionDTO `json:"items"`
}

// POST /apps (apps:manage) with {"name", "description", "author", "dependencies"}: make a new, empty app here. Its
// definitions are then made in the editors, and kept in its edit layer. 201 with the app.
func (h *handlers) createApp(w http.ResponseWriter, r *http.Request) {
	var req newAppRequest
	if !decode(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if firstParty(name) || slices.ContainsFunc(h.apps.Apps(), func(a apps.Installed) bool { return a.Name == name }) {
		writeError(w, http.StatusConflict, "an app named "+name+" is already installed")
		return
	}
	b, err := apps.NewApp(apps.Manifest{Name: name, Description: req.Description, Author: req.Author, Deps: req.Dependencies})
	if err != nil {
		writeAppError(w, err)
		return
	}
	c, err := b.Compile()
	if err != nil {
		writeAppError(w, problems("the app cannot be made", err))
		return
	}
	p, _ := auth.PrincipalFrom(r.Context())
	who, err := h.installer(r.Context(), p, false)
	if err != nil {
		writeDBError(w, err)
		return
	}
	if _, err := apps.Install(r.Context(), h.pool, c, apps.InstallOptions{InstalledBy: who}); err != nil {
		writeAppError(w, err)
		return
	}
	h.applied(r)
	out, err := h.appDetail(r, name)
	if err != nil {
		writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

// GET /apps/{name} (apps:manage): an installed app and everything it defines.
func (h *handlers) getApp(w http.ResponseWriter, r *http.Request) {
	out, err := h.appDetail(r, chi.URLParam(r, "name"))
	if err != nil {
		writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handlers) appDetail(r *http.Request, name string) (appDetailDTO, error) {
	list, err := apps.List(r.Context(), h.pool)
	if err != nil {
		return appDetailDTO{}, err
	}
	i := slices.IndexFunc(list, func(a apps.Installed) bool { return a.Name == name })
	if i < 0 {
		return appDetailDTO{}, notFound()
	}
	a := list[i]
	out := appDetailDTO{installedAppDTO: installedAppDTO{Name: a.Name, Version: a.Version, Description: a.Description, Author: a.Author,
		Definitions: a.Definitions, Local: a.Local, Permissions: a.Permissions, Dependencies: a.Dependencies, FirstParty: firstParty(a.Name), AlwaysInstalled: firstParty(a.Name) && apps.AlwaysInstalled(a.Name),
		InstalledBy: a.InstalledBy, InstalledAt: a.InstalledAt, UpdatedAt: a.UpdatedAt}, Definitions: []appDefinitionDTO{}}
	if out.Permissions == nil {
		out.Permissions = []string{}
	}
	if out.Dependencies == nil {
		out.Dependencies = []apps.Dependency{}
	}
	err = db.WithSystem(r.Context(), h.pool, func(tx pgx.Tx) error {
		defs, err := dbgen.New(tx).ListCurrentDefinitions(r.Context())
		for _, d := range defs {
			if d.AppName == name {
				out.Definitions = append(out.Definitions, appDefinitionDTO{Kind: d.Kind, Name: d.Name, Edited: d.Source != "default"})
			}
		}
		return err
	})
	return out, err
}

// manifestDTO is an app's manifest as the definition editor reads it.
type manifestDTO struct {
	Kind       string         `json:"kind"`
	App        string         `json:"app"`
	Name       string         `json:"name"`
	Label      string         `json:"label"`
	Definition *apps.Manifest `json:"definition"`
	YAML       string         `json:"yaml"`
	Path       string         `json:"path"`
	// Edited is never set: a manifest has no layers, and a change to it is the app's own.
	Edited  bool `json:"edited"`
	Shipped bool `json:"shipped"`
	// FirstParty manifests come with ServiceLater and are read here, never changed.
	FirstParty bool `json:"first_party"`
	// AlwaysInstalled: a first-party app installed at every start, which cannot be removed.
	AlwaysInstalled bool       `json:"always_installed"`
	UpdatedAt       *time.Time `json:"edited_at,omitempty"`
}

// storedApp is an installed app as it would be installed again: its own files, this instance's local files and its
// edit layer.
func (h *handlers) storedApp(r *http.Request, name string) (*apps.Bundle, error) {
	var b *apps.Bundle
	err := db.WithSystem(r.Context(), h.pool, func(tx pgx.Tx) error {
		var err error
		b, err = apps.StoredBundle(r.Context(), dbgen.New(tx), name)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := b.AttachInstanceLocal(apps.LocalRoot()); err != nil {
		return nil, err
	}
	return b, b.AttachStudio(r.Context(), h.pool)
}

// GET /apps/{name}/manifest (apps:manage): an app's app.yaml, as the form shows it and as its file.
func (h *handlers) getManifest(w http.ResponseWriter, r *http.Request) {
	out, err := h.manifestNow(r, chi.URLParam(r, "name"))
	if err != nil {
		writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handlers) manifestNow(r *http.Request, name string) (manifestDTO, error) {
	if !slices.ContainsFunc(h.apps.Apps(), func(a apps.Installed) bool { return a.Name == name }) {
		return manifestDTO{}, notFound()
	}
	b, err := h.storedApp(r, name)
	if err != nil {
		return manifestDTO{}, err
	}
	m, err := apps.ParseManifestYAML(b.Files["app.yaml"])
	if err != nil {
		return manifestDTO{}, err
	}
	data, err := apps.ManifestYAML(m)
	return manifestDTO{Kind: "app", App: name, Name: name, Label: name, Definition: m, YAML: string(data), Path: "app.yaml", Shipped: true,
		FirstParty: firstParty(name), AlwaysInstalled: firstParty(name) && apps.AlwaysInstalled(name)}, err
}

// manifestFrom is the app.yaml a save or check sends, for the app named name (it cannot be renamed).
func manifestFrom(name string, req definitionSaveRequest) ([]byte, error) {
	switch {
	case len(req.Definition) > 0 && req.YAML != "":
		return nil, invalid("send the manifest or its yaml, not both")
	case len(req.Definition) > 0:
		var m apps.Manifest
		if err := json.Unmarshal(req.Definition, &m); err != nil {
			return nil, invalid(err.Error())
		}
		if m.Name != name {
			return nil, invalid("an app cannot be renamed: make a new one")
		}
		m.APIVersion = apps.FormatVersion
		return apps.ManifestYAML(&m)
	case req.YAML == "":
		return nil, invalid("send the manifest or its yaml")
	}
	m, err := apps.ParseManifestYAML([]byte(req.YAML))
	if err != nil {
		return nil, problems("the manifest has problems", err)
	}
	if m.Name != name {
		return nil, invalid("an app cannot be renamed: make a new one")
	}
	return []byte(req.YAML), nil
}

// installManifest installs an app with app.yaml as data (dryRun: only plans it). New permissions are approved by
// someone who holds roles:manage, as an upload's are.
func (h *handlers) installManifest(r *http.Request, name string, data []byte, dryRun bool) (*apps.Compiled, *apps.Plan, error) {
	if firstParty(name) {
		return nil, nil, &apiError{http.StatusConflict, name + " comes with ServiceLater: its manifest changes by upgrading ServiceLater"}
	}
	b, err := h.storedApp(r, name)
	if err != nil {
		return nil, nil, err
	}
	b.Files["app.yaml"] = data
	c, err := b.Validate()
	if err != nil {
		return nil, nil, problems("the manifest has problems", err)
	}
	p, _ := auth.PrincipalFrom(r.Context())
	who, err := h.installer(r.Context(), p, false)
	if err != nil {
		return nil, nil, err
	}
	plan, err := apps.Install(r.Context(), h.pool, c, apps.InstallOptions{InstalledBy: who, DryRun: dryRun, ApprovePermissions: p.Can(authz.RolesManage)})
	return c, plan, err
}

// manifestCheckDTO is a manifest that would save, and what saving it does.
type manifestCheckDTO struct {
	OK         bool           `json:"ok"`
	Definition *apps.Manifest `json:"definition"`
	Plan       appPlanDTO     `json:"plan"`
}

// POST /apps/{name}/manifest/check (apps:manage) with {"definition"} or {"yaml"}: install the app with this app.yaml
// as a dry run, changing nothing. 200 with it and the plan (new permissions among it); 422 with every problem.
func (h *handlers) checkManifest(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	var req definitionSaveRequest
	if !decode(w, r, &req) {
		return
	}
	data, err := manifestFrom(name, req)
	if err != nil {
		writeAppError(w, err)
		return
	}
	c, plan, err := h.installManifest(r, name, data, true)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, manifestCheckDTO{OK: true, Definition: &c.Manifest, Plan: toAppPlan(plan)})
}

// PUT /apps/{name}/manifest (apps:manage) with {"definition"} or {"yaml"}: change an app's app.yaml and install it at
// once. New permissions need roles:manage too. Uploading a new version of the app later replaces it, as with any
// file of the app. 422 with every problem.
func (h *handlers) putManifest(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	var req definitionSaveRequest
	if !decode(w, r, &req) {
		return
	}
	data, err := manifestFrom(name, req)
	if err != nil {
		writeAppError(w, err)
		return
	}
	if _, _, err := h.installManifest(r, name, data, false); err != nil {
		writeAppError(w, err)
		return
	}
	h.applied(r)
	out, err := h.manifestNow(r, name)
	if err != nil {
		writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// POST /apps/manifest/convert (apps:manage) with {"name", "definition"}: the app.yaml the form's manifest makes,
// without checking it.
func (h *handlers) convertManifest(w http.ResponseWriter, r *http.Request) {
	var req definitionConvertRequest
	if !decode(w, r, &req) {
		return
	}
	var m apps.Manifest
	if err := json.Unmarshal(req.Definition, &m); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	m.APIVersion, m.Name = apps.FormatVersion, req.Name
	data, err := apps.ManifestYAML(&m)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"yaml": string(data)})
}

// GET /apps/{name}/download (apps:manage): the whole app as <name>-<version>.zip, with this instance's changes
// (local files in the app and edits made here) folded into default/, as `app pack` would write it: to install on
// another instance, or to keep in a repository. Bump its version first when it replaces an installed one.
func (h *handlers) downloadApp(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if !slices.ContainsFunc(h.apps.Apps(), func(a apps.Installed) bool { return a.Name == name }) {
		writeDBError(w, notFound())
		return
	}
	var b *apps.Bundle
	err := db.WithSystem(r.Context(), h.pool, func(tx pgx.Tx) error {
		var err error
		b, err = apps.StoredBundle(r.Context(), dbgen.New(tx), name)
		return err
	})
	if err == nil {
		err = b.AttachStudio(r.Context(), h.pool)
	}
	if err != nil {
		writeDBError(w, err)
		return
	}
	packaged, err := b.Packaged()
	var file string
	var data []byte
	if err == nil {
		file, data, err = apps.PackBundle(packaged)
	}
	var pr apps.Problems
	switch {
	case errors.As(err, &pr):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "the app does not package", "problems": strings.Split(err.Error(), "\n")})
		return
	case err != nil:
		writeError(w, http.StatusConflict, fmt.Sprintf("the app does not package: %v", err))
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}
