package api_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type ruleDefBody struct {
	App         string   `json:"app"`
	Name        string   `json:"name"`
	Timing      string   `json:"timing"`
	When        string   `json:"when"`
	Edited      bool     `json:"edited"`
	Shipped     bool     `json:"shipped"`
	YAML        string   `json:"yaml"`
	ShippedYAML string   `json:"shipped_yaml"`
	Override    string   `json:"override"`
	Layers      []string `json:"layers"`
}

const notifyGroupPath = "/api/v1/rules/core-itsm/notify-group"

// The rule editor changes a shipped rule into the studio layer, keeping only what differs, so the app's later changes
// to the rest still arrive; checks change nothing; problems are listed and change nothing; reset gives back the app's.
func TestTheRuleEditorEditsAShippedRule(t *testing.T) {
	h, pool, reg := setupApps(t)
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")

	list := admin.do(h, "GET", "/api/v1/rules?app=core-itsm", "")
	expect(t, list, 200, "listing rules")
	if !strings.Contains(list.Body.String(), `"name":"notify-group"`) || strings.Contains(list.Body.String(), `"app":"incident-management"`) {
		t.Fatalf("the list: %s", list.Body)
	}
	expect(t, agent.do(h, "GET", notifyGroupPath, ""), 200, "an agent reads rules (workflows:read_all)")
	expect(t, agent.do(h, "PUT", notifyGroupPath, `{"yaml":"x: 1"}`), 403, "an agent changing one")

	got := decodeBody[ruleDefBody](t, admin.do(h, "GET", notifyGroupPath, ""))
	if got.Edited || !got.Shipped || got.Timing != "after" || !strings.Contains(got.YAML, "ticket-routed") || got.YAML != got.ShippedYAML {
		t.Fatalf("the shipped rule: %+v", got)
	}

	// Tell the team every time: the when loses its assignee part.
	edited := strings.Replace(got.YAML, "!has(record.assignee_id) &&", "", 1)
	if edited == got.YAML {
		t.Fatalf("nothing to edit in %s", got.YAML)
	}
	edited = strings.Replace(edited, "name: notify-group\n", "", 1) // the name comes from the URL
	body := jsonString(t, map[string]string{"yaml": edited})

	expect(t, admin.do(h, "POST", notifyGroupPath+"/check", body), 200, "checking it")
	if decodeBody[ruleDefBody](t, admin.do(h, "GET", notifyGroupPath, "")).Edited {
		t.Fatal("a check changed the rule")
	}
	broken := jsonString(t, map[string]string{"yaml": strings.Replace(edited, "has(record.assignment_group_id)", "has(record.no_such_field)", 1)})
	refusal(t, admin.do(h, "POST", notifyGroupPath+"/check", broken), 422, "problems", "a check of a rule that does not compile")
	refusal(t, admin.do(h, "PUT", notifyGroupPath, broken), 422, "no_such_field", "saving it")
	refusal(t, admin.do(h, "PUT", notifyGroupPath, jsonString(t, map[string]string{"yaml": "name: other\n" + edited})), 422, "name must be", "a rule renamed in its file")

	w := admin.do(h, "PUT", notifyGroupPath, body)
	expect(t, w, 200, "saving it")
	saved := decodeBody[ruleDefBody](t, w)
	if !saved.Edited || strings.Contains(saved.When, "assignee_id") || !strings.Contains(saved.Override, "when:") ||
		strings.Contains(saved.Override, "template") {
		t.Fatalf("saved: %+v", saved)
	}
	if err := reg.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := reg.Rule("core-itsm", "notify-group"); r == nil || strings.Contains(r.When, "assignee_id") {
		t.Fatalf("installed: %+v", r)
	}
	if l := admin.do(h, "GET", "/api/v1/rules?app=core-itsm", "").Body.String(); !strings.Contains(l, `"name":"notify-group","record_type":"task","timing":"after","on":["create","update"],"order":100,"when":"has(record.assignment_group_id) \u0026\u0026  (!has`) ||
		!strings.Contains(l, `assignment_group_id)","edited":true}`) {
		t.Errorf("the list does not show the edit: %s", l)
	}

	w = admin.do(h, "DELETE", notifyGroupPath+"/edits", "")
	expect(t, w, 200, "resetting it")
	if back := decodeBody[ruleDefBody](t, w); back.Edited || back.YAML != got.YAML {
		t.Fatalf("after reset: %+v", back)
	}
	expect(t, admin.do(h, "DELETE", notifyGroupPath+"/edits", ""), 404, "resetting it again")
}

// A rule can be made here, and removed again; a script action needs scripts:edit as well as rules:edit.
func TestTheRuleEditorCreatesARuleAndGuardsScripts(t *testing.T) {
	h, pool, reg := setupApps(t)
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	const path = "/api/v1/rules/core-itsm/shout-titles"
	rule := `record_type: task
timing: before
on: [create]
run:
  - action: script
    script: |
      update(record, {"title": record.title.upper()})
`
	expect(t, admin.do(h, "GET", path, ""), 404, "before it exists")

	// A key that may edit rules but not scripts.
	key := serviceKey(t, h, admin, "Rules only", "admin", "rules:edit", "workflows:read_all")
	refusal(t, withKey(h, key, "PUT", path, jsonString(t, map[string]string{"yaml": rule})), 403, "scripts:edit", "a script without scripts:edit")
	noScript := strings.Replace(rule, "  - action: script\n    script: |\n      update(record, {\"title\": record.title.upper()})\n", "  - action: set\n    field: priority\n    value: 2\n", 1)
	w := withKey(h, key, "PUT", path, jsonString(t, map[string]string{"yaml": noScript}))
	expect(t, w, 200, "a rule with no script, without scripts:edit")

	w = admin.do(h, "PUT", path, jsonString(t, map[string]string{"yaml": rule}))
	expect(t, w, 200, "the admin adds the script")
	made := decodeBody[ruleDefBody](t, w)
	if !made.Edited || made.Shipped || made.Timing != "before" {
		t.Fatalf("made: %+v", made)
	}
	if err := reg.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reg.Rule("core-itsm", "shout-titles") == nil {
		t.Fatal("it is not installed")
	}
	created := decodeBody[ticket](t, admin.do(h, "POST", "/api/v1/tickets", `{"title":"quiet please"}`))
	if created.Title != "QUIET PLEASE" {
		t.Errorf("the rule did not run: %q", created.Title)
	}
	refusal(t, withKey(h, key, "PUT", path, jsonString(t, map[string]string{"yaml": strings.Replace(rule, "upper()", "lower()", 1)})), 403, "scripts:edit", "changing the script without scripts:edit")

	expect(t, admin.do(h, "DELETE", path+"/edits", ""), 204, "removing it")
	expect(t, admin.do(h, "GET", path, ""), 404, "after it is removed")
}

func jsonString(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The editor's form works on rules as structure: GET gives it, check gives back YAML written by hand as structure,
// and PUT takes it; GET /rules/{app} says what a rule of the app can use.
func TestTheRuleEditorFormWorksOnStructure(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "boss@x.test", "admin")

	ed := decodeBody[struct {
		Rules     []ruleDefBody `json:"rules"`
		Templates []struct {
			Name string `json:"name"`
		} `json:"templates"`
		Actions []struct {
			Name    string   `json:"name"`
			Timings []string `json:"timings"`
		} `json:"actions"`
		RecordTypes []string `json:"record_types"`
		Recipients  []string `json:"recipients"`
	}](t, admin.do(h, "GET", "/api/v1/rules/core-itsm", ""))
	if len(ed.Rules) == 0 || len(ed.Templates) == 0 || len(ed.Actions) != 8 || ed.RecordTypes[0] != "task" || !strings.Contains(strings.Join(ed.Recipients, ","), "mentioned") {
		t.Fatalf("the editor: %+v", ed)
	}

	got := decodeBody[struct {
		Rule map[string]any `json:"rule"`
	}](t, admin.do(h, "GET", notifyGroupPath, ""))
	if got.Rule["timing"] != "after" || got.Rule["modules"] != nil {
		t.Fatalf("the rule as structure: %+v", got.Rule)
	}
	got.Rule["on_error"] = "block"
	w := admin.do(h, "PUT", notifyGroupPath, jsonString(t, map[string]any{"rule": got.Rule}))
	expect(t, w, 200, "saving the structure")
	if saved := decodeBody[ruleDefBody](t, w); strings.TrimSpace(saved.Override) != "on_error: null" {
		t.Errorf("only the change is kept: %q", saved.Override)
	}
	refusal(t, admin.do(h, "PUT", notifyGroupPath, jsonString(t, map[string]any{"rule": got.Rule, "yaml": "x: 1"})), 422, "not both", "both at once")

	checked := decodeBody[struct {
		OK   bool           `json:"ok"`
		Rule map[string]any `json:"rule"`
	}](t, admin.do(h, "POST", "/api/v1/rules/core-itsm/new-one/check", jsonString(t, map[string]string{"yaml": "record_type: incident\ntiming: before\non: [create]\nrun:\n  - action: set\n    field: priority\n    value: 2\n"})))
	if !checked.OK || checked.Rule["name"] != "new-one" || checked.Rule["timing"] != "before" {
		t.Errorf("a check of YAML: %+v", checked)
	}
}

// The editor's tabs convert a rule both ways without compiling it: a rule that does not compile still converts, YAML
// that is not a rule file's shape does not.
func TestARuleConvertsBetweenFormAndYAML(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	src := "kind: rule\nname: x-rule\nrecord_type: incident\ntiming: before\non: [create]\nwhen: record.no_such_field\nrun:\n  - action: set\n    field: priority\n    value: 2\n"
	w := admin.do(h, "POST", "/api/v1/rules/convert", jsonString(t, map[string]string{"yaml": src}))
	expect(t, w, 200, "YAML to structure, though it does not compile")
	got := decodeBody[struct {
		Rule map[string]any `json:"rule"`
	}](t, w)
	if got.Rule["when"] != "record.no_such_field" || got.Rule["order"] != float64(100) {
		t.Fatalf("the structure: %+v", got.Rule)
	}
	w = admin.do(h, "POST", "/api/v1/rules/convert", jsonString(t, map[string]any{"rule": got.Rule}))
	expect(t, w, 200, "and back")
	if back := decodeBody[struct {
		YAML string `json:"yaml"`
	}](t, w); back.YAML != src {
		t.Errorf("the YAML:\n%s\nwant\n%s", back.YAML, src)
	}
	refusal(t, admin.do(h, "POST", "/api/v1/rules/convert", jsonString(t, map[string]string{"yaml": "colour: red\n"})), 422, "colour", "YAML that is not a rule")
}
