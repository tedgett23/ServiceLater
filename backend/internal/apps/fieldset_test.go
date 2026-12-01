package apps

import (
	"strings"
	"testing"
)

const addedFields = `kind: fields
record_type: incident
section: ServiceNow
fields:
  demo_app_number:
    type: text
    label: ServiceNow number
    read_only_when: has(record.fields.demo_app_number)
  demo_app_state:
    type: choice
    label: ServiceNow state
    options: [new, closed]
    visible_when: has(record.fields.demo_app_number)
`

// The rule an import app runs on incidents it does not own: it reads and sets its own added fields.
const addedFieldsRule = `kind: rule
name: mark-imported
record_type: incident
timing: before
on: [create]
when: has(record.fields.demo_app_number)
run:
  - action: set
    field: fields.demo_app_state
    value: new
`

func fieldsApp(set string, more ...string) map[string]string {
	files := map[string]string{
		"app.yaml":                     strings.Replace(goodManifest, "  - records:read:*\n", "  - records:read:*\n  - records:update:incident\n", 1),
		"default/fields/incident.yaml": set,
	}
	for i := 0; i+1 < len(more); i += 2 {
		files[more[i]] = more[i+1]
	}
	return files
}

// An app adds fields to a record type it does not own, and its own rules read and set them, typed.
func TestAnAppAddsFieldsToAnotherAppsType(t *testing.T) {
	c, p := compile(t, fieldsApp(addedFields, "default/rules/mark.yaml", addedFieldsRule))
	if p != nil {
		t.Fatal(p)
	}
	var set *FieldSet
	for _, d := range c.Definitions {
		if d.FieldSet != nil {
			set = d.FieldSet
		}
		if d.Rule != nil && d.Rule.Fields["demo_app_state"] != "text" {
			t.Errorf("the rule keeps the types of the fields it uses: %v", d.Rule.Fields)
		}
	}
	if set == nil || set.RecordType != "incident" || len(set.Fields) != 2 {
		t.Fatalf("the added fields: %+v", set)
	}

	// Laid over a form, they come after its own, in a section of their own, and not on the form for filing.
	base := FormFor("incident")
	merged := WithFieldSets(base, []*FieldSet{set})
	if _, ok := merged.Extra("demo_app_number"); !ok {
		t.Error("the merged form has the added field")
	}
	if last := merged.Detail[len(merged.Detail)-1]; last.Label != "ServiceNow" || strings.Join(last.Fields, ",") != "demo_app_number,demo_app_state" {
		t.Errorf("the added section: %+v", last)
	}
	if strings.Contains(strings.Join(merged.Create, ","), "demo_app") {
		t.Errorf("added fields are not asked when filing unless the set says so: %v", merged.Create)
	}
	if _, ok := base.Extra("demo_app_number"); ok || len(base.Detail) == len(merged.Detail) {
		t.Error("the base form is left as it was")
	}
	set.Create = true
	if merged := WithFieldSets(base, []*FieldSet{set}); !strings.Contains(strings.Join(merged.Create, ","), "demo_app_number") {
		t.Errorf("create: true asks for them when filing: %v", merged.Create)
	}
}

func TestAddedFieldsAreChecked(t *testing.T) {
	with := func(old, new string) string { return strings.Replace(addedFields, old, new, 1) }
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"no prefix":     {fieldsApp(with("demo_app_state:", "state:")), "starts with the app's name, demo_app_ (demo_app_state)"},
		"required":      {fieldsApp(with("    label: ServiceNow number\n", "    label: ServiceNow number\n    required: true\n")), "cannot be required"},
		"required when": {fieldsApp(with("    label: ServiceNow number\n", "    label: ServiceNow number\n    required_when: \"true\"\n")), "cannot be required"},
		"validate":      {fieldsApp(addedFields + "validate:\n  - when: \"true\"\n    error: x\n"), "field validate not found"},
		"no section":    {fieldsApp(with("section: ServiceNow\n", "")), "section: give the heading"},
		"task":          {fieldsApp(with("record_type: incident", "record_type: task")), "adding them to task is not supported"},
		"core name":     {fieldsApp(with("demo_app_state:", "status:")), "have a field of their own called status"},
		"no type":       {fieldsApp(with("    type: text\n", "")), "an extra field needs a type"},
		"bad condition": {fieldsApp(with("has(record.fields.demo_app_number)\n  demo_app_state", "record.fields.colour == 1\n  demo_app_state")), "undefined field 'colour'"},
		"no permission": {map[string]string{"app.yaml": goodManifest, "default/fields/incident.yaml": addedFields}, "needs the records:update:incident permission"},
		"own form too": {fieldsApp(addedFields, "default/forms/incident.yaml",
			"kind: form\nrecord_type: incident\nfields:\n  demo_app_number: { type: text, label: N }\nlayout:\n  create: [title]\n  detail: [{ fields: [demo_app_number] }]\n"),
			"already has a field of that name"},
	} {
		_, p := compile(t, tc.files)
		if p == nil || !strings.Contains(p.Error(), tc.want) {
			t.Errorf("%s: want %q in %v", name, tc.want, p)
		}
	}
}

// A filter on a field another app's form has is left for the install to check, even in an app that adds fields to
// the same type (its stand-in form has only its own).
func TestFiltersOnTheOwnersFieldsWaitForTheInstall(t *testing.T) {
	rule := `kind: rule
name: count-hardware
record_type: incident
timing: before
on: [create]
lookups:
  hardware: { count: incident, where: { fields.category: { eq: hardware } } }
when: lookups.hardware > 100
run:
  - action: abort
    message: Too many.
`
	c, p := compile(t, fieldsApp(addedFields, "default/rules/count.yaml", rule))
	if p != nil {
		t.Fatal(p)
	}
	if len(c.FormFieldFilters) != 1 || c.FormFieldFilters[0].Field != "fields.category" {
		t.Errorf("the filter on the owner's field is checked at install: %+v", c.FormFieldFilters)
	}
	// One on its own added field is checked here.
	own := strings.Replace(rule, "fields.category: { eq: hardware }", "fields.demo_app_number: { gt: 1 }", 1)
	if _, p := compile(t, fieldsApp(addedFields, "default/rules/count.yaml", own)); p == nil || !strings.Contains(p.Error(), "demo_app_number") {
		t.Errorf("a filter its own text field cannot take: %v", p)
	}
}

// A workflow step may set a field of the form another app provides; compiling leaves its type to the install.
func TestAWorkflowSetsTheOwnersFieldAtInstall(t *testing.T) {
	wf := `kind: workflow
name: classify
record_type: incident
start: set
steps:
  set:
    type: record.update
    set:
      fields.category: hardware
      fields.demo_app_number: "=record.title"
    next: done
  done:
    type: end
`
	c, p := compile(t, fieldsApp(addedFields, "default/workflows/classify.yaml", wf))
	if p != nil {
		t.Fatal(p)
	}
	if got := strings.Join(c.Deferred["incident"], ","); got != "category" {
		t.Errorf("deferred: %v (its own added field is typed already)", c.Deferred)
	}
}
