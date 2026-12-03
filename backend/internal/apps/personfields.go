package apps

import (
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// PersonFields are fields an app adds to people (people/<name>.yaml): the customers app's company on each person,
// say. People are core (users); their added fields live beside them in person_fields as JSON, checked against these
// definitions, so an app never changes the schema. Like fields added to a record type (FieldSet) every name starts
// with the app's name, so two apps' fields cannot meet, and none may be required; like a table's fields they have no
// conditions (a person is not a record). Admins (users:manage) set them on the person's page; a person reads their
// own; readers of the directory's details (users:read) read anyone's. Rules read the requester's as
// record.requester_fields.<name>.
type PersonFields struct {
	Name string `json:"name"`
	// Of is what the fields are on: people (people/<name>.yaml, kind person_fields) or organizations
	// (organizations/<name>.yaml, kind organization_fields).
	Of string `json:"of"`
	// Section is the heading the fields are shown under on a person's page.
	Section string      `json:"section"`
	Fields  []FormField `json:"fields"`

	App     string `json:"-"`
	Version string `json:"-"`
}

// userColumns are a person's own columns: no added field may take one of these names.
var userColumns = []string{"id", "email", "name", "role", "manager_id", "theme", "fields", "created_at", "deactivated_at", "organization_id"}

// orgColumns are an organization's own columns.
var orgColumns = []string{"id", "name", "fields", "created_at", "updated_at"}

// What added fields are on (PersonFields.Of).
const (
	OfPeople        = "people"
	OfOrganizations = "organizations"
)

func (pf *PersonFields) kindName() string {
	if pf.Of == OfOrganizations {
		return "organization_fields"
	}
	return "person_fields"
}

type personFieldsFile struct {
	Kind    string        `yaml:"kind"`
	Section string        `yaml:"section"`
	Fields  orderedFields `yaml:"fields"`
}

func parsePersonFields(file, name, of string, data []byte, p *Problems) *PersonFields {
	var f personFieldsFile
	if err := decodeStrict(data, &f); err != nil {
		p.add(file, "%v", err)
		return nil
	}
	pf := &PersonFields{Name: name, Of: of, Section: strings.TrimSpace(f.Section), Fields: f.Fields}
	if f.Kind != pf.kindName() {
		p.add(file, "kind must be %s in this folder, got %q", pf.kindName(), f.Kind)
		return nil
	}
	before := len(*p)
	pf.validate(file, p)
	if len(*p) > before {
		return nil
	}
	return pf
}

func (pf *PersonFields) validate(file string, p *Problems) {
	if !cmdbNameRE.MatchString(pf.Name) {
		p.add(file, "the file's name %q must be 2-40 characters: lowercase letters, digits and underscores, starting with a letter", pf.Name)
	}
	if n := utf8.RuneCountInString(pf.Section); n < 1 || n > maxLabel {
		p.add(file, "section: give the heading the fields are shown under on a person's or an organization's page (at most %d characters)", maxLabel)
	}
	switch n := len(pf.Fields); {
	case n == 0:
		p.add(file, "fields: add at least one field")
	case n > maxFormFields:
		p.add(file, "fields: at most %d fields, this has %d", maxFormFields, n)
	}
	seen := map[string]bool{}
	for i := range pf.Fields {
		fd := &pf.Fields[i]
		at := "fields: " + fd.Name
		if seen[fd.Name] {
			p.add(file, "%s: listed twice", at)
		}
		seen[fd.Name] = true
		reserved := userColumns
		if pf.Of == OfOrganizations {
			reserved = orgColumns
		}
		fd.validateExtra(pf.Of, func(n string) bool { return slices.Contains(reserved, n) }, at, file, p)
		if fd.Required || fd.RequiredWhen != "" {
			p.add(file, "%s: a field added to %s cannot be required: it would hold up every change to one", at, pf.Of)
		}
		if fd.VisibleWhen != "" || fd.ReadOnlyWhen != "" || slices.ContainsFunc(fd.Options, func(o Option) bool { return o.When != "" }) {
			p.add(file, "%s: fields added to %s have no conditions (visible_when, read_only_when or an option's when)", at, pf.Of)
		}
		if utf8.RuneCountInString(fd.Label) > maxLabel {
			p.add(file, "%s: label is longer than %d characters", at, maxLabel)
		}
		if utf8.RuneCountInString(fd.Help) > maxHelp {
			p.add(file, "%s: help is longer than %d characters", at, maxHelp)
		}
	}
}

// checkPersonFields checks names start with the app's prefix (what keeps two apps' fields apart).
func checkPersonFields(m *Manifest, defs []Definition, p *Problems) {
	if m == nil {
		return
	}
	prefix := fieldPrefix(m.Name)
	for _, d := range defs {
		if d.PersonFields == nil {
			continue
		}
		for _, fd := range d.PersonFields.Fields {
			if !strings.HasPrefix(fd.Name, prefix) {
				p.add(d.File, "fields: %s: a field added to %s starts with the app's name, %s (%s%s)", fd.Name, d.PersonFields.Of, prefix, prefix, fd.Name)
			}
		}
	}
}

// PersonFieldsYAML is the file of fields an app adds to people.
func PersonFieldsYAML(pf *PersonFields) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	addScalar(m, "kind", pf.kindName())
	addScalar(m, "section", pf.Section)
	fn, err := fieldsNode(pf.Fields)
	if err != nil {
		return nil, err
	}
	m.Content = append(m.Content, scalar("fields"), fn)
	return marshalDoc(m)
}
