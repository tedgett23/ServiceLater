package apps

import (
	"encoding/json"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// Writers for the definition kinds the definition editor edits (docs/apps-platform.md §4.7): each writes a
// definition as the file an app ships, keys in the order an author writes them and only what is set, and reads back
// to the same definition (TestDefinitionYAMLRoundTrips). Lifecycles, rules, workflows, forms and catalog items have
// theirs beside their kinds.

// NotificationYAML is a notification template's file (notifications/<name>.yaml).
func NotificationYAML(n *Notification) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	addScalar(m, "kind", "notification")
	addScalar(m, "name", n.Name)
	addScalar(m, "title", n.Title)
	if n.Body != "" {
		addScalar(m, "body", n.Body)
	}
	m.Content = append(m.Content, scalar("channels"), stringList(n.Channels))
	return marshalDoc(m)
}

// RecordTypeYAML is a record type's file (types/<name>.yaml).
func RecordTypeYAML(t *RecordType) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	addScalar(m, "kind", "record_type")
	addScalar(m, "name", t.Name)
	addScalar(m, "prefix", t.Prefix)
	addScalar(m, "label", strings.TrimSpace(t.Label))
	if p := strings.TrimSpace(t.Plural); p != "" && p != strings.TrimSpace(t.Label)+"s" {
		addScalar(m, "plural", p)
	}
	if t.AnyoneMayFile {
		m.Content = append(m.Content, scalar("anyone_may_file"), boolNode(true))
	}
	if d := strings.TrimSpace(t.Description); d != "" {
		addScalar(m, "description", d)
	}
	return marshalDoc(m)
}

// RelationshipYAML is a relationship type's file (relationships/<name>.yaml).
func RelationshipYAML(r *Relationship) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	addScalar(m, "kind", "relationship")
	addScalar(m, "name", r.Name)
	addScalar(m, "label", r.Label)
	addScalar(m, "reverse", r.Reverse)
	if r.Impact {
		m.Content = append(m.Content, scalar("impact"), boolNode(true))
	}
	return marshalDoc(m)
}

// ClassYAML is a CMDB class's file (classes/<name>.yaml): its own fields, in the form field syntax.
func ClassYAML(c *Class) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	addScalar(m, "kind", "class")
	addScalar(m, "name", c.Name)
	addScalar(m, "label", c.Label)
	for _, f := range []struct{ key, val string }{{"description", c.Description}, {"extends", c.Extends}} {
		if f.val != "" {
			addScalar(m, f.key, f.val)
		}
	}
	if len(c.Fields) > 0 {
		fields, err := fieldsNode(c.Fields)
		if err != nil {
			return nil, err
		}
		m.Content = append(m.Content, scalar("fields"), fields)
	}
	return marshalDoc(m)
}

// FieldSetYAML is the file of fields an app adds to another's record type (fields/<type>.yaml).
func FieldSetYAML(fs *FieldSet) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	addScalar(m, "kind", "fields")
	addScalar(m, "record_type", fs.RecordType)
	addScalar(m, "section", fs.Section)
	if fs.Create {
		m.Content = append(m.Content, scalar("create"), boolNode(true))
	}
	fields, err := fieldsNode(fs.Fields)
	if err != nil {
		return nil, err
	}
	m.Content = append(m.Content, scalar("fields"), fields)
	return marshalDoc(m)
}

// SLAYAML is an SLA's file (slas/<name>.yaml). Conditions that are the defaults are left out, as an author would.
func SLAYAML(s *SLA) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	addScalar(m, "kind", "sla")
	addScalar(m, "name", s.Name)
	addScalar(m, "label", s.Label)
	addScalar(m, "record_type", s.RecordType)
	for _, c := range []struct{ key, val, def string }{{"start", s.Start, DefaultSLAStart}, {"pause", s.Pause, DefaultSLAPause}, {"stop", s.Stop, DefaultSLAStop}} {
		if c.val != "" && c.val != c.def {
			addScalar(m, c.key, c.val)
		}
	}
	if s.Target != nil {
		v, err := valueNode(s.Target)
		if err != nil {
			return nil, fmt.Errorf("target: %w", err)
		}
		m.Content = append(m.Content, scalar("target"), v)
	}
	if len(s.CalendarRules) > 0 || s.Calendar != "" {
		cal, err := calendarNode(s.CalendarRulesOf())
		if err != nil {
			return nil, err
		}
		m.Content = append(m.Content, scalar("calendar"), cal)
	}
	if len(s.Warnings) > 0 {
		ws := &yaml.Node{Kind: yaml.SequenceNode}
		for i, w := range s.Warnings {
			wn := &yaml.Node{Kind: yaml.MappingNode}
			wn.Content = append(wn.Content, scalar("at"), intNode(w.At))
			run, err := actionsNode(w.Run)
			if err != nil {
				return nil, fmt.Errorf("warnings[%d]: %w", i, err)
			}
			wn.Content = append(wn.Content, scalar("run"), run)
			ws.Content = append(ws.Content, wn)
		}
		m.Content = append(m.Content, scalar("warnings"), ws)
	}
	if len(s.OnBreach) > 0 {
		run, err := actionsNode(s.OnBreach)
		if err != nil {
			return nil, fmt.Errorf("on_breach: %w", err)
		}
		m.Content = append(m.Content, scalar("on_breach"), run)
	}
	return marshalDoc(m)
}

func fieldsNode(fields []FormField) (*yaml.Node, error) {
	out := &yaml.Node{Kind: yaml.MappingNode}
	for _, fd := range fields {
		n, err := fieldNode(fd)
		if err != nil {
			return nil, fmt.Errorf("fields: %s: %w", fd.Name, err)
		}
		out.Content = append(out.Content, scalar(fd.Name), n)
	}
	return out, nil
}

func actionsNode(actions []Action) (*yaml.Node, error) {
	out := &yaml.Node{Kind: yaml.SequenceNode}
	for i, a := range actions {
		n, err := actionNode(a)
		if err != nil {
			return nil, fmt.Errorf("[%d]: %w", i, err)
		}
		out.Content = append(out.Content, n)
	}
	return out, nil
}

func marshalDoc(m *yaml.Node) ([]byte, error) {
	return marshalIndent2(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{m}})
}

// EditableKinds are the definition kinds DefinitionYAML writes and DecodeDefinition reads, which the definition
// editor edits.
var EditableKinds = []string{"lifecycle", "role", "notification", "record_type", "relationship", "class", "fields", "sla", "table", "person_fields", "organization_fields"}

// Value is the definition's own struct, the shape the editor's form edits (nil for a kind not editable).
func (d *Definition) Value() any {
	switch d.Kind {
	case "lifecycle":
		return d.Lifecycle
	case "role":
		return d.Role
	case "notification":
		return d.Notification
	case "record_type":
		return d.RecordType
	case "relationship":
		return d.Relationship
	case "class":
		return d.Class
	case "fields":
		return d.FieldSet
	case "sla":
		return d.SLA
	case "table":
		return d.Table
	case "person_fields", "organization_fields":
		return d.PersonFields
	}
	return nil
}

// DefinitionYAML writes an editable definition as its file.
func DefinitionYAML(d *Definition) ([]byte, error) {
	switch d.Kind {
	case "lifecycle":
		return LifecycleYAML(d.Lifecycle)
	case "role":
		return RoleYAML(d.Role)
	case "notification":
		return NotificationYAML(d.Notification)
	case "record_type":
		return RecordTypeYAML(d.RecordType)
	case "relationship":
		return RelationshipYAML(d.Relationship)
	case "class":
		return ClassYAML(d.Class)
	case "fields":
		return FieldSetYAML(d.FieldSet)
	case "sla":
		return SLAYAML(d.SLA)
	case "table":
		return TableYAML(d.Table)
	case "person_fields", "organization_fields":
		return PersonFieldsYAML(d.PersonFields)
	}
	return nil, fmt.Errorf("%s definitions are not edited this way", d.Kind)
}

// DecodeDefinition reads a definition of kind from its JSON (the editor's form, or a stored body), named name: the
// name (for a lifecycle or added fields, the record type) always comes from name, whatever the JSON says.
func DecodeDefinition(kind, name string, raw []byte) (*Definition, error) {
	d := &Definition{Kind: kind, Name: name}
	var err error
	switch kind {
	case "lifecycle":
		d.Lifecycle = &Lifecycle{}
		err = json.Unmarshal(raw, d.Lifecycle)
		d.Lifecycle.RecordType = name
	case "role":
		d.Role = &Role{}
		err = json.Unmarshal(raw, d.Role)
		d.Role.Name = name
	case "notification":
		d.Notification = &Notification{}
		err = json.Unmarshal(raw, d.Notification)
		d.Notification.Name = name
	case "record_type":
		d.RecordType = &RecordType{}
		err = json.Unmarshal(raw, d.RecordType)
		d.RecordType.Name = name
	case "relationship":
		d.Relationship = &Relationship{}
		err = json.Unmarshal(raw, d.Relationship)
		d.Relationship.Name = name
	case "class":
		d.Class = &Class{}
		err = json.Unmarshal(raw, d.Class)
		d.Class.Name = name
	case "fields":
		d.FieldSet = &FieldSet{}
		err = json.Unmarshal(raw, d.FieldSet)
		d.FieldSet.RecordType = name
	case "sla":
		d.SLA = &SLA{}
		err = json.Unmarshal(raw, d.SLA)
		d.SLA.Name = name
	case "table":
		d.Table = &Table{}
		err = json.Unmarshal(raw, d.Table)
		d.Table.Name = name
	case "person_fields", "organization_fields":
		d.PersonFields = &PersonFields{}
		err = json.Unmarshal(raw, d.PersonFields)
		d.PersonFields.Name = name
		d.PersonFields.Of = OfPeople
		if kind == "organization_fields" {
			d.PersonFields.Of = OfOrganizations
		}
	default:
		return nil, fmt.Errorf("%s definitions are not edited this way", kind)
	}
	return d, err
}

// SameDefinition reports whether two files of a kind make the same definition, however they are written (the order
// of a role's permissions, keys, quoting): what the editor saves then needs no override. Either not compiling is not
// the same.
func SameDefinition(kind, path string, a, b []byte) bool {
	var p Problems
	x := compileDefinition(kind, path, a, formSet{}, nil, &p)
	y := compileDefinition(kind, path, b, formSet{}, nil, &p)
	return x != nil && y != nil && string(x.Body) == string(y.Body)
}
