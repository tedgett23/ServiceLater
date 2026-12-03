package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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

// The definition editor (docs/apps-platform.md §4.7): one way to read, check, save and undo any definition kind
// listed in defKinds, in its app's studio layer, as the workflow, form, catalog and rule editors do for theirs. A kind
// says only its folder, who may read and change it, and its label; turning the editor's form into the file an app
// ships is apps.DecodeDefinition and apps.DefinitionYAML. Saving keeps only what differs from the app's own file
// (apps.OverrideFor), installs at once, and refuses with every problem.

// defKind is one kind of definition the definition editor edits (one of apps.EditableKinds).
type defKind struct {
	// Folder is where an app keeps them (lifecycles), and so where a new one is written.
	Folder string
	// Edit is the permission to change one; Read, of which one also lets you look.
	Edit string
	Read []string
	// Label is one's name as people read it.
	Label func(d *apps.Definition) string
	// Options are what its form offers that only the server knows (a template's placeholders), or nil.
	Options any
}

// definitionOptions are what each kind's form offers that only the server knows.
type notificationOptions struct {
	// Placeholders a template's title and body may use, as {{name}}.
	Placeholders []string `json:"placeholders"`
	// Channels a template may list (in_app is always one).
	Channels []string `json:"channels"`
}

type slaOptions struct {
	// Actions a warning or the breach may run.
	Actions []string `json:"actions"`
	// The conditions an SLA has when its file leaves them out.
	DefaultStart string `json:"default_start"`
	DefaultPause string `json:"default_pause"`
	DefaultStop  string `json:"default_stop"`
}

var defKinds = map[string]defKind{
	"lifecycle": {Folder: "lifecycles", Edit: authz.WorkflowsEdit, Read: []string{authz.WorkflowsReadAll},
		Label: func(d *apps.Definition) string { return d.Name }},
	"role": {Folder: "roles", Edit: authz.RolesManage, Read: []string{authz.UsersManage, authz.GroupsManage},
		Label: func(d *apps.Definition) string { return d.Role.Label }},
	"notification": {Folder: "notifications", Edit: authz.RulesEdit, Read: []string{authz.WorkflowsReadAll},
		Label:   func(d *apps.Definition) string { return d.Name },
		Options: notificationOptions{Placeholders: apps.Placeholders, Channels: apps.Channels}},
	"record_type": {Folder: "types", Edit: authz.AppsManage, Read: []string{authz.FormsManage},
		Label: func(d *apps.Definition) string { return d.RecordType.Label }},
	"relationship": {Folder: "relationships", Edit: authz.CMDBManage, Read: []string{authz.CMDBRead},
		Label: func(d *apps.Definition) string { return d.Relationship.Label }},
	"class": {Folder: "classes", Edit: authz.CMDBManage, Read: []string{authz.CMDBRead},
		Label: func(d *apps.Definition) string { return d.Class.Label }},
	"fields": {Folder: "fields", Edit: authz.FormsManage,
		Label: func(d *apps.Definition) string { return d.FieldSet.Section }},
	"table": {Folder: "tables", Edit: authz.AppsManage,
		Label: func(d *apps.Definition) string { return d.Table.Plural }},
	"person_fields": {Folder: "people", Edit: authz.AppsManage,
		Label: func(d *apps.Definition) string { return d.PersonFields.Section }},
	"organization_fields": {Folder: "organizations", Edit: authz.AppsManage,
		Label: func(d *apps.Definition) string { return d.PersonFields.Section }},
	"sla": {Folder: "slas", Edit: authz.SLAsManage, Read: []string{authz.ReportsRead},
		Label: func(d *apps.Definition) string { return d.SLA.Label },
		Options: slaOptions{Actions: apps.SLAActions, DefaultStart: apps.DefaultSLAStart, DefaultPause: apps.DefaultSLAPause,
			DefaultStop: apps.DefaultSLAStop}},
}

// definitionFile is the file the editor's form (JSON) makes for the definition kind/name.
func definitionFile(kind, name string, form []byte) ([]byte, error) {
	d, err := apps.DecodeDefinition(kind, name, form)
	if err != nil {
		return nil, err
	}
	return apps.DefinitionYAML(d)
}

// definitionDTO is a definition as the editor reads it.
type definitionDTO struct {
	Kind  string `json:"kind"`
	App   string `json:"app"`
	Name  string `json:"name"`
	Label string `json:"label"`
	// Definition is its structured form, as the editor's form shows it and PUT takes it.
	Definition any `json:"definition"`
	// YAML is the whole definition as a file; Override, when it was edited here, only what the edit changes (what
	// export-local writes for the app's local/ folder).
	YAML     string `json:"yaml"`
	Override string `json:"override,omitempty"`
	Path     string `json:"path"`
	// Edited says it was changed here; Shipped that an app's own file (default/ or local/) defines it, so undoing the
	// edits goes back to that rather than removing it.
	Edited   bool       `json:"edited"`
	Shipped  bool       `json:"shipped"`
	EditedAt *time.Time `json:"edited_at,omitempty"`
	EditedBy *string    `json:"edited_by,omitempty"`
	// Options are what the kind's form offers that only the server knows (a template's placeholders).
	Options any `json:"options,omitempty"`
}

// definitionSummaryDTO is a definition as the list shows it.
type definitionSummaryDTO struct {
	App     string `json:"app"`
	Name    string `json:"name"`
	Label   string `json:"label"`
	Edited  bool   `json:"edited"`
	Shipped bool   `json:"shipped"`
}

// definitionListDTO is every definition of a kind.
type definitionListDTO struct {
	Items []definitionSummaryDTO `json:"items"`
	// Apps are the installed apps, which a new one can go in.
	Apps []string `json:"apps"`
	// Options are what the kind's form offers that only the server knows.
	Options any `json:"options,omitempty"`
}

// definitionSaveRequest is a definition as the editor sends it: its structured form, or its whole file.
type definitionSaveRequest struct {
	Definition json.RawMessage `json:"definition"`
	YAML       string          `json:"yaml"`
}

// kindFor is the kind a request names, if the caller may look at it (edit: change it).
func kindFor(r *http.Request, edit bool) (string, defKind, error) {
	name := chi.URLParam(r, "kind")
	k, ok := defKinds[name]
	if !ok {
		return "", k, notFound()
	}
	p, _ := auth.PrincipalFrom(r.Context())
	if p.Can(k.Edit) || (!edit && slices.ContainsFunc(k.Read, p.Can)) {
		return name, k, nil
	}
	return "", k, forbidden(fmt.Sprintf("this needs the %s permission", strings.Join(append([]string{k.Edit}, k.Read...), " or ")))
}

// GET /definitions/{kind} (the kind's permission): every definition of a kind the installed apps have, with whether
// it was edited here, and the apps a new one can go in.
func (h *handlers) listDefinitions(w http.ResponseWriter, r *http.Request) {
	kind, k, err := kindFor(r, false)
	if err != nil {
		writeDBError(w, err)
		return
	}
	out := []definitionSummaryDTO{}
	err = db.WithSystem(r.Context(), h.pool, func(tx pgx.Tx) error {
		defs, err := dbgen.New(tx).ListCurrentDefinitions(r.Context())
		for _, row := range defs {
			if row.Kind != kind {
				continue
			}
			d, err := apps.DecodeDefinition(row.Kind, row.Name, row.Body)
			if err != nil {
				continue
			}
			layers := strings.Split(row.Source, "+")
			out = append(out, definitionSummaryDTO{App: row.AppName, Name: row.Name, Label: k.Label(d), Edited: slices.Contains(layers, "studio"),
				Shipped: slices.ContainsFunc(layers, func(l string) bool { return l != "studio" })})
		}
		return err
	})
	if err != nil {
		writeDBError(w, err)
		return
	}
	installed := []string{}
	for _, a := range h.apps.Apps() {
		installed = append(installed, a.Name)
	}
	slices.Sort(installed)
	writeJSON(w, http.StatusOK, definitionListDTO{Items: out, Apps: installed, Options: k.Options})
}

// GET /definitions/{kind}/{app}/{name} (the kind's permission): one definition, as the editor's form shows it and as
// its file, with whether and by whom it was edited here.
func (h *handlers) getDefinition(w http.ResponseWriter, r *http.Request) {
	kind, k, err := kindFor(r, false)
	if err != nil {
		writeDBError(w, err)
		return
	}
	out, err := h.definitionNow(r, kind, k, chi.URLParam(r, "app"), chi.URLParam(r, "name"))
	if err != nil {
		writeStudioError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// definitionNow reads a definition as its app now has it (404 when it has none).
func (h *handlers) definitionNow(r *http.Request, kind string, k defKind, app, name string) (definitionDTO, error) {
	s, err := h.loadStudioApp(r.Context(), app)
	if err != nil {
		return definitionDTO{}, err
	}
	d, ok := s.definitionOf(kind, name)
	if !ok {
		return definitionDTO{}, notFound()
	}
	out := definitionDTO{Kind: kind, App: app, Name: name, Label: k.Label(&d), Definition: d.Value(), Path: d.Path, Options: k.Options,
		Edited:  slices.Contains(d.Layers, "studio"),
		Shipped: slices.ContainsFunc(d.Layers, func(l string) bool { return l != "studio" })}
	data, err := apps.DefinitionYAML(&d)
	if err != nil {
		return out, err
	}
	out.YAML = string(data)
	if out.Edited {
		err = db.WithSystem(r.Context(), h.pool, func(tx pgx.Tx) error {
			o, err := dbgen.New(tx).GetAppOverride(r.Context(), dbgen.GetAppOverrideParams{AppName: app, Path: d.Path})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			out.EditedAt, out.EditedBy, out.Override = &o.UpdatedAt.Time, textPtr(o.UpdatedByName), o.Content
			return err
		})
	}
	return out, err
}

// saveDefinition installs the app with a definition as sent (dryRun: only checks it), keeping in the studio layer
// only what differs from the app's own file. It answers the definition as compiled with the change.
func (h *handlers) saveDefinition(w http.ResponseWriter, r *http.Request, dryRun bool) (any, bool) {
	kind, k, err := kindFor(r, true)
	if err != nil {
		writeDBError(w, err)
		return nil, false
	}
	app, name := chi.URLParam(r, "app"), chi.URLParam(r, "name")
	var req definitionSaveRequest
	if !decode(w, r, &req) {
		return nil, false
	}
	want := []byte(req.YAML)
	switch {
	case len(req.Definition) > 0 && req.YAML != "":
		writeError(w, http.StatusUnprocessableEntity, "send the definition or its yaml, not both")
		return nil, false
	case len(req.Definition) > 0:
		if want, err = definitionFile(kind, name, req.Definition); err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "it cannot be saved", "problems": []string{err.Error()}})
			return nil, false
		}
	case req.YAML == "":
		writeError(w, http.StatusUnprocessableEntity, "send the definition or its yaml")
		return nil, false
	}
	c, err := h.storeDefinition(r, kind, k, app, name, want, dryRun)
	if err != nil {
		writeStudioError(w, err)
		return nil, false
	}
	for _, d := range c.Definitions {
		if d.Kind == kind && d.Name == name {
			return d.Value(), true
		}
	}
	return nil, true
}

// storeDefinition installs app with the definition kind/name as the file want (dryRun: only checks it), keeping in
// the studio layer only what differs from the app's own file, and nothing when nothing does.
func (h *handlers) storeDefinition(r *http.Request, kind string, k defKind, app, name string, want []byte, dryRun bool) (*apps.Compiled, error) {
	s, err := h.loadStudioApp(r.Context(), app)
	if err != nil {
		return nil, err
	}
	path := k.Folder + "/" + name + ".yaml"
	if d, ok := s.definitionOf(kind, name); ok {
		path = d.Path
	}
	content := want
	base, below, err := s.bundle.Below(path)
	switch {
	case err != nil:
	case below && apps.SameDefinition(kind, path, base, want):
		content = nil // what the app ships: no edit to keep
	case below:
		content, err = apps.OverrideFor(base, want)
	}
	if err != nil {
		return nil, &problemsError{msg: "it cannot be saved", problems: []string{err.Error()}}
	}
	p, _ := auth.PrincipalFrom(r.Context())
	c, _, err := apps.UpdateStudio(r.Context(), h.pool, apps.StudioUpdate{App: app, Files: map[string][]byte{path: content},
		UpdatedBy: nullUUID(&p.UserID), InstalledBy: "definition editor", DryRun: dryRun})
	if err != nil {
		return nil, problems("it cannot be saved", err)
	}
	if !dryRun {
		h.applied(r)
	}
	return c, nil
}

// undoDefinition takes the edits made here to a definition out of its app's studio layer and reinstalls the app.
func (h *handlers) undoDefinition(r *http.Request, kind, app, name string) error {
	s, err := h.loadStudioApp(r.Context(), app)
	if err != nil {
		return err
	}
	d, ok := s.definitionOf(kind, name)
	if !ok || !slices.Contains(d.Layers, "studio") {
		return &apiError{http.StatusNotFound, fmt.Sprintf("%s has no edits made here", name)}
	}
	if _, err := h.installStudio(r, app, d.Path, nil, "the edits cannot be undone"); err != nil {
		return err
	}
	h.applied(r)
	return nil
}

// applied makes a saved change count at once on this server (others reload on the install's NOTIFY): the
// permission cache, and the registry the API reads definitions from.
func (h *handlers) applied(r *http.Request) {
	h.perms.Forget()
	if err := h.apps.Load(r.Context()); err != nil {
		slog.Error("reloading apps after an edit", "err", err)
	}
}

// definitionCheckDTO is a definition that would save, as the form shows it (so YAML written by hand can be shown).
type definitionCheckDTO struct {
	OK         bool `json:"ok"`
	Definition any  `json:"definition"`
}

// POST /definitions/{kind}/{app}/{name}/check (the kind's edit permission) with {"definition"} or {"yaml"}: compile
// the app with the definition as written and change nothing. 200 with it as the form shows it when it would save;
// 422 with every problem.
func (h *handlers) checkDefinition(w http.ResponseWriter, r *http.Request) {
	def, ok := h.saveDefinition(w, r, true)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, definitionCheckDTO{OK: true, Definition: def})
}

// definitionConvertRequest is a definition as the form has it, to be written as its file.
type definitionConvertRequest struct {
	Name       string          `json:"name"`
	Definition json.RawMessage `json:"definition"`
}

// POST /definitions/{kind}/convert (the kind's edit permission) with {"name", "definition"}: the file the form's
// definition makes, without checking it (the YAML tab shows it; saving checks it).
func (h *handlers) convertDefinition(w http.ResponseWriter, r *http.Request) {
	kind, _, err := kindFor(r, true)
	if err != nil {
		writeDBError(w, err)
		return
	}
	var req definitionConvertRequest
	if !decode(w, r, &req) {
		return
	}
	data, err := definitionFile(kind, req.Name, req.Definition)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"yaml": string(data)})
}

// PUT /definitions/{kind}/{app}/{name} (the kind's edit permission) with {"definition"} or {"yaml"}: save a
// definition into its app's studio layer (a new one when the app has none of that name) and install the app with it
// at once. Every problem is listed (422) and nothing changes. Over one the app ships, only what differs is kept, so the
// app's later changes to the rest still arrive.
func (h *handlers) putDefinition(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.saveDefinition(w, r, false); !ok {
		return
	}
	kind, k, _ := kindFor(r, true)
	out, err := h.definitionNow(r, kind, k, chi.URLParam(r, "app"), chi.URLParam(r, "name"))
	if err != nil {
		writeStudioError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// DELETE /definitions/{kind}/{app}/{name}/edits (the kind's edit permission): undo the edits made here: one the app
// ships goes back to its version (200 with it); one made here is removed (204).
func (h *handlers) resetDefinition(w http.ResponseWriter, r *http.Request) {
	kind, k, err := kindFor(r, true)
	if err != nil {
		writeDBError(w, err)
		return
	}
	app, name := chi.URLParam(r, "app"), chi.URLParam(r, "name")
	if err := h.undoDefinition(r, kind, app, name); err != nil {
		writeStudioError(w, err)
		return
	}
	out, err := h.definitionNow(r, kind, k, app, name)
	var ae *apiError
	if errors.As(err, &ae) && ae.code == http.StatusNotFound {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		writeStudioError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// For the MCP tools that wrap the editor: who may see and change some kind, the kinds as text, and their arguments
// (each request is still checked against its own kind).
var (
	definitionReaders, definitionEditors = definitionPermissions()
	definitionKindsText                  = strings.Join(apps.EditableKinds, ", ")
	definitionKindArg                    = map[string]any{"type": "string", "enum": apps.EditableKinds, "description": "The kind of definition."}
)

const definitionNameArg = "Its name; for a lifecycle or added fields, the record type it is for."

func definitionPermissions() (read, edit []string) {
	for _, kind := range apps.EditableKinds {
		k := defKinds[kind]
		for _, p := range append([]string{k.Edit}, k.Read...) {
			if !slices.Contains(read, p) {
				read = append(read, p)
			}
		}
		if !slices.Contains(edit, k.Edit) {
			edit = append(edit, k.Edit)
		}
	}
	return read, edit
}
