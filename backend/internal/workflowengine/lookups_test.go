package workflowengine_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/expr"
	"github.com/servicelater/servicelater/backend/internal/records"
	"github.com/servicelater/servicelater/backend/internal/workflow"
	"github.com/servicelater/servicelater/backend/internal/workflowengine"
)

// addIncidentFields adds extra fields to the incident form (incident-management's) in its studio layer, as the form
// editor does: servicenow_number (text), sn_reopens (number) and sn_opened (date).
func (w *world) addIncidentFields(t *testing.T) {
	t.Helper()
	override := `kind: form
record_type: incident
fields:
  servicenow_number: { type: text, label: ServiceNow number }
  sn_reopens: { type: number, label: Reopened }
  sn_opened: { type: date, label: Opened in ServiceNow }
layout:
  detail:
    - section: Classification
      fields: [category, subcategory, impact, urgency]
    - section: ServiceNow
      fields: [servicenow_number, sn_reopens, sn_opened]
    - fields: [resolution]
`
	if _, _, err := apps.UpdateStudio(context.Background(), w.pool, apps.StudioUpdate{App: "incident-management", Files: map[string][]byte{"forms/incident.yaml": []byte(override)}}); err != nil {
		t.Fatal(err)
	}
	if err := w.reg.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// incident files an incident with extra fields, as the system, and returns its id and reference.
func (w *world) incident(t *testing.T, title, fields string, group *uuid.UUID) (uuid.UUID, string) {
	t.Helper()
	var id uuid.UUID
	var ref string
	if err := db.WithSystem(context.Background(), w.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(context.Background(), `INSERT INTO tasks (type, title, priority, requester_id, status, state_category, fields, assignment_group_id)
			VALUES ('incident', $1, 3, $2, 'new', 'open', $3::jsonb, $4) RETURNING id, 'INC' || number`, title, w.requester, fields, group).Scan(&id, &ref)
		if err != nil {
			return err
		}
		return dbgen.New(tx).CreateIncident(context.Background(), id)
	}); err != nil {
		t.Fatal(err)
	}
	return id, ref
}

func (w *world) installFiles(t *testing.T, name, perms string, files map[string]string) error {
	t.Helper()
	all := map[string][]byte{"app.yaml": []byte("apiVersion: 1\nname: " + name + "\nversion: 1.0.0\nauthor: t\ndescription: \"Test.\"\npermissions: " + perms + "\n")}
	for f, src := range files {
		all["default/"+f] = []byte(src)
	}
	c, err := (&apps.Bundle{Files: all}).Compile()
	if err != nil {
		return err
	}
	if _, err := apps.Install(context.Background(), w.pool, c, apps.InstallOptions{ApprovePermissions: true}); err != nil {
		return err
	}
	return w.reg.Load(context.Background())
}

const syncFlow = `kind: workflow
name: sync
record_type: incident
start: numbers
steps:
  numbers:
    type: script
    script: |
      return {"vars": {"numbers": ["INC1", "INC3", "INC9"]}}
    next: existing
  existing:
    type: query
    find:
      type: incident
      where:
        fields.servicenow_number: { in: =vars.numbers }
      limit: 100
    next: counts
  counts:
    type: script
    script: |
      return {"vars": {
          "one": count("incident", {"fields.servicenow_number": "INC1"}),
          "not_one": count("incident", {"fields.servicenow_number": {"ne": "INC1"}}),
          "reopened": count("incident", {"fields.sn_reopens": {"gte": 2}}),
          "reopened_text": count("incident", {"fields.sn_reopens": "2"}),
          "opened_before": count("incident", {"fields.sn_opened": {"lt": time.parse_time("2026-03-01T00:00:00Z")}}),
      }}
    next: done
  done:
    type: end
`

// A query step finds records by an extra field of a form another app provides, pairs each record with the value it
// matched, and a script's count() filters on extra fields the same way.
func TestAQueryFindsRecordsByAFormField(t *testing.T) {
	w := setup(t)
	w.addIncidentFields(t)
	refs := map[string]string{}
	for i, f := range []string{
		`{"servicenow_number": "INC1", "sn_reopens": 2, "sn_opened": "2026-01-15"}`,
		`{"servicenow_number": "INC2", "sn_reopens": 0, "sn_opened": "2026-04-01"}`,
		`{"servicenow_number": "INC3", "sn_reopens": 5}`,
	} {
		_, ref := w.incident(t, fmt.Sprintf("Imported %d", i+1), f, nil)
		refs[fmt.Sprintf("INC%d", i+1)] = ref
	}
	if err := w.installFiles(t, "servicenow-sync", housePerms, map[string]string{"workflows/sync.yaml": syncFlow}); err != nil {
		t.Fatal(err)
	}
	id := w.start(t, "servicenow-sync", "sync", w.agent)
	w.settle(t)
	if ex := w.execution(t, id); ex.Status != workflow.Done {
		t.Fatalf("run: %s %s", ex.Status, ex.Error)
	}
	v := w.vars(t, id)
	if v["existing_count"] != float64(2) {
		t.Errorf("found %v, want 2", v["existing_count"])
	}
	got := map[string]string{}
	for _, r := range v["existing_records"].([]any) {
		rec := r.(map[string]any)
		got[rec["fields"].(map[string]any)["servicenow_number"].(string)] = rec["reference"].(string)
		if rec["id"] == "" {
			t.Errorf("no id: %v", rec)
		}
	}
	if len(got) != 2 || got["INC1"] != refs["INC1"] || got["INC3"] != refs["INC3"] {
		t.Errorf("records %v, want INC1 = %s and INC3 = %s", got, refs["INC1"], refs["INC3"])
	}
	// Printer (from setup) has no ServiceNow number: it is "not INC1" too, as a record with an empty column would be.
	for name, want := range map[string]float64{"one": 1, "not_one": 3, "reopened": 2, "reopened_text": 1, "opened_before": 1} {
		if v[name] != want {
			t.Errorf("count %s = %v, want %v", name, v[name], want)
		}
	}
}

// Install checks filters on extra fields against the installed form: a field it does not have, an operator its type
// does not take, a value of the wrong type.
func TestInstallChecksFiltersOnFormFields(t *testing.T) {
	w := setup(t)
	w.addIncidentFields(t)
	flow := func(where string) string {
		return wf("check", "q", "  q:\n    type: query\n    find:\n      type: incident\n      where:\n        "+where+"\n    next: done\n  done:\n    type: end\n")
	}
	if err := w.installFiles(t, "checks", housePerms, map[string]string{"workflows/check.yaml": flow("fields.servicenow_number: { in: =vars.numbers }")}); err != nil {
		t.Fatalf("a field the form has: %v", err)
	}
	for where, want := range map[string]string{
		"fields.nope: { eq: x }":                   `the incident form (from incident-management) has no field "nope"`,
		"fields.servicenow_number: { lt: x }":      "servicenow_number is a text field, which takes eq, ne, in",
		"fields.sn_reopens: { eq: lots }":          "sn_reopens is a number field, which takes a number",
		"fields.sn_opened: { in: =vars.dates }":    "sn_opened is a date field, which takes eq, ne, lt, lte, gt, gte",
		"fields.sn_opened: { gt: soon }":           "sn_opened is a date field, which takes a date",
		"fields.Bad-Name: { eq: x }":               `cannot be filtered by "fields.Bad-Name"`,
		"fields.servicenow_number: { eq: =1 + 1 }": "", // an expression's type is only known when it runs
		"fields.sn_opened: { gte: =now }":          "",
		"fields.sn_reopens: { gt: 2 }":             "",
		"fields.sn_opened: { lt: \"2026-02-01\" }": "",
	} {
		err := w.installFiles(t, "checks", housePerms, map[string]string{"workflows/check.yaml": flow(where)})
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", where, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%s: got %v, want %q", where, err, want)
		}
	}
	// A rule's lookups are checked the same way.
	rule := "kind: rule\nname: dup\nrecord_type: incident\ntiming: before\non: [create]\nlookups:\n  same:\n    count: incident\n    where:\n      fields.nope: { eq: =record.title }\nwhen: lookups.same > 0\nrun:\n  - action: abort\n    message: duplicate\n"
	if err := w.installFiles(t, "checks", housePerms, map[string]string{"rules/dup.yaml": rule}); err == nil || !strings.Contains(err.Error(), `rule dup, lookups.same: where.fields.nope.eq: the incident form (from incident-management) has no field "nope"`) {
		t.Errorf("a rule's lookup: %v", err)
	}
}

// Finding and counting by a form field is as the caller sees: a record routed to a restricted group they are not
// in is neither found nor counted.
func TestFindingByAFormFieldKeepsRowLevelSecurity(t *testing.T) {
	w := setup(t)
	w.addIncidentFields(t)
	var hr uuid.UUID
	if err := db.WithSystem(context.Background(), w.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `INSERT INTO groups (name, restricted) VALUES ('HR cases', true) RETURNING id`).Scan(&hr)
	}); err != nil {
		t.Fatal(err)
	}
	w.incident(t, "Open", `{"servicenow_number": "INC7"}`, nil)
	w.incident(t, "Hidden", `{"servicenow_number": "INC8"}`, &hr)
	if err := w.installFiles(t, "house", housePerms, map[string]string{"workflows/find.yaml": wf("find", "q",
		"  q:\n    type: query\n    find:\n      type: incident\n      where:\n        fields.servicenow_number: { in: \"=['INC7', 'INC8']\" }\n    next: done\n  done:\n    type: end\n")}); err != nil {
		t.Fatal(err)
	}
	rq := w.reg.Workflow("house", "find").Step("q").Find
	var found []uuid.UUID
	var counted int64
	if err := db.WithUser(context.Background(), w.pool, w.agent, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		var err error
		if found, err = workflowengine.Find(context.Background(), q, rq, expr.Input{Now: time.Now(), Record: &expr.Record{}}); err != nil {
			return err
		}
		counted, err = records.Counter(q)(context.Background(), "incident", []expr.Filter{{Field: "fields.servicenow_number", Op: "in", Value: []string{"INC7", "INC8"}}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || counted != 1 {
		t.Errorf("the agent found %d and counted %d, want 1 and 1 (not the HR case)", len(found), counted)
	}
}

const directoryFlow = `kind: workflow
name: who
record_type: incident
start: look
steps:
  look:
    type: script
    script: |
      def person(email):
          p = find_person(email)
          return [p.name, p.email, p.role, p.id] if p else None
      g = find_group("service DESK")
      ana = find_person("ana@x.test")
      return {"vars": {
          "ana": person("ANA@X.test"),
          "unknown": person("nobody@x.test"),
          "gone": person("gone@x.test"),
          "service": person("bot@x.test"),
          "principal": person(vars.get("principal_email", "")),
          "group": [g.name, g.restricted] if g else None,
          "no_group": find_group("No such team") == None,
          "member": in_group("Service Desk", ana.id) if ana else None,
          "not_member": in_group("Service Desk", vars.get("other", "")),
      }}
    next: done
  done:
    type: end
`

// find_person finds active people by email whatever its case, and nobody else; find_group and in_group answer about
// groups. An app sees the directory only when its manifest lists users:read; a person only with users:read.
func TestScriptsFindPeopleAndGroups(t *testing.T) {
	w := setup(t)
	var ana uuid.UUID
	if err := db.WithSystem(context.Background(), w.pool, func(tx pgx.Tx) error {
		ctx := context.Background()
		if err := tx.QueryRow(ctx, `INSERT INTO users (email, name, role) VALUES ('Ana@x.test', 'Ana', 'agent') RETURNING id`).Scan(&ana); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO users (email, name, role, deactivated_at) VALUES ('gone@x.test', 'Gone', 'agent', now())`); err != nil {
			return err
		}
		var bot uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO users (email, name, role) VALUES ('bot@x.test', 'Bot', 'agent') RETURNING id`).Scan(&bot); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO service_accounts (user_id) VALUES ($1)`, bot); err != nil {
			return err
		}
		var desk uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO groups (name, restricted) VALUES ('Service Desk', true) RETURNING id`).Scan(&desk); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO group_members (group_id, user_id) VALUES ($1, $2)`, desk, ana)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	run := func(app, perms string) map[string]any {
		t.Helper()
		if err := w.installFiles(t, app, perms, map[string]string{"workflows/who.yaml": directoryFlow}); err != nil {
			t.Fatal(err)
		}
		var principalEmail string
		if err := w.pool.QueryRow(context.Background(), `SELECT email FROM users WHERE app_name = $1`, app).Scan(&principalEmail); err != nil {
			t.Fatal(err)
		}
		def := w.reg.Workflow(app, "who")
		var id uuid.UUID
		if err := db.WithUser(context.Background(), w.pool, w.agent, func(tx pgx.Tx) (err error) {
			id, err = workflow.Start(context.Background(), dbgen.New(tx), workflow.StartParams{Def: def, RecordID: &w.ticket, UserID: w.agent,
				Vars: map[string]any{"principal_email": principalEmail, "other": w.agent.String()}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		w.settle(t)
		if ex := w.execution(t, id); ex.Status != workflow.Done {
			t.Fatalf("%s: %s %s", app, ex.Status, ex.Error)
		}
		return w.vars(t, id)
	}

	// users:read is a manifest permission like any other: the install plan lists it for approval.
	c, err := (&apps.Bundle{Files: map[string][]byte{
		"app.yaml":                   []byte("apiVersion: 1\nname: directory\nversion: 1.0.0\nauthor: t\ndescription: \"Test.\"\npermissions: [records:read:*, users:read]\n"),
		"default/workflows/who.yaml": []byte(directoryFlow),
	}}).Compile()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apps.Install(context.Background(), w.pool, c, apps.InstallOptions{}); err == nil || !strings.Contains(err.Error(), "users:read") {
		t.Errorf("installing without approving users:read: %v", err)
	}

	v := run("directory", "[records:read:*, users:read]")
	if fmt.Sprint(v["ana"]) != fmt.Sprintf("[Ana Ana@x.test agent %s]", ana) {
		t.Errorf("ana: %v", v["ana"])
	}
	for _, none := range []string{"unknown", "gone", "service", "principal"} {
		if v[none] != nil {
			t.Errorf("%s: %v, want None", none, v[none])
		}
	}
	if fmt.Sprint(v["group"]) != "[Service Desk true]" || v["no_group"] != true || v["member"] != true || v["not_member"] != false {
		t.Errorf("groups: %v %v %v %v", v["group"], v["no_group"], v["member"], v["not_member"])
	}

	// Without users:read in its manifest the app finds nobody, and cannot tell why; groups are everyone's to read.
	v = run("no-directory", "[records:read:*]")
	if v["ana"] != nil || v["member"] != nil || fmt.Sprint(v["group"]) != "[Service Desk true]" {
		t.Errorf("without users:read: ana %v, member %v, group %v", v["ana"], v["member"], v["group"])
	}

	// A person without users:read (an end user saving, in a before rule) finds nobody either.
	var p *expr.User
	if err := db.WithUser(context.Background(), w.pool, w.requester, func(tx pgx.Tx) (err error) {
		p, err = records.ScriptReader(dbgen.New(tx)).Person(context.Background(), "ana@x.test")
		return err
	}); err != nil || p != nil {
		t.Errorf("an end user: %v %v", p, err)
	}
}

// A schedule leaves out a due time while its last run is still going, unless it says overlap: allow; with for_each,
// only the records whose last run is still going.
func TestASlowScheduleDoesNotRunTwiceAtOnce(t *testing.T) {
	w := setup(t)
	slow := func(overlap, forEach string) string {
		return strings.Replace(wf("slow", "nap", "  nap:\n    type: wait\n    for: 3h\n    next: done\n  done:\n    type: end\n"), "start: nap\n",
			"start: nap\nschedule:\n  cron: \"0 * * * *\"\n"+overlap+forEach, 1)
	}
	base := time.Date(2026, 11, 30, 10, 30, 0, 0, time.UTC)
	tick := func(at time.Duration) int {
		t.Helper()
		n, err := w.engine.ScheduleTick(context.Background(), base.Add(at))
		if err != nil {
			t.Fatal(err)
		}
		w.settle(t)
		return n
	}
	w.installWith(t, "house", housePerms, map[string]string{"slow": slow("", "")}, nil)
	tick(0) // the first look notes the time
	if n := tick(31 * time.Minute); n != 1 {
		t.Fatalf("11:00 started %d", n)
	}
	if n := tick(91 * time.Minute); n != 0 {
		t.Errorf("12:00, with the 11:00 run still waiting, started %d", n)
	}
	if n := w.count(t, "SELECT count(*) FROM workflow_executions WHERE workflow = 'slow' AND scheduled_for = $1", base.Add(30*time.Minute)); n != 1 {
		t.Errorf("the run does not carry its due time: %d", n)
	}

	w.installWith(t, "house", housePerms, map[string]string{"slow": slow("  overlap: allow\n", "")}, nil)
	if n := tick(151 * time.Minute); n != 1 {
		t.Errorf("13:00 with overlap: allow started %d", n)
	}

	// for_each: the record whose run is still going is left out, a new one is not.
	w.exec(t, `UPDATE workflow_executions SET status = 'cancelled', finished_at = now() WHERE workflow = 'slow'`)
	w.installWith(t, "house", housePerms, map[string]string{"slow": slow("", "  for_each:\n    type: incident\n    where:\n      state_category: { eq: open }\n")}, nil)
	if n := tick(211 * time.Minute); n != 1 {
		t.Fatalf("14:00 on the one open incident started %d", n)
	}
	w.incident(t, "Another", `{}`, nil)
	if n := tick(271 * time.Minute); n != 1 {
		t.Errorf("15:00 started %d, want 1: only the new incident", n)
	}
}

// Overlap takes skip or allow.
func TestAScheduleOverlapIsSkipOrAllow(t *testing.T) {
	w := setup(t)
	err := w.installFiles(t, "house", housePerms, map[string]string{"workflows/slow.yaml": strings.Replace(wf("slow", "done", "  done:\n    type: end\n"),
		"start: done\n", "start: done\nschedule:\n  cron: \"0 * * * *\"\n  overlap: sometimes\n", 1)})
	if err == nil || !strings.Contains(err.Error(), `overlap "sometimes" is not skip or allow`) {
		t.Errorf("got %v", err)
	}
}
