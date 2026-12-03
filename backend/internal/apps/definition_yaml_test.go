package apps

import (
	"slices"
	"testing"
)

// Every shipped definition of an editable kind, written as a file and read back, is the same definition; and its
// stored body decodes to one that writes the same file. So the definition editor never changes what it does not touch.
func TestDefinitionYAMLRoundTrips(t *testing.T) {
	names, err := BundledNames()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, name := range names {
		b, err := LoadBundled(name)
		if err != nil {
			t.Fatal(err)
		}
		c, err := b.Compile()
		if err != nil {
			t.Fatal(err)
		}
		forms := formSet{}
		for _, d := range c.Definitions {
			if d.Form != nil {
				forms[d.Form.RecordType] = d.Form
			}
		}
		for _, d := range c.Definitions {
			if !slices.Contains(EditableKinds, d.Kind) {
				continue
			}
			seen[d.Kind]++
			data, err := DefinitionYAML(&d)
			if err != nil {
				t.Fatalf("%s %s/%s: %v", d.Kind, name, d.Name, err)
			}
			var p Problems
			again := compileDefinition(d.Kind, d.Path, data, forms, nil, &p)
			if again == nil {
				t.Fatalf("%s %s/%s does not read back: %v\n%s", d.Kind, name, d.Name, p, data)
			}
			if string(again.Body) != string(d.Body) {
				t.Errorf("%s %s/%s changed:\n%s\n%s\n%s", d.Kind, name, d.Name, d.Body, again.Body, data)
			}
			decoded, err := DecodeDefinition(d.Kind, d.Name, d.Body)
			if err != nil {
				t.Fatalf("%s %s/%s: decoding its body: %v", d.Kind, name, d.Name, err)
			}
			if data2, _ := DefinitionYAML(decoded); string(data2) != string(data) {
				t.Errorf("%s %s/%s: its stored body writes a different file:\n%s\n%s", d.Kind, name, d.Name, data, data2)
			}
		}
	}
	// No first-party app in the binary ships a record type, added fields, a table or fields on people or organizations
	// (apps installed from outside do); their own tests cover those kinds.
	for _, k := range EditableKinds {
		if seen[k] == 0 && k != "record_type" && k != "fields" && k != "table" && k != "person_fields" && k != "organization_fields" {
			t.Errorf("no shipped %s was tried", k)
		}
	}
}
