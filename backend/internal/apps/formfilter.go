package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/expr"
)

// FormFieldFilter is a filter on an extra field (fields.<name>) somewhere in an app: a query step's or schedule's
// find, or a rule's or guard's lookups. Whether the record type's form has the field, and whether the operator and
// value suit its type, is checked against the app's own form while it compiles; a type whose form another app
// provides (an incident's, for an import app) is checked at install, against the form installed (checkFormFields).
type FormFieldFilter struct {
	Type  string // the record type filtered
	Field string // fields.<name>
	Op    string
	// Literal is the value written, when it is not an =expression.
	Literal any
	At      string // where it is, for a problem: "workflow import, step existing"
}

// formFieldFilters lists every filter on an extra field in defs.
func formFieldFilters(defs []Definition) []FormFieldFilter {
	var out []FormFieldFilter
	add := func(at string, l *Lookup) {
		if l == nil {
			return
		}
		for _, f := range l.filters {
			if formFieldKind(l.Count, f.field) == "" {
				continue
			}
			ff := FormFieldFilter{Type: l.Count, Field: f.field, Op: f.op, At: at}
			if f.value != nil && f.value.Expr == "" {
				ff.Literal = f.value.Literal
			}
			out = append(out, ff)
		}
	}
	for _, d := range defs {
		switch {
		case d.Rule != nil:
			for _, name := range sortedKeys(d.Rule.Lookups) {
				add(fmt.Sprintf("rule %s, lookups.%s", d.Rule.Name, name), d.Rule.Lookups[name])
			}
		case d.Lifecycle != nil:
			for _, t := range d.Lifecycle.Transitions {
				for _, name := range sortedKeys(t.Lookups) {
					add(fmt.Sprintf("lifecycle %s, %s to %s, lookups.%s", d.Lifecycle.RecordType, t.From, t.To, name), t.Lookups[name])
				}
			}
		case d.Workflow != nil:
			if s := d.Workflow.Schedule; s != nil && s.ForEach != nil {
				add(fmt.Sprintf("workflow %s, schedule: for_each", d.Workflow.Name), s.ForEach.lookup)
			}
			for _, st := range d.Workflow.Steps {
				if st.Find != nil {
					add(fmt.Sprintf("workflow %s, step %s: find", d.Workflow.Name, st.ID), st.Find.lookup)
				}
			}
		}
	}
	return out
}

// checkFormFieldFilters checks the filters on extra fields of the app's own forms and returns the rest, whose forms
// another app provides, for the install to check.
func checkFormFieldFilters(defs []Definition, forms formSet, p *Problems) []FormFieldFilter {
	var foreign []FormFieldFilter
	for _, ff := range formFieldFilters(defs) {
		form, own := forms[ff.Type]
		// A field the app only adds to another app's type is checked here; any other is on the installed form.
		if !own || (form.partial && !form.hasExtra(strings.TrimPrefix(ff.Field, "fields."))) {
			foreign = append(foreign, ff)
			continue
		}
		if msg := ff.check(form); msg != "" {
			p.add(ff.At, "%s", msg)
		}
	}
	return foreign
}

// check says what is wrong with the filter against the record type's form (nil: the type has none), or "".
func (ff FormFieldFilter) check(form *Form) string {
	name := strings.TrimPrefix(ff.Field, formFieldPrefix)
	at := fmt.Sprintf("where.%s.%s", ff.Field, ff.Op)
	if form == nil {
		return fmt.Sprintf("%s: %s records have no form, so no extra field %q", at, ff.Type, name)
	}
	var fd *FormField
	for i := range form.Fields {
		if form.Fields[i].Name == name && form.Fields[i].Type != "" {
			fd = &form.Fields[i]
		}
	}
	if fd == nil {
		return fmt.Sprintf("%s: the %s form (from %s) has no field %q", at, ff.Type, formOwner(form), name)
	}
	kind := exprKind(fd.Type)
	var ops []string
	switch kind {
	case expr.FieldText:
		ops = []string{"eq", "ne", "in"}
	case expr.FieldNumber:
		ops = LookupOps
	case expr.FieldTime:
		ops = []string{"eq", "ne", "lt", "lte", "gt", "gte"}
	default:
		return fmt.Sprintf("%s: %s is a yes/no field, which cannot be filtered by", at, name)
	}
	if !slices.Contains(ops, ff.Op) {
		return fmt.Sprintf("%s: %s is a %s field, which takes %s", at, name, fd.Type, strings.Join(ops, ", "))
	}
	if ff.Literal == nil {
		return ""
	}
	switch kind {
	case expr.FieldText:
		if _, ok := ff.Literal.(string); !ok {
			return fmt.Sprintf("%s: %s is a %s field, which takes text", at, name, fd.Type)
		}
	case expr.FieldNumber:
		ok := true
		if s, isText := ff.Literal.(string); isText {
			_, err := strconv.ParseFloat(s, 64)
			ok = err == nil
		}
		if !ok {
			return fmt.Sprintf("%s: %s is a number field, which takes a number", at, name)
		}
	case expr.FieldTime:
		s, _ := ff.Literal.(string)
		_, err1 := time.Parse(time.DateOnly, s)
		_, err2 := time.Parse(time.RFC3339, s)
		if err1 != nil && err2 != nil {
			return fmt.Sprintf("%s: %s is a %s field, which takes a date (2026-01-31), a time (RFC 3339) or an =expression such as =now", at, name, fd.Type)
		}
	}
	return ""
}

func formOwner(f *Form) string {
	if f.App != "" {
		return f.App
	}
	return "this app"
}

// checkFormFields checks the app's filters on extra fields of other apps' record types against the forms installed
// in this database.
func checkFormFields(ctx context.Context, q *dbgen.Queries, c *Compiled) ([]string, error) {
	var problems []string
	forms := map[string]*Form{}
	// The fields apps add to a type are on its form too: other apps' as installed, this app's as it is now.
	var sets map[string][]*FieldSet
	if len(c.FormFieldFilters) > 0 {
		sets = map[string][]*FieldSet{}
		defs, err := q.ListCurrentDefinitions(ctx)
		if err != nil {
			return nil, err
		}
		for _, d := range defs {
			if d.Kind != "fields" || d.AppName == c.Manifest.Name {
				continue
			}
			fs := &FieldSet{}
			if err := json.Unmarshal(d.Body, fs); err != nil {
				return nil, fmt.Errorf("reading the fields %s adds to %s: %w", d.AppName, d.Name, err)
			}
			fs.App = d.AppName
			sets[fs.RecordType] = append(sets[fs.RecordType], fs)
		}
		for _, d := range c.Definitions {
			if d.FieldSet != nil {
				sets[d.FieldSet.RecordType] = append(sets[d.FieldSet.RecordType], d.FieldSet)
			}
		}
	}
	for _, ff := range c.FormFieldFilters {
		form, seen := forms[ff.Type]
		if !seen {
			body, err := q.GetCurrentForm(ctx, ff.Type)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
			case err != nil:
				return nil, err
			default:
				form = &Form{}
				if err := json.Unmarshal(body.Body, form); err != nil {
					return nil, fmt.Errorf("reading the installed %s form: %w", ff.Type, err)
				}
				form.App = body.AppName
			}
			if len(sets[ff.Type]) > 0 {
				if form == nil {
					form = FormFor(ff.Type)
				}
				app := form.App
				form = WithFieldSets(form, sets[ff.Type])
				form.App = app
			}
			forms[ff.Type] = form
		}
		if msg := ff.check(form); msg != "" {
			problems = append(problems, ff.At+": "+msg)
		}
	}
	return problems, nil
}
