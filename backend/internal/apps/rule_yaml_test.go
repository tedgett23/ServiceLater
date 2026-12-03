package apps

import (
	"encoding/json"
	"testing"
)

// The rule editor's form saves a rule with RuleYAML: every shipped rule written back must read as the same one.
func TestRuleYAMLRoundTrips(t *testing.T) {
	names, err := BundledNames()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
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
		var p Problems
		scripts := map[string]string{}
		for _, d := range c.Definitions {
			if d.Form != nil {
				forms[d.Form.RecordType] = d.Form
			}
			if d.CatalogItem != nil {
				forms.addItemFields(d.CatalogItem, d.File, &p)
			}
			if d.ScriptFile != nil {
				scripts[d.ScriptFile.Name] = d.ScriptFile.Source
			}
		}
		// Fields the app adds to another's record type, over its forms, as Bundle.Compile lays them.
		for _, d := range c.Definitions {
			if d.FieldSet != nil {
				forms.addFieldSet(d.FieldSet)
			}
		}
		for _, d := range c.Definitions {
			if d.Rule == nil {
				continue
			}
			n++
			data, err := RuleYAML(d.Rule)
			if err != nil {
				t.Fatalf("%s/%s: %v", name, d.Name, err)
			}
			again := parseRule(d.Path, data, forms, scripts, &p)
			if again == nil {
				t.Fatalf("%s/%s does not read back: %v\n%s", name, d.Name, p, data)
			}
			want, _ := json.Marshal(d.Rule)
			got, _ := json.Marshal(again)
			if string(want) != string(got) {
				t.Errorf("%s/%s changed on the way back:\nwant %s\n got %s\n%s", name, d.Name, want, got, data)
			}
		}
	}
	if n < 10 {
		t.Fatalf("only %d shipped rules to try", n)
	}
}

// A rule written by hand with lookups, a script and every kind of value reads back the same.
func TestRuleYAMLWritesEveryPart(t *testing.T) {
	r := &Rule{Name: "x-rule", RecordType: "change", Timing: TimingBefore, On: []string{EventCreate, EventUpdate}, Order: 5,
		When: `record.priority < 3 && lookups.busy > 0`, OnError: OnErrorSkip,
		Lookups: Lookups{"busy": {Count: "freeze_window", Where: map[string]map[string]*Value{"ends_at": {"gt": {Expr: "now"}}}}},
		Run: []Action{
			{Action: "set", Field: "priority", Value: &Value{Literal: int64(2)}},
			{Action: "set", Field: "title", Value: &Value{Expr: `record.title + "!"`}, When: "true"},
			{Action: "abort", Message: &Value{Literal: "No: it says \"no\""}},
			{Action: "script", Script: "if record.priority == 1:\n    abort(\"busy\")"},
		}}
	data, err := RuleYAML(r)
	if err != nil {
		t.Fatal(err)
	}
	var p Problems
	again := parseRule("rules/x-rule.yaml", data, formSet{}, nil, &p)
	if again == nil {
		t.Fatalf("does not read back: %v\n%s", p, data)
	}
	r.compile()
	want, _ := json.Marshal(r)
	got, _ := json.Marshal(again)
	if string(want) != string(got) {
		t.Errorf("changed on the way back:\nwant %s\n got %s\n%s", want, got, data)
	}
}
