package apps

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// FieldSet is fields one app adds to another's record type (fields/<type>.yaml): an import app's ServiceNow number on
// incidents, say. The fields belong to the record type, not to one form: they are laid over whatever form a record
// is filled in and checked against, the type's own or, for a request, its catalog item's (WithFieldSets). Each sits
// in its app's section at the end of the record, and on the form for filing only when the set says so.
//
// Every name starts with the app's name (servicenow_sync_number for servicenow-sync), so two apps' fields cannot
// meet; the install still refuses a name another app's form, set or catalog item uses (checkFieldNames). The fields
// may not be required and the set has no validate checks: they would hold every save of a record type another app
// owns, by anyone, hostage to this one.
type FieldSet struct {
	RecordType string      `json:"record_type"`
	Section    string      `json:"section"`
	Create     bool        `json:"create,omitempty"`
	Fields     []FormField `json:"fields"`

	App     string `json:"-"`
	Version string `json:"-"`
}

type fieldSetFile struct {
	Kind       string        `yaml:"kind"`
	RecordType string        `yaml:"record_type"`
	Section    string        `yaml:"section"`
	Create     bool          `yaml:"create"`
	Fields     orderedFields `yaml:"fields"`
}

func parseFieldSet(file string, data []byte, p *Problems) *FieldSet {
	var f fieldSetFile
	if err := decodeStrict(data, &f); err != nil {
		p.add(file, "%v", err)
		return nil
	}
	if f.Kind != "fields" {
		p.add(file, "kind must be fields in this folder, got %q", f.Kind)
		return nil
	}
	fs := &FieldSet{RecordType: f.RecordType, Section: strings.TrimSpace(f.Section), Create: f.Create, Fields: f.Fields}
	before := len(*p)
	fs.validate(file, p)
	if len(*p) > before {
		return nil
	}
	return fs
}

func (fs *FieldSet) validate(file string, p *Problems) {
	switch {
	case fs.RecordType == "task":
		p.add(file, "record_type: fields are added to one record type; adding them to task is not supported")
		return
	case !validTypeName(fs.RecordType):
		p.add(file, "record_type %q is not a record type's name", fs.RecordType)
		return
	}
	if fs.Section == "" {
		p.add(file, "section: give the heading the fields are shown under on the record (the app's name, say)")
	}
	switch n := len(fs.Fields); {
	case n == 0:
		p.add(file, "fields: add at least one field")
	case n > maxFormFields:
		p.add(file, "fields: at most %d fields, this has %d", maxFormFields, n)
	}
	owner := recordTypeWord(fs.RecordType) + " records"
	owner = strings.TrimPrefix(strings.TrimPrefix(owner, "an "), "a ")
	seen := map[string]bool{}
	for i := range fs.Fields {
		fd := &fs.Fields[i]
		at := "fields: " + fd.Name
		if seen[fd.Name] {
			p.add(file, "%s: listed twice", at)
		}
		seen[fd.Name] = true
		if fd.Required || fd.RequiredWhen != "" {
			p.add(file, "%s: a field added to another app's record type cannot be required: it would hold up every save of %s", at, owner)
		}
		fd.validateExtra(owner, func(name string) bool { return reservedName(fs.RecordType, name) }, at, file, p)
	}
	if len(*p) > 0 {
		return
	}
	// The conditions read the record and these fields; they are compiled again over the whole form once installed.
	f := fs.form()
	for i := range f.Fields {
		fd := &f.Fields[i]
		for _, c := range []struct {
			what string
			err  error
		}{{"visible_when", fd.visErr}, {"read_only_when", fd.roErr}} {
			if c.err != nil {
				p.add(file, "fields: %s: %s: %v", fd.Name, c.what, c.err)
			}
		}
		for _, o := range fd.Options {
			if o.whenErr != nil {
				p.add(file, "fields: %s: option %q: when: %v", fd.Name, o.Value, o.whenErr)
			}
		}
	}
	for _, prog := range f.programs() {
		for _, lk := range prog.Lookups() {
			p.add(file, "lookups are not available in a field's conditions (it reads lookups.%s)", lk)
		}
	}
}

// form is the set on its own, as a form with nothing but its fields: what the app's own rules and workflows are
// compiled against when it has no form of its own for the type.
func (fs *FieldSet) form() *Form {
	f := &Form{RecordType: fs.RecordType, Fields: slices.Clone(fs.Fields), partial: true}
	f.compile()
	return f
}

func (fs *FieldSet) names() []string {
	out := make([]string, len(fs.Fields))
	for i, fd := range fs.Fields {
		out[i] = fd.Name
	}
	return out
}

// fieldPrefix is what every field an app adds to another's record type starts with: its name, with underscores.
func fieldPrefix(app string) string { return strings.ReplaceAll(app, "-", "_") + "_" }

// checkFieldSets checks what can be checked without the database: names start with the app's prefix and do not
// meet the app's own forms or catalog questions, and the manifest may update records of the type (the fields are
// there to be written, by the app).
func checkFieldSets(m *Manifest, defs []Definition, p *Problems) {
	if m == nil {
		return
	}
	perms := authz.Set(m.Permissions)
	prefix := fieldPrefix(m.Name)
	own := map[string]map[string]string{} // record type -> field name -> where
	for _, d := range defs {
		switch {
		case d.Form != nil:
			for _, fd := range d.Form.Fields {
				if !fd.core {
					addName(own, d.Form.RecordType, fd.Name, d.File)
				}
			}
		case d.CatalogItem != nil && d.CatalogItem.Form != nil:
			for _, fd := range d.CatalogItem.Form.Fields {
				if !fd.core {
					addName(own, "request", fd.Name, d.File)
				}
			}
		}
	}
	for _, d := range defs {
		fs := d.FieldSet
		if fs == nil {
			continue
		}
		for _, fd := range fs.Fields {
			switch {
			case !strings.HasPrefix(fd.Name, prefix):
				p.add(d.File, "fields: %s: a field added to a record type starts with the app's name, %s (%s%s)", fd.Name, prefix, prefix, fd.Name)
			case own[fs.RecordType][fd.Name] != "":
				p.add(d.File, "fields: %s: %s already has a field of that name", fd.Name, own[fs.RecordType][fd.Name])
			}
		}
		if !perms.CanRecord(authz.Update, fs.RecordType) {
			p.add(d.File, "adding fields to %s records needs the %s permission, so the app can fill them in: add it to the app's manifest",
				fs.RecordType, authz.Record(authz.Update, fs.RecordType))
		}
	}
}

func addName(m map[string]map[string]string, recordType, name, where string) {
	if m[recordType] == nil {
		m[recordType] = map[string]string{}
	}
	if m[recordType][name] == "" {
		m[recordType][name] = where
	}
}

// WithFieldSets is a form with other apps' fields laid over it: each set's fields added, under its own section at the
// end of the record and, when it asks, at the end of the form for filing. The form passed in is not changed. With no
// sets it is returned as it is.
func WithFieldSets(base *Form, sets []*FieldSet) *Form {
	if len(sets) == 0 {
		return base
	}
	f := &Form{RecordType: base.RecordType, Fields: slices.Clone(base.Fields), Create: slices.Clone(base.Create),
		Detail: cloneSections(base.Detail), Validate: base.Validate, App: base.App, Version: base.Version,
		Builtin: base.Builtin, TitleGiven: base.TitleGiven, CreateSections: cloneSections(base.CreateSections)}
	f.normalizeLayout()
	for _, s := range sets {
		names := s.names()
		f.Fields = append(f.Fields, s.Fields...)
		f.Detail = append(f.Detail, Section{Label: s.Section, Fields: names})
		if s.Create {
			f.CreateSections = append(f.CreateSections, Section{Label: s.Section, Fields: names})
		}
	}
	f.compile()
	return f
}

func cloneSections(ss []Section) []Section {
	out := make([]Section, len(ss))
	for i, s := range ss {
		out[i] = Section{Label: s.Label, Fields: slices.Clone(s.Fields), Wide: slices.Clone(s.Wide)}
		for _, c := range s.Columns {
			out[i].Columns = append(out[i].Columns, slices.Clone(c))
		}
	}
	return out
}

func sortFieldSets(sets []*FieldSet) {
	slices.SortFunc(sets, func(a, b *FieldSet) int { return cmp.Compare(a.App, b.App) })
}

// fieldSetNote is the install plan's line for a set: what it adds where.
func fieldSetNote(fs *FieldSet) string {
	n := len(fs.Fields)
	word := "fields"
	if n == 1 {
		word = "field"
	}
	return fmt.Sprintf("adds %d %s to every %s record, shown under %q: %s", n, word, fs.RecordType, fs.Section, strings.Join(fs.names(), ", "))
}

// checkFieldNames refuses names that would meet another app's: a field this app adds to a type that the type's
// form, another app's added fields or (for requests) a catalog item's questions already use, and the other way
// round. Questions of catalog items of different apps may share a name with each other, as before: each item's form
// is its own; added fields are on all of them.
func checkFieldNames(ctx context.Context, q *dbgen.Queries, c *Compiled) ([]string, error) {
	type owner struct{ app, what string }
	theirs := map[string]map[string]owner{}     // type -> name -> another app's
	theirAdded := map[string]map[string]owner{} // the same, for fields another app adds
	put := func(m map[string]map[string]owner, t, name string, o owner) {
		if m[t] == nil {
			m[t] = map[string]owner{}
		}
		if _, ok := m[t][name]; !ok {
			m[t][name] = o
		}
	}
	defs, err := q.ListCurrentDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range defs {
		if d.AppName == c.Manifest.Name {
			continue
		}
		switch d.Kind {
		case "form":
			var f Form
			if err := json.Unmarshal(d.Body, &f); err != nil {
				return nil, fmt.Errorf("reading %s's %s form: %w", d.AppName, d.Name, err)
			}
			f.index()
			for _, fd := range f.Fields {
				if !fd.core {
					put(theirs, f.RecordType, fd.Name, owner{d.AppName, "its " + f.RecordType + " form"})
				}
			}
		case "catalog_item":
			var it CatalogItem
			if err := json.Unmarshal(d.Body, &it); err != nil {
				return nil, fmt.Errorf("reading %s's catalog item %s: %w", d.AppName, d.Name, err)
			}
			if it.Form == nil {
				continue
			}
			it.Form.index()
			for _, fd := range it.Form.Fields {
				if !fd.core {
					put(theirs, "request", fd.Name, owner{d.AppName, "its catalog item " + it.Name})
				}
			}
		case "fields":
			var fs FieldSet
			if err := json.Unmarshal(d.Body, &fs); err != nil {
				return nil, fmt.Errorf("reading the fields %s adds to %s: %w", d.AppName, d.Name, err)
			}
			for _, fd := range fs.Fields {
				put(theirs, fs.RecordType, fd.Name, owner{d.AppName, "the fields it adds to " + fs.RecordType})
				put(theirAdded, fs.RecordType, fd.Name, owner{d.AppName, "the fields it adds to " + fs.RecordType})
			}
		}
	}
	var problems []string
	clash := func(at, t, name string, o owner) {
		problems = append(problems, fmt.Sprintf("%s: %s records already have a field %s, in %s (%s): rename one of them", at, t, name, o.app, o.what))
	}
	for _, d := range c.Definitions {
		switch {
		case d.FieldSet != nil:
			for _, fd := range d.FieldSet.Fields {
				if o, ok := theirs[d.FieldSet.RecordType][fd.Name]; ok {
					clash(d.File, d.FieldSet.RecordType, fd.Name, o)
				}
			}
		case d.Form != nil:
			for _, fd := range d.Form.Fields {
				if o, ok := theirAdded[d.Form.RecordType][fd.Name]; ok && !fd.core {
					clash(d.File, d.Form.RecordType, fd.Name, o)
				}
			}
		case d.CatalogItem != nil && d.CatalogItem.Form != nil:
			for _, fd := range d.CatalogItem.Form.Fields {
				if o, ok := theirAdded["request"][fd.Name]; ok && !fd.core {
					clash(d.File, "request", fd.Name, o)
				}
			}
		}
	}
	return problems, nil
}
