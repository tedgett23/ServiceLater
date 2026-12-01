package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/expr"
)

// An app's rules, workflows, lifecycles and SLAs may read and set the extra fields of a form another app provides
// (incident-management's category, from an import app). Compiling needs no database, so those fields are typed
// expr.FieldAny there and listed in Compiled.Deferred; the install, which has the forms installed, compiles the app
// again with their real types (resolveDeferred), so what is stored compiles the same way on every load. An app whose
// form changes, or that is uninstalled, may not take away or retype a field another app's definitions use
// (checkDependents). The using app need not depend on the providing one: apps that only filtered on such fields did
// not have to before.

// fieldUses is the record type a definition is for and the extra fields its expressions use, with their types.
func fieldUses(d Definition) (string, expr.FieldTypes) {
	switch {
	case d.Rule != nil:
		return d.Rule.RecordType, d.Rule.Fields
	case d.Workflow != nil:
		return d.Workflow.RecordType, d.Workflow.Fields
	case d.Lifecycle != nil:
		return d.Lifecycle.RecordType, d.Lifecycle.Fields
	case d.SLA != nil:
		return d.SLA.RecordType, d.SLA.Fields
	}
	return "", nil
}

func deferredFields(defs []Definition) map[string][]string {
	var out map[string][]string
	for _, d := range defs {
		t, fields := fieldUses(d)
		for name, kind := range fields {
			if kind != expr.FieldAny {
				continue
			}
			if out == nil {
				out = map[string][]string{}
			}
			if !slices.Contains(out[t], name) {
				out[t] = append(out[t], name)
			}
		}
	}
	for t := range out {
		slices.Sort(out[t])
	}
	return out
}

// installedForms are the forms of these record types as records are checked against them now, apart from what app
// contributes: the type's form (or the built-in one) with other apps' added fields. Each field remembers the app
// that provides it (by: field name -> app).
func installedForms(ctx context.Context, q *dbgen.Queries, app string, types []string) (map[string]*Form, map[string]map[string]string, error) {
	defs, err := q.ListCurrentDefinitions(ctx)
	if err != nil {
		return nil, nil, err
	}
	forms := map[string]*Form{}
	by := map[string]map[string]string{}
	sets := map[string][]*FieldSet{}
	var items []*FieldSet // catalog items' questions, for requests
	for _, t := range types {
		forms[t] = FormFor(t)
		by[t] = map[string]string{}
	}
	for _, d := range defs {
		if d.Kind == "catalog_item" {
			if forms["request"] == nil || d.AppName == app {
				continue
			}
		} else if d.AppName == app || forms[d.Name] == nil {
			continue
		}
		switch d.Kind {
		case "form":
			f := &Form{}
			if err := json.Unmarshal(d.Body, f); err != nil {
				return nil, nil, fmt.Errorf("reading %s's %s form: %w", d.AppName, d.Name, err)
			}
			f.App = d.AppName
			f.compile()
			forms[d.Name] = f
			for _, fd := range f.Fields {
				if !fd.core {
					by[d.Name][fd.Name] = d.AppName
				}
			}
		case "catalog_item":
			// A request's fields are its item's questions too: other apps' rules on requests read them.
			var it CatalogItem
			if err := json.Unmarshal(d.Body, &it); err != nil {
				return nil, nil, fmt.Errorf("reading %s's catalog item %s: %w", d.AppName, d.Name, err)
			}
			if it.Form == nil || forms["request"] == nil {
				continue
			}
			it.Form.index()
			qs := &FieldSet{RecordType: "request", Section: it.Label, App: d.AppName}
			for _, fd := range it.Form.Fields {
				if fd.core || by["request"][fd.Name] != "" {
					continue
				}
				qs.Fields = append(qs.Fields, fd)
				by["request"][fd.Name] = d.AppName
			}
			if len(qs.Fields) > 0 {
				items = append(items, qs)
			}
		case "fields":
			fs := &FieldSet{}
			if err := json.Unmarshal(d.Body, fs); err != nil {
				return nil, nil, fmt.Errorf("reading the fields %s adds to %s: %w", d.AppName, d.Name, err)
			}
			fs.App = d.AppName
			sets[d.Name] = append(sets[d.Name], fs)
			for _, fd := range fs.Fields {
				by[d.Name][fd.Name] = d.AppName
			}
		}
	}
	if len(items) > 0 {
		sets["request"] = append(sets["request"], items...)
	}
	for t, list := range sets {
		sortFieldSets(list)
		app := forms[t].App
		forms[t] = WithFieldSets(forms[t], list)
		forms[t].App = app
	}
	return forms, by, nil
}

// resolveDeferred compiles the app again against the forms installed, when it uses fields of other apps' forms, so
// they get their real types; it refuses a field no installed form has. c is updated in place.
func resolveDeferred(ctx context.Context, q *dbgen.Queries, c *Compiled) ([]string, error) {
	if len(c.Deferred) == 0 {
		return nil, nil
	}
	if c.src == nil {
		return nil, errors.New("this app uses fields of other apps' forms and must be installed from its files")
	}
	types := slices.Sorted(maps.Keys(c.Deferred))
	forms, by, err := installedForms(ctx, q, c.Manifest.Name, types)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, t := range types {
		for _, name := range c.Deferred[t] {
			if _, ok := by[t][name]; !ok {
				// Compiling again reports where an expression uses it, as an undefined field; say what is missing too.
				problems = append(problems, fmt.Sprintf("%s records have no field %s: no installed app's form has it", t, name))
			}
		}
	}
	b := *c.src
	b.installed = forms
	again, err := b.Compile()
	if err != nil {
		var p Problems
		if !errors.As(err, &p) {
			return nil, err
		}
		for _, e := range p {
			problems = append(problems, strings.TrimPrefix(e.File+": "+e.Message, ": "))
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return slices.Compact(problems), nil
	}
	if len(again.Deferred) > 0 {
		return nil, fmt.Errorf("fields still unresolved after compiling against the installed forms: %v", again.Deferred)
	}
	studio := c.studio
	*c = *again
	c.studio = studio
	return nil, nil
}

// checkDependents refuses a change to the forms of record types (this app's forms and added fields, as compiled)
// that would take away or change the type of a field another installed app's definitions use.
func checkDependents(ctx context.Context, q *dbgen.Queries, c *Compiled) ([]string, error) {
	touched := map[string]bool{}
	for _, d := range c.Definitions {
		switch {
		case d.Form != nil:
			touched[d.Form.RecordType] = true
		case d.FieldSet != nil:
			touched[d.FieldSet.RecordType] = true
		}
	}
	defs, err := q.ListCurrentDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	// What this app provides now, and provided before (a type it no longer has a form or fields for is touched too).
	for _, d := range defs {
		if d.AppName == c.Manifest.Name && (d.Kind == "form" || d.Kind == "fields") {
			touched[d.Name] = true
		}
	}
	if len(touched) == 0 {
		return nil, nil
	}
	types := slices.Sorted(maps.Keys(touched))
	// The forms as they will be: other apps' as installed, laid over with this app's new form and fields.
	others, _, err := installedForms(ctx, q, c.Manifest.Name, types)
	if err != nil {
		return nil, err
	}
	own := formSet{}
	for _, d := range c.Definitions {
		if d.Form != nil {
			own[d.Form.RecordType] = d.Form
		}
	}
	after := map[string]*Form{}
	for _, t := range types {
		base := others[t]
		if f := own[t]; f != nil {
			// This app's form replaces the type's; other apps' added fields stay on it.
			base = f
			for _, fd := range others[t].Fields {
				if _, mine := f.Extra(fd.Name); !mine && !fd.core {
					if _, onBuiltin := FormFor(t).Extra(fd.Name); !onBuiltin {
						base = WithFieldSets(base, []*FieldSet{{RecordType: t, Section: "-", Fields: []FormField{fd}}})
					}
				}
			}
		}
		var mine []*FieldSet
		for _, d := range c.Definitions {
			if d.FieldSet != nil && d.FieldSet.RecordType == t {
				mine = append(mine, d.FieldSet)
			}
		}
		after[t] = WithFieldSets(base, mine)
	}
	var problems []string
	for _, d := range defs {
		if d.AppName == c.Manifest.Name {
			continue
		}
		var use struct {
			RecordType string          `json:"record_type"`
			Fields     expr.FieldTypes `json:"fields"`
		}
		switch d.Kind {
		case "rule", "workflow", "lifecycle", "sla":
		default:
			continue
		}
		if err := json.Unmarshal(d.Body, &use); err != nil {
			return nil, fmt.Errorf("reading %s's %s %s: %w", d.AppName, d.Kind, d.Name, err)
		}
		f := after[use.RecordType]
		if f == nil {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(use.Fields)) {
			if providesField(defs, d.AppName, use.RecordType, name) {
				continue // the app's own form or added fields: not this install's to break
			}
			fd, ok := f.Extra(name)
			switch {
			case !ok:
				problems = append(problems, fmt.Sprintf("%s's %s %s uses fields.%s on %s records, which this would take away", d.AppName, d.Kind, d.Name, name, use.RecordType))
			case exprKind(fd.Type) != use.Fields[name]:
				problems = append(problems, fmt.Sprintf("%s's %s %s uses fields.%s on %s records as %s, which this would make %s", d.AppName, d.Kind, d.Name, name, use.RecordType, use.Fields[name], exprKind(fd.Type)))
			}
		}
	}
	return problems, nil
}

// providesField reports whether app's own installed form or added fields for the type have the field.
func providesField(defs []dbgen.AppDefinition, app, recordType, name string) bool {
	for _, d := range defs {
		if d.AppName != app {
			continue
		}
		type named struct {
			Name string `json:"name"`
		}
		has := func(fields []named) bool {
			return slices.ContainsFunc(fields, func(f named) bool { return f.Name == name })
		}
		switch {
		case (d.Kind == "form" || d.Kind == "fields") && d.Name == recordType:
			var body struct {
				Fields []named `json:"fields"`
			}
			if json.Unmarshal(d.Body, &body) == nil && has(body.Fields) {
				return true
			}
		case d.Kind == "catalog_item" && recordType == "request":
			var body struct {
				Form struct {
					Fields []named `json:"fields"`
				} `json:"form"`
			}
			if json.Unmarshal(d.Body, &body) == nil && has(body.Form.Fields) {
				return true
			}
		}
	}
	return false
}
