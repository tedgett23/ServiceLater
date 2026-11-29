package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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

// The rule editor: apps' rules read, checked, changed and reset over the API, into the app's studio layer like the
// workflow builder (docs/mcp.md §4). Rules are written as YAML, as in an app's rules/ folder.

// ruleSummaryDTO is one installed rule as a list shows it.
type ruleSummaryDTO struct {
	App        string `json:"app"`
	Name       string `json:"name"`
	RecordType string `json:"record_type"`
	// Timing is before, after or async.
	Timing string   `json:"timing"`
	On     []string `json:"on"`
	Order  int      `json:"order"`
	// When is the condition, empty when the rule always applies.
	When string `json:"when,omitempty"`
	// Edited says it was changed here (it has a studio layer).
	Edited bool `json:"edited"`
}

// ruleDefDTO is a rule for editing.
type ruleDefDTO struct {
	ruleSummaryDTO
	// Rule is the rule as installed, as structure: what the editor's form edits. Send it back changed to PUT as rule.
	Rule *apps.Rule `json:"rule"`
	// YAML is the rule as installed: every layer merged. Send it back changed to PUT as yaml.
	YAML string `json:"yaml"`
	// ShippedYAML is the rule as the layers below the studio layer make it (what the app ships, with local files);
	// empty for a rule made here.
	ShippedYAML string `json:"shipped_yaml,omitempty"`
	// Override is what the studio layer keeps for it, when it was edited here.
	Override string `json:"override,omitempty"`
	// Path is the file in the app that defines it (rules/notify-group.yaml).
	Path     string     `json:"path"`
	Layers   []string   `json:"layers"`
	Shipped  bool       `json:"shipped"`
	EditedAt *time.Time `json:"edited_at,omitempty"`
	EditedBy *string    `json:"edited_by,omitempty"`
	// AppPermissions are what the app may do: an async rule, or an after rule with run_as: app, acts as the app.
	AppPermissions []string `json:"app_permissions"`
}

// ruleSaveRequest is a rule, as YAML or as structure (one of the two).
type ruleSaveRequest struct {
	// YAML is the whole rule file. name may be left out (it is the URL's); kind, if given, must be rule.
	YAML string `json:"yaml"`
	// Rule is the rule as structure, as GET gives it (the editor's form); its name is the URL's.
	Rule *apps.Rule `json:"rule"`
}

// editableRule is a compiled rule as the editor shows it: without what the install worked out (the script files it
// loads, its fields' types).
func editableRule(r *apps.Rule) *apps.Rule {
	if r == nil {
		return nil
	}
	c := *r
	c.Modules, c.Fields = nil, nil
	return &c
}

func ruleSummary(app string, r *apps.Rule, edited bool) ruleSummaryDTO {
	on := r.On
	if on == nil {
		on = []string{}
	}
	return ruleSummaryDTO{App: app, Name: r.Name, RecordType: r.RecordType, Timing: r.Timing, On: on, Order: r.Order, When: r.When, Edited: edited}
}

// GET /rules?app= (workflows:read_all or rules:edit): every installed app's rules (or one app's), by app and name.
func (h *handlers) listRuleDefs(w http.ResponseWriter, r *http.Request) {
	only := r.URL.Query().Get("app")
	out := []ruleSummaryDTO{}
	err := db.WithSystem(r.Context(), h.pool, func(tx pgx.Tx) error {
		defs, err := dbgen.New(tx).ListCurrentDefinitions(r.Context())
		for _, d := range defs {
			if d.Kind != "rule" || (only != "" && d.AppName != only) {
				continue
			}
			var rule apps.Rule
			if err := json.Unmarshal(d.Body, &rule); err != nil {
				return err
			}
			out = append(out, ruleSummary(d.AppName, &rule, strings.Contains(d.Source, "studio")))
		}
		return err
	})
	if err != nil {
		writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// rule finds a rule among the compiled app's definitions.
func (s *studioApp) rule(name string) (apps.Definition, bool) {
	if s.compiled == nil {
		return apps.Definition{}, false
	}
	for _, d := range s.compiled.Definitions {
		if d.Kind == "rule" && d.Name == name {
			return d, true
		}
	}
	return apps.Definition{}, false
}

func (h *handlers) toRuleDef(ctx context.Context, s *studioApp, d apps.Definition) (ruleDefDTO, error) {
	app := s.compiled.Manifest.Name
	out := ruleDefDTO{ruleSummaryDTO: ruleSummary(app, d.Rule, slices.Contains(d.Layers, "studio")), Rule: editableRule(d.Rule), Path: d.Path, Layers: d.Layers,
		Shipped:        slices.ContainsFunc(d.Layers, func(l string) bool { return l != "studio" }),
		AppPermissions: append([]string{}, s.compiled.Manifest.Permissions...)}
	content, _, err := s.bundle.Effective(d.Path)
	if err != nil {
		return out, err
	}
	out.YAML = string(content)
	if below, ok, err := s.bundle.Below(d.Path); err != nil {
		return out, err
	} else if ok {
		out.ShippedYAML = string(below)
	}
	if out.Edited {
		err = db.WithSystem(ctx, h.pool, func(tx pgx.Tx) error {
			o, err := dbgen.New(tx).GetAppOverride(ctx, dbgen.GetAppOverrideParams{AppName: app, Path: d.Path})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			out.EditedAt, out.EditedBy, out.Override = &o.UpdatedAt.Time, textPtr(o.UpdatedByName), o.Content
			return err
		})
	}
	return out, err
}

// GET /rules/{app}/{name} (workflows:read_all or rules:edit): a rule as YAML, as installed and as the app ships it,
// with what was changed here.
func (h *handlers) getRuleDef(w http.ResponseWriter, r *http.Request) {
	app, name := chi.URLParam(r, "app"), chi.URLParam(r, "name")
	s, err := h.loadStudioApp(r.Context(), app)
	if err != nil {
		writeStudioError(w, err)
		return
	}
	d, ok := s.rule(name)
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	out, err := h.toRuleDef(r.Context(), s, d)
	if err != nil {
		writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ruleEdit is a rule edit worked out: where it goes and what the studio layer keeps (nil: nothing, the edit gives back
// what the app ships).
type ruleEdit struct {
	studio  *studioApp
	path    string
	content []byte
	current *apps.Rule
}

// planRuleEdit reads the app and the request and works out the studio file for the edit.
func (h *handlers) planRuleEdit(w http.ResponseWriter, r *http.Request) (*ruleEdit, bool) {
	app, name := chi.URLParam(r, "app"), chi.URLParam(r, "name")
	var req ruleSaveRequest
	if !decode(w, r, &req) {
		return nil, false
	}
	if !apps.ValidName(name) {
		writeError(w, http.StatusUnprocessableEntity, "a rule's name is lower case letters, digits and dashes, such as notify-group")
		return nil, false
	}
	text := []byte(req.YAML)
	switch {
	case req.Rule != nil && req.YAML != "":
		writeError(w, http.StatusUnprocessableEntity, "send the rule as yaml or as rule, not both")
		return nil, false
	case req.Rule != nil:
		r := *req.Rule
		r.Name = name
		var err error
		if text, err = apps.RuleYAML(&r); err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "the rule cannot be saved", "problems": []string{err.Error()}})
			return nil, false
		}
	}
	want, err := apps.RuleFileFor(name, text)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "the rule cannot be saved", "problems": []string{err.Error()}})
		return nil, false
	}
	s, err := h.loadStudioApp(r.Context(), app)
	if err != nil {
		writeStudioError(w, err)
		return nil, false
	}
	e := &ruleEdit{studio: s, path: "rules/" + name + ".yaml"}
	if d, ok := s.rule(name); ok {
		e.path, e.current = d.Path, d.Rule
	}
	base, below, err := s.bundle.Below(e.path)
	switch {
	case err != nil:
		writeDBError(w, err)
		return nil, false
	case below:
		e.content, err = apps.RuleOverride(base, want)
	default:
		e.content = want
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return nil, false
	}
	return e, true
}

// apply installs the app with the edit (or only checks it, dryRun), refusing a changed script to someone without
// scripts:edit. It gives the rule as compiled with the edit.
func (h *handlers) applyRuleEdit(r *http.Request, app, name string, e *ruleEdit, dryRun bool) (*apps.Compiled, error) {
	p, _ := auth.PrincipalFrom(r.Context())
	update := apps.StudioUpdate{App: app, Files: map[string][]byte{e.path: e.content}, UpdatedBy: nullUUID(&p.UserID), InstalledBy: "rule editor"}
	update.DryRun = true
	c, _, err := apps.UpdateStudio(r.Context(), h.pool, update)
	if err != nil {
		return nil, ruleProblems(err)
	}
	if !p.Can(authz.ScriptsEdit) && scriptsDiffer(e.current, compiledRule(c, name)) {
		return nil, forbidden("changing a script needs the scripts:edit permission as well as rules:edit")
	}
	if dryRun {
		return c, nil
	}
	update.DryRun = false
	c, _, err = apps.UpdateStudio(r.Context(), h.pool, update)
	if err != nil {
		return nil, ruleProblems(err)
	}
	return c, nil
}

func ruleProblems(err error) error {
	var pr apps.Problems
	if errors.As(err, &pr) {
		return problems("the rule cannot be saved", err)
	}
	return &problemsError{msg: "the rule cannot be saved", problems: []string{err.Error()}}
}

func compiledRule(c *apps.Compiled, name string) *apps.Rule {
	for _, d := range c.Definitions {
		if d.Kind == "rule" && d.Name == name {
			return d.Rule
		}
	}
	return nil
}

// scriptsDiffer reports whether a rule's script actions are not the same before and after an edit.
func scriptsDiffer(before, after *apps.Rule) bool {
	scripts := func(r *apps.Rule) []string {
		var out []string
		if r == nil {
			return out
		}
		for _, a := range r.Run {
			if a.Script != "" {
				out = append(out, a.Script)
			}
		}
		return out
	}
	return !slices.Equal(scripts(before), scripts(after))
}

// POST /rules/{app}/{name}/check (rules:edit) with {"yaml"} or {"rule"}: compile the app with the rule as written and
// change nothing. 200 with ok and the rule as structure when it would save; 422 with every problem when it would not.
func (h *handlers) checkRuleDef(w http.ResponseWriter, r *http.Request) {
	app, name := chi.URLParam(r, "app"), chi.URLParam(r, "name")
	e, ok := h.planRuleEdit(w, r)
	if !ok {
		return
	}
	c, err := h.applyRuleEdit(r, app, name, e, true)
	if err != nil {
		writeStudioError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ruleCheckDTO{OK: true, Rule: editableRule(compiledRule(c, name))})
}

// ruleCheckDTO is a rule that would save.
type ruleCheckDTO struct {
	OK bool `json:"ok"`
	// Rule is the rule as it would be installed, as structure (so YAML written by hand can be shown in the form).
	Rule *apps.Rule `json:"rule"`
}

// PUT /rules/{app}/{name} (rules:edit) with {"yaml"} or {"rule"}: save a rule into the app's studio layer (creating it if the app
// has none of that name) and reinstall the app with it at once. It is checked as an install checks it; every problem
// is listed (422 with problems) and nothing changes. Over a rule the app ships, only what differs is kept, so the
// app's later changes to the rest still arrive. A new or changed script action needs scripts:edit as well.
func (h *handlers) putRuleDef(w http.ResponseWriter, r *http.Request) {
	app, name := chi.URLParam(r, "app"), chi.URLParam(r, "name")
	e, ok := h.planRuleEdit(w, r)
	if !ok {
		return
	}
	if _, err := h.applyRuleEdit(r, app, name, e, false); err != nil {
		writeStudioError(w, err)
		return
	}
	out, _, err := h.ruleDefNow(r, app, name)
	if err != nil {
		writeStudioError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ruleDefNow reads a rule as just installed; ok is false when the app no longer has it.
func (h *handlers) ruleDefNow(r *http.Request, app, name string) (out ruleDefDTO, ok bool, err error) {
	s, err := h.loadStudioApp(r.Context(), app)
	if err != nil {
		return out, false, err
	}
	d, ok := s.rule(name)
	if !ok {
		return out, false, nil
	}
	out, err = h.toRuleDef(r.Context(), s, d)
	return out, true, err
}

// DELETE /rules/{app}/{name}/edits (rules:edit): undo the edits made here: a rule the app ships goes back to the app's
// version (200 with it); one made here is removed (204).
func (h *handlers) resetRuleDef(w http.ResponseWriter, r *http.Request) {
	app, name := chi.URLParam(r, "app"), chi.URLParam(r, "name")
	s, err := h.loadStudioApp(r.Context(), app)
	if err != nil {
		writeStudioError(w, err)
		return
	}
	d, ok := s.rule(name)
	if !ok || !slices.Contains(d.Layers, "studio") {
		writeError(w, http.StatusNotFound, fmt.Sprintf("%s has no edits made here", name))
		return
	}
	p, _ := auth.PrincipalFrom(r.Context())
	if _, _, err := apps.UpdateStudio(r.Context(), h.pool, apps.StudioUpdate{App: app, Files: map[string][]byte{d.Path: nil},
		UpdatedBy: nullUUID(&p.UserID), InstalledBy: "rule editor"}); err != nil {
		writeStudioError(w, ruleProblems(err))
		return
	}
	out, shipped, err := h.ruleDefNow(r, app, name)
	switch {
	case err != nil:
		writeStudioError(w, err)
	case !shipped:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

// ruleEditorDTO is what the rule editor offers for an app's rules.
type ruleEditorDTO struct {
	App string `json:"app"`
	// Rules are the app's rules.
	Rules []ruleSummaryDTO `json:"rules"`
	// RecordTypes are the types a rule may be for: task (every type) and each type in use.
	RecordTypes []string `json:"record_types"`
	// Actions are the kinds of action, with the timings each is allowed at.
	Actions []apps.RuleAction `json:"actions"`
	// Settable are the record's own fields set and record.update may set, with their type and, when only one record
	// type has the field, that type. A form's extra fields are set as fields.<name>.
	Settable []settableFieldDTO `json:"settable"`
	// Templates are the app's notification templates (notify names one).
	Templates []templateDTO `json:"templates"`
	// Workflows are the app's workflows (workflow.start names one).
	Workflows []string `json:"workflows"`
	// Recipients are who notify can name; mentioned only in a rule on comments. An =expression gives user ids.
	Recipients []string `json:"recipients"`
	// Linked are the links linked.update follows: from records of type from, to records of type type.
	Linked []linkedDTO `json:"linked"`
	// AppPermissions are what the app may do (async rules, and after rules with run_as: app, act as the app).
	AppPermissions []string `json:"app_permissions"`
}

type settableFieldDTO struct {
	Field string `json:"field"`
	Type  string `json:"type"`
	// Only is the one record type that has the field; empty when every type has it.
	Only   string   `json:"only,omitempty"`
	Values []string `json:"values,omitempty"`
}

type templateDTO struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

type linkedDTO struct {
	Name string `json:"name"`
	From string `json:"from"`
	Type string `json:"type"`
}

// GET /rules/{app} (workflows:read_all or rules:edit): an app's rules and what its rules can use: record types,
// actions by timing, settable fields, the app's templates and workflows, recipients and links.
func (h *handlers) getRuleEditor(w http.ResponseWriter, r *http.Request) {
	app := chi.URLParam(r, "app")
	s, err := h.loadStudioApp(r.Context(), app)
	if err != nil {
		writeStudioError(w, err)
		return
	}
	out := ruleEditorDTO{App: app, Rules: []ruleSummaryDTO{}, RecordTypes: append([]string{"task"}, h.apps.RecordTypes()...), Actions: apps.RuleActions,
		Settable: []settableFieldDTO{}, Templates: []templateDTO{}, Workflows: []string{}, Recipients: append(append([]string{}, apps.Recipients...), apps.RecipientMentioned),
		Linked: []linkedDTO{}, AppPermissions: append([]string{}, s.compiled.Manifest.Permissions...)}
	for _, d := range s.compiled.Definitions {
		switch {
		case d.Rule != nil:
			out.Rules = append(out.Rules, ruleSummary(app, d.Rule, slices.Contains(d.Layers, "studio")))
		case d.Notification != nil:
			out.Templates = append(out.Templates, templateDTO{Name: d.Notification.Name, Title: d.Notification.Title})
		case d.Workflow != nil:
			out.Workflows = append(out.Workflows, d.Workflow.Name)
		}
	}
	for _, f := range slices.Sorted(maps.Keys(apps.SettableFields)) {
		out.Settable = append(out.Settable, settableFieldDTO{Field: f, Type: apps.SettableFields[f], Only: apps.FieldOwners[f], Values: apps.FieldValues[f]})
	}
	for _, n := range slices.Sorted(maps.Keys(apps.LinkedRecords)) {
		l := apps.LinkedRecords[n]
		out.Linked = append(out.Linked, linkedDTO{Name: n, From: l.From, Type: l.Type})
	}
	slices.SortFunc(out.Rules, func(a, b ruleSummaryDTO) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(out.Templates, func(a, b templateDTO) int { return strings.Compare(a.Name, b.Name) })
	slices.Sort(out.Workflows)
	writeJSON(w, http.StatusOK, out)
}

// ruleConvertRequest is a rule to write the other way: as structure, or as YAML.
type ruleConvertRequest struct {
	Rule *apps.Rule `json:"rule"`
	YAML string     `json:"yaml"`
}

// POST /rules/convert (workflows:read_all or rules:edit) with {"rule"} or {"yaml"}: the same rule the other way, for
// the editor's YAML and Form tabs. Nothing is checked or compiled: a rule that does not compile still converts; YAML
// that is not a rule file's shape is 422.
func (h *handlers) convertRule(w http.ResponseWriter, r *http.Request) {
	var req ruleConvertRequest
	if !decode(w, r, &req) {
		return
	}
	switch {
	case req.Rule != nil && req.YAML != "":
		writeError(w, http.StatusUnprocessableEntity, "send rule or yaml, not both")
	case req.Rule != nil:
		data, err := apps.RuleYAML(req.Rule)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ruleConvertRequest{YAML: string(data)})
	default:
		rule, err := apps.ParseRuleYAML([]byte(req.YAML))
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, ruleConvertRequest{Rule: rule})
	}
}
