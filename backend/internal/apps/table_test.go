package apps

import (
	"strings"
	"testing"
)

// A table definition: read, its display field made required, written back as the same definition; and what it may
// not say is refused with a reason.
func TestATableDefinitionReadsAndWritesBack(t *testing.T) {
	src := `kind: table
name: companies
label: Company
plural: Companies
display: name
fields:
  name: {type: text, label: Name}
  tier:
    type: choice
    label: Tier
    options:
      - {value: gold, label: Gold}
`
	var p Problems
	d := compileDefinition("table", "tables/companies.yaml", []byte(src), formSet{}, nil, &p)
	if d == nil {
		t.Fatalf("does not compile: %v", p)
	}
	if fd, _ := d.Table.Field("name"); !fd.Required {
		t.Error("the display field is required")
	}
	data, err := DefinitionYAML(d)
	if err != nil {
		t.Fatal(err)
	}
	again := compileDefinition("table", "tables/companies.yaml", data, formSet{}, nil, &p)
	if again == nil || string(again.Body) != string(d.Body) {
		t.Errorf("written back differently:\n%s", data)
	}

	for want, bad := range map[string]string{
		"display: \"tier\" must be a text field": strings.Replace(src, "display: name", "display: tier", 1),
		"display: \"nope\" is not one of":        strings.Replace(src, "display: name", "display: nope", 1),
		"no conditions":                          strings.Replace(src, "name: {type: text, label: Name}", "name: {type: text, label: Name, visible_when: \"true\"}", 1),
		"name \"Companies\" must be":             strings.Replace(src, "name: companies", "name: Companies", 1),
	} {
		var p Problems
		if compileDefinition("table", "tables/x.yaml", []byte(bad), formSet{}, nil, &p) != nil || !strings.Contains(p.Error(), want) {
			t.Errorf("want %q, got %v", want, p)
		}
	}
}

// A reference field's to: survives writing a table and a form back.
func TestReferenceFieldsWriteBack(t *testing.T) {
	tab := &Table{Name: "sites", Label: "Site", Plural: "Sites", Display: "name", Fields: []FormField{
		{Name: "name", Type: FieldText, Label: "Name", Required: true},
		{Name: "company", Type: FieldReference, To: "table:companies", Label: "Company"},
		{Name: "contact", Type: FieldReference, To: RefPerson, Label: "Contact"},
	}}
	out, err := TableYAML(tab)
	if err != nil {
		t.Fatal(err)
	}
	var p Problems
	back := parseTable("tables/sites.yaml", out, &p)
	if len(p) > 0 || back == nil {
		t.Fatalf("%v\n%s", p, out)
	}
	if f, _ := back.Field("company"); f.To != "table:companies" {
		t.Errorf("to lost: %s", out)
	}
	if f, _ := back.Field("contact"); f.To != RefPerson {
		t.Errorf("to lost: %s", out)
	}
}
