package apps

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Tables (docs/apps-platform.md §8.5): reference data an app adds, such as the customers app's companies. A table is
// rows of the fields it declares (the form field syntax, with no conditions), one of which names each row; it has
// no lifecycle, numbering or SLAs, which is what separates it from a record type. Rows are core data in one table,
// app_rows, keyed by the table's name with their fields as JSON, so an app never changes the database's schema.
// Reading and changing rows takes data:read:<table> and data:write:<table> (or data:<verb>:*).

const maxTableFields = 100

// Table is a kind of reference data an app adds (tables/<name>.yaml).
type Table struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Plural      string `json:"plural"`
	Description string `json:"description,omitempty"`
	// Display is the field that names a row: text, required, and unique in the table (case aside), so people pick a
	// row by it and an import matches on it.
	Display string      `json:"display"`
	Fields  []FormField `json:"fields"`

	App     string `json:"-"`
	Version string `json:"-"`
}

// Field finds one of the table's fields.
func (t *Table) Field(name string) (*FormField, bool) {
	for i := range t.Fields {
		if t.Fields[i].Name == name {
			return &t.Fields[i], true
		}
	}
	return nil, false
}

// rowColumns are what every row has besides its fields: no field may take one of these names.
var rowColumns = []string{"id", "table", "display", "created_at", "updated_at", "created_by"}

type tableFile struct {
	Kind        string        `yaml:"kind"`
	Name        string        `yaml:"name"`
	Label       string        `yaml:"label"`
	Plural      string        `yaml:"plural"`
	Description string        `yaml:"description"`
	Display     string        `yaml:"display"`
	Fields      orderedFields `yaml:"fields"`
}

func parseTable(file string, data []byte, p *Problems) *Table {
	var f tableFile
	if err := decodeStrict(data, &f); err != nil {
		p.add(file, "%v", err)
		return nil
	}
	if f.Kind != "table" {
		p.add(file, "kind must be table in this folder, got %q", f.Kind)
		return nil
	}
	t := &Table{Name: f.Name, Label: strings.TrimSpace(f.Label), Plural: strings.TrimSpace(f.Plural),
		Description: strings.TrimSpace(f.Description), Display: f.Display, Fields: f.Fields}
	if t.Plural == "" {
		t.Plural = t.Label + "s"
	}
	before := len(*p)
	t.validate(file, p)
	if len(*p) > before {
		return nil
	}
	// The field that names a row is always required.
	if fd, ok := t.Field(t.Display); ok {
		fd.Required = true
	}
	return t
}

func (t *Table) validate(file string, p *Problems) {
	if !cmdbNameRE.MatchString(t.Name) {
		p.add(file, "name %q must be 2-40 characters: lowercase letters, digits and underscores, starting with a letter", t.Name)
	}
	for _, l := range []struct{ what, v string }{{"label", t.Label}, {"plural", t.Plural}} {
		if n := utf8.RuneCountInString(l.v); n < 1 || n > maxLabel {
			p.add(file, "%s is required: what people see, at most %d characters", l.what, maxLabel)
		}
	}
	if utf8.RuneCountInString(t.Description) > maxHelp {
		p.add(file, "description must be at most %d characters", maxHelp)
	}
	if len(t.Fields) == 0 {
		p.add(file, "fields: a table needs at least the field that names its rows")
	}
	if len(t.Fields) > maxTableFields {
		p.add(file, "a table may have at most %d fields, this has %d", maxTableFields, len(t.Fields))
	}
	seen := map[string]bool{}
	for i := range t.Fields {
		fd := &t.Fields[i]
		at := "fields: " + fd.Name
		if seen[fd.Name] {
			p.add(file, "%s: listed twice", at)
		}
		seen[fd.Name] = true
		fd.validateExtra("rows", func(n string) bool { return slices.Contains(rowColumns, n) }, at, file, p)
		if utf8.RuneCountInString(fd.Label) > maxLabel {
			p.add(file, "%s: label is longer than %d characters", at, maxLabel)
		}
		if utf8.RuneCountInString(fd.Help) > maxHelp {
			p.add(file, "%s: help is longer than %d characters", at, maxHelp)
		}
		// A row is not a record: there is nothing for a condition to read.
		if fd.RequiredWhen != "" || fd.VisibleWhen != "" || fd.ReadOnlyWhen != "" ||
			slices.ContainsFunc(fd.Options, func(o Option) bool { return o.When != "" }) {
			p.add(file, "%s: a table's fields have no conditions (required_when, visible_when, read_only_when or an option's when)", at)
		}
	}
	switch fd, ok := t.Field(t.Display); {
	case t.Display == "":
		p.add(file, "display: name the field that names each row (a text field)")
	case !ok:
		p.add(file, "display: %q is not one of the table's fields", t.Display)
	case fd.Type != "text":
		p.add(file, "display: %q must be a text field, it is %s", t.Display, fd.Type)
	}
}

// TableYAML is a table's file (tables/<name>.yaml).
func TableYAML(t *Table) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	addScalar(m, "kind", "table")
	addScalar(m, "name", t.Name)
	addScalar(m, "label", t.Label)
	if p := strings.TrimSpace(t.Plural); p != "" && p != strings.TrimSpace(t.Label)+"s" {
		addScalar(m, "plural", p)
	}
	if t.Description != "" {
		addScalar(m, "description", t.Description)
	}
	addScalar(m, "display", t.Display)
	// The display field is required by being the display field: it is not written as required.
	fields := make([]FormField, len(t.Fields))
	copy(fields, t.Fields)
	for i := range fields {
		if fields[i].Name == t.Display {
			fields[i].Required = false
		}
	}
	fn, err := fieldsNode(fields)
	if err != nil {
		return nil, err
	}
	m.Content = append(m.Content, scalar("fields"), fn)
	return marshalDoc(m)
}

// ApplyFieldValues merges changes into stored field values and checks the result against fields (a CMDB class's, a
// table's): each changed field must be one of them, with a value of its type (normalised as stored), and every required
// field must be filled. A null or empty value clears a field. Stored values the fields no longer allow are left alone
// unless changed, as a form does with a record's. The message says what is wrong, naming fields by their labels; noun
// says what has the fields ("Servers items", "Companies").
func ApplyFieldValues(noun string, fields []FormField, stored, changes map[string]any) (map[string]any, string) {
	out := make(map[string]any, len(stored)+len(changes))
	for k, v := range stored {
		out[k] = v
	}
	names := make([]string, 0, len(changes))
	for k := range changes {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, name := range names {
		v := changes[name]
		i := slices.IndexFunc(fields, func(f FormField) bool { return f.Name == name })
		if i < 0 {
			return nil, fmt.Sprintf("%s have no field %q", noun, name)
		}
		if v == nil || v == "" {
			delete(out, name)
			continue
		}
		norm, msg := fields[i].Check(v)
		if msg != "" {
			return nil, fmt.Sprintf("%s %s", fields[i].Label, msg)
		}
		out[name] = norm
	}
	var missing []string
	for _, fd := range fields {
		if v, ok := out[fd.Name]; fd.Required && (!ok || v == "") {
			missing = append(missing, fd.Label)
		}
	}
	if len(missing) > 0 {
		return nil, strings.Join(missing, ", ") + map[bool]string{true: " is required", false: " are required"}[len(missing) == 1]
	}
	return out, ""
}
