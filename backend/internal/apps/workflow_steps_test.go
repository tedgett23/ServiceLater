package apps

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const stepsManifest = "apiVersion: 1\nname: test-app\nversion: 1.0.0\nauthor: t\ndescription: \"Test app.\"\n" +
	"permissions: [records:read:*, \"http:api.example.com\", \"http:*.example.org\"]\nconfig:\n  - { key: token, label: API token, type: secret }\n"

const childWorkflow = "kind: workflow\nname: child\nrecord_type: incident\nstart: e\nsteps:\n  e:\n    type: end\n"

func stepsApp(workflow string, more ...string) map[string]string {
	files := map[string]string{"app.yaml": stepsManifest, "default/workflows/child.yaml": childWorkflow, "default/workflows/main.yaml": workflow}
	for i := 0; i+1 < len(more); i += 2 {
		files[more[i]] = more[i+1]
	}
	return files
}

func flow(steps string, header ...string) string {
	return "kind: workflow\nname: main\nrecord_type: incident\nstart: s\n" + strings.Join(header, "") + "steps:\n" + steps + "  done:\n    type: end\n"
}

const everyStep = "  s:\n    type: query\n    find:\n      type: incident\n      where:\n        state_category: { eq: open }\n        created_at: { lt: =now }\n      limit: 50\n    next: each\n" +
	"  each:\n    type: foreach\n    workflow: child\n    items: =vars.s_ids\n    each: record\n    parallel: 3\n    keep_going: true\n    inputs:\n      why: sweep\n    timeout: 2h\n    on_timeout: done\n    next: one\n" +
	"  one:\n    type: subflow\n    workflow: child\n    record: =record.id\n    next: call\n    on_error: done\n" +
	"  call:\n    type: http.request\n    method: POST\n    url: https://api.example.com/v1/items\n    headers:\n      X-Source: servicelater\n" +
	"    body: '={\"title\": record.title}'\n    secret: token\n    auth: header\n    auth_header: X-Api-Key\n    retries: 2\n    timeout: 15s\n    next: file\n    on_error: done\n" +
	"  file:\n    type: record.create\n    record_type: work_task\n    title: Follow up\n    group: Service Desk\n    parent: =record.id\n    fields:\n      note: =record.title\n    next: tell\n" +
	"  tell:\n    type: notify\n    template: heads-up\n    recipients: [requester, \"=[record.requester_id]\"]\n    next: again\n" +
	"  again:\n    type: repeat\n    vars:\n      cursor: '={\"after\": record.title}'\n    max: 50\n"

// Every new step, and a schedule, compile; written back out they read the same.
func TestTheNewStepsCompileAndWriteBack(t *testing.T) {
	c, p := compile(t, stepsApp(flow(everyStep, "schedule:\n  cron: \"0 8 * * 1-5\"\n  timezone: Europe/London\n  for_each:\n    type: incident\n    where:\n      state_category: { eq: open }\n"+
		"webhook:\n  secret: token\n  auth: hmac\n  signature_header: X-Hub-Signature-256\n  dedupe_header: X-GitHub-Delivery\n"),
		"default/notifications/heads-up.yaml", "kind: notification\nname: heads-up\ntitle: Look\n"))
	if p != nil {
		t.Fatal(p)
	}
	for _, d := range c.Definitions {
		if d.Workflow == nil || d.Workflow.Name != "main" {
			continue
		}
		for _, st := range d.Workflow.Steps {
			if err := st.Err(); err != nil {
				t.Errorf("step %s: %v", st.ID, err)
			}
		}
		if got := d.Workflow.Schedule.Next(mustTime("2026-11-20T09:00:00Z")); got.UTC().Format("2006-01-02T15:04") != "2026-11-23T08:00" {
			t.Errorf("the next run after Friday 9:00: %v", got)
		}
		data, err := WorkflowYAML(d.Workflow, false)
		if err != nil {
			t.Fatal(err)
		}
		var p Problems
		again := parseWorkflow(d.Path, data, formSet{}, nil, &p)
		if again == nil {
			t.Fatalf("does not read back: %v\n%s", p, data)
		}
		again.Fields = d.Workflow.Fields
		want, _ := json.Marshal(d.Workflow)
		got, _ := json.Marshal(again)
		if string(want) != string(got) {
			t.Errorf("changed on the way back:\nwant %s\n got %s", want, got)
		}
	}
}

func TestNewStepMistakesFailTheInstall(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"no such workflow":      {stepsApp(flow("  s:\n    type: subflow\n    workflow: nope\n    next: done\n")), `there is no workflow "nope" in this app`},
		"calls itself":          {stepsApp(flow("  s:\n    type: subflow\n    workflow: main\n    next: done\n")), "runs itself through its subflows"},
		"foreach without items": {stepsApp(flow("  s:\n    type: foreach\n    workflow: child\n    next: done\n")), "foreach needs items"},
		"too parallel":          {stepsApp(flow("  s:\n    type: foreach\n    workflow: child\n    items: '[1]'\n    parallel: 50\n    next: done\n")), "parallel must be 1 to 10"},
		"unlisted host":         {stepsApp(flow("  s:\n    type: http.request\n    method: GET\n    url: https://evil.example.com/x\n    next: done\n")), "evil.example.com is not a host this app may call"},
		"undeclared secret":     {stepsApp(flow("  s:\n    type: http.request\n    method: GET\n    url: https://api.example.com/x\n    secret: other\n    auth: bearer\n    next: done\n")), `declares no secret "other"`},
		"bad method":            {stepsApp(flow("  s:\n    type: http.request\n    method: FETCH\n    url: https://api.example.com/x\n    next: done\n")), "method must be one of"},
		"body on GET":           {stepsApp(flow("  s:\n    type: http.request\n    method: GET\n    url: https://api.example.com/x\n    body: hi\n    next: done\n")), "http.request does not take body"},
		"long timeout":          {stepsApp(flow("  s:\n    type: http.request\n    method: GET\n    url: https://api.example.com/x\n    timeout: 2m\n    next: done\n")), "timeout must be between 1s and 30s"},
		"query field":           {stepsApp(flow("  s:\n    type: query\n    find:\n      type: incident\n      where:\n        title: { eq: x }\n    next: done\n")), `cannot be filtered by "title"`},
		"query type":            {stepsApp(flow("  s:\n    type: query\n    find:\n      type: freeze_window\n    next: done\n")), "is not a record type that can be found"},
		"no template":           {stepsApp(flow("  s:\n    type: notify\n    template: nope\n    recipients: [assignee]\n    next: done\n")), `no notification template "nope"`},
		"bad recipient":         {stepsApp(flow("  s:\n    type: notify\n    template: x\n    recipients: [everyone]\n    next: done\n")), `"everyone" is not a recipient`},
		"bad cron":              {stepsApp(flow("  s:\n    type: set\n    vars:\n      x: 1\n    next: done\n", "schedule:\n  cron: \"every day\"\n")), "schedule: cron"},
		"bad zone":              {stepsApp(flow("  s:\n    type: set\n    vars:\n      x: 1\n    next: done\n", "schedule:\n  cron: \"0 8 * * *\"\n  timezone: Mars/Olympus\n")), "is not a time zone"},
		"webhook auth":          {stepsApp(flow("  s:\n    type: end\n", "webhook:\n  secret: token\n  auth: basic\n")), "webhook: auth must be token"},
		"webhook secret":        {stepsApp(flow("  s:\n    type: wait\n    for: 1m\n    next: done\n", "webhook:\n  secret: other\n  auth: token\n")), `webhook: the app declares no secret "other"`},
		"webhook no secret":     {stepsApp(flow("  s:\n    type: end\n", "webhook:\n  auth: token\n")), "webhook: secret is required"},
		"webhook header":        {stepsApp(flow("  s:\n    type: end\n", "webhook:\n  secret: token\n  auth: hmac\n  signature_header: \"X Sig\"\n")), "is not a header name"},
		"webhook token header":  {stepsApp(flow("  s:\n    type: end\n", "webhook:\n  secret: token\n  auth: token\n  signature_header: X-Sig\n")), "only for auth: hmac"},
		"webhook on authz":      {stepsApp(flow("  s:\n    type: end\n", "webhook:\n  secret: token\n  auth: hmac\n  signature_header: authorization\n")), "cannot be Authorization"},
		"repeat with next":      {stepsApp(flow("  s:\n    type: repeat\n    next: done\n")), "repeat does not take next"},
		"repeat sets iteration": {stepsApp(flow("  s:\n    type: repeat\n    vars:\n      iteration: 1\n")), "vars.iteration is the pass number"},
		"repeat too many":       {stepsApp(flow("  s:\n    type: repeat\n    max: 2000000\n")), "max must be between 1 and 1000000"},
		"bad host permission":   {map[string]string{"app.yaml": strings.Replace(stepsManifest, "http:api.example.com", "http:https://x", 1)}, "is not a host to allow"},
	} {
		_, p := compile(t, tc.files)
		if p == nil || !strings.Contains(p.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", name, tc.want, p)
		}
	}
}

func TestHostsAreMatched(t *testing.T) {
	hosts := HTTPHosts([]string{"records:read:*", "http:api.example.com", "http:*.example.org"})
	for host, want := range map[string]bool{"api.example.com": true, "API.example.com": true, "x.example.com": false, "a.example.org": true,
		"b.a.example.org": true, "example.org": false, "evilexample.org": false} {
		if HostAllowed(hosts, host) != want {
			t.Errorf("%s: want %v", host, want)
		}
	}
	if AppSecretName("change-management", "Api-Token") != "apps.change_management.api_token" {
		t.Error(AppSecretName("change-management", "Api-Token"))
	}
}

func mustTime(s string) time.Time {
	out, _ := time.Parse(time.RFC3339, s)
	return out
}

const codeForm = "kind: form\nrecord_type: incident\nfields:\n  code: { type: text, label: Code }\n  weight: { type: number, label: Weight }\n" +
	"layout:\n  create: [title, code, weight]\n  detail:\n    - fields: [code, weight]\n"

// A query on an extra field of the app's own form is checked while it compiles: the field must be there, and the
// operator and value must suit its type. One on another app's form is left for the install (FormFieldFilters).
func TestQueriesOnFormFieldsAreCheckedAgainstTheForm(t *testing.T) {
	query := func(where string) string {
		return flow("  s:\n    type: query\n    find:\n      type: incident\n      where:\n        " + where + "\n    next: done\n")
	}
	c, p := compile(t, stepsApp(query("fields.code: { in: =vars.codes }"), "default/forms/incident.yaml", codeForm))
	if p != nil {
		t.Fatal(p)
	}
	if len(c.FormFieldFilters) != 0 {
		t.Errorf("its own form's fields left for the install: %+v", c.FormFieldFilters)
	}
	for where, want := range map[string]string{
		"fields.nope: { eq: x }":     `the incident form (from this app) has no field "nope"`,
		"fields.code: { gt: x }":     "code is a text field, which takes eq, ne, in",
		"fields.weight: { gt: 2 }":   "",
		"fields.weight: { eq: two }": "weight is a number field, which takes a number",
		"fields.code: { eq: true }":  "takes text or a number",
	} {
		_, p := compile(t, stepsApp(query(where), "default/forms/incident.yaml", codeForm))
		switch {
		case want == "" && p != nil:
			t.Errorf("%s: %v", where, p)
		case want != "" && (p == nil || !strings.Contains(p.Error(), want)):
			t.Errorf("%s: got %v, want %q", where, p, want)
		}
	}
	// Without the form, the install checks it; the query keeps the filter, and lists the field for its result.
	c, p = compile(t, stepsApp(query("fields.servicenow_number: { eq: INC1 }")))
	if p != nil {
		t.Fatal(p)
	}
	if len(c.FormFieldFilters) != 1 || c.FormFieldFilters[0].Field != "fields.servicenow_number" || c.FormFieldFilters[0].Literal != "INC1" {
		t.Errorf("left for the install: %+v", c.FormFieldFilters)
	}
	for _, d := range c.Definitions {
		if d.Workflow != nil && d.Workflow.Name == "main" {
			if got := d.Workflow.Step("s").Find.FormFields(); len(got) != 1 || got[0] != "servicenow_number" {
				t.Errorf("FormFields: %v", got)
			}
		}
	}
}

// A schedule's overlap is written back out, so the builder keeps it.
func TestAScheduleKeepsItsOverlap(t *testing.T) {
	c, p := compile(t, stepsApp(flow("  s:\n    type: set\n    vars:\n      x: 1\n    next: done\n", "schedule:\n  cron: \"0 * * * *\"\n  overlap: allow\n")))
	if p != nil {
		t.Fatal(p)
	}
	for _, d := range c.Definitions {
		if d.Workflow != nil && d.Workflow.Name == "main" {
			data, err := WorkflowYAML(d.Workflow, false)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), "overlap: allow") || d.Workflow.Schedule.SkipsOverlap() {
				t.Errorf("overlap lost:\n%s", data)
			}
		}
	}
}

// A step's created_at and at are written back out, so the builder keeps them; a misplaced one is refused.
func TestStepTimesRoundTrip(t *testing.T) {
	manifest := strings.Replace(stepsManifest, "records:read:*,", "records:read:*, records:create:incident, records:backdate:incident,", 1)
	steps := "  s:\n    type: record.create\n    record_type: incident\n    title: Imported\n    created_at: \"2026-03-02T09:00:00Z\"\n    next: u\n" +
		"  u:\n    type: record.update\n    set:\n      priority: 2\n    at: =vars.when\n    next: m\n" +
		"  m:\n    type: record.transition\n    to: resolved\n    at: \"2026-03-03T12:00:00Z\"\n    next: done\n"
	files := stepsApp(flow(steps))
	files["app.yaml"] = manifest
	c, p := compile(t, files)
	if p != nil {
		t.Fatal(p)
	}
	for _, d := range c.Definitions {
		if d.Workflow != nil && d.Workflow.Name == "main" {
			data, err := WorkflowYAML(d.Workflow, false)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"created_at: \"2026-03-02T09:00:00Z\"", "at: \"=vars.when\"", "at: \"2026-03-03T12:00:00Z\""} {
				if !strings.Contains(string(data), want) {
					t.Errorf("%s lost:\n%s", want, data)
				}
			}
		}
	}
	bad := stepsApp(flow("  s:\n    type: set\n    vars:\n      x: 1\n    at: \"2026-03-02T09:00:00Z\"\n    next: done\n"))
	bad["app.yaml"] = manifest
	if _, p := compile(t, bad); p == nil || !strings.Contains(p.Error(), "at") {
		t.Errorf("at on a set step: %v", p)
	}
}

// What starts a workflow: rules and SLAs that start it, workflows that call it, catalog items that order it.
func TestStartersOfAWorkflow(t *testing.T) {
	defs := []Definition{
		{Workflow: &Workflow{Name: "parent", Steps: []Step{{ID: "each", Type: StepForeach, Workflow: "child"}, {ID: "call", Type: StepSubflow, Workflow: "other"}}}},
		{Rule: &Rule{Name: "on-create", Run: []Action{{Action: "workflow.start", Workflow: "child"}}}},
		{Rule: &Rule{Name: "unrelated", Run: []Action{{Action: "workflow.start", Workflow: "other"}}}},
		{CatalogItem: &CatalogItem{Name: "laptop", Label: "Laptop", Workflow: "child"}},
	}
	got := StartersOf(defs, "child")
	if len(got) != 3 || got[0] != (Starter{Kind: "workflow", Name: "parent", Step: "each"}) || got[1] != (Starter{Kind: "rule", Name: "on-create"}) ||
		got[2] != (Starter{Kind: "catalog_item", Name: "laptop", Label: "Laptop"}) {
		t.Errorf("starters: %+v", got)
	}
	if got := StartersOf(defs, "nobody"); len(got) != 0 {
		t.Errorf("none: %+v", got)
	}
}
