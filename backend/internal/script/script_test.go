package script_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/servicelater/servicelater/backend/internal/expr"
	"github.com/servicelater/servicelater/backend/internal/script"
)

type fakeReader map[string][]*expr.Record

func (f fakeReader) Children(_ context.Context, parent string, open bool) ([]*expr.Record, error) {
	var out []*expr.Record
	for _, r := range f[parent] {
		if !open || r.StateCategory == "open" {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f fakeReader) Get(_ context.Context, ref string) (*expr.Record, error) {
	for _, list := range f {
		for _, r := range list {
			if r.Reference == ref || r.ID == ref {
				return r, nil
			}
		}
	}
	return nil, nil
}

// The fake directory: one person and one group, with her in it.
func (f fakeReader) Person(_ context.Context, email string) (*expr.User, error) {
	if strings.EqualFold(email, "ana@x.test") {
		return &expr.User{ID: "u1", Name: "Ana", Email: "ana@x.test", Role: "agent"}, nil
	}
	return nil, nil
}

func (f fakeReader) Group(_ context.Context, name string) (*expr.Group, error) {
	if strings.EqualFold(name, "Service Desk") {
		return &expr.Group{ID: "g1", Name: "Service Desk", Restricted: true}, nil
	}
	return nil, nil
}

func (f fakeReader) Row(context.Context, string, string) (*expr.Row, error) { return nil, nil }

func (f fakeReader) FindRow(_ context.Context, table, name string) (*expr.Row, error) {
	if table == "companies" && strings.EqualFold(name, "Acme") {
		return &expr.Row{ID: "row-1", Name: "Acme", Fields: map[string]any{"it_group": "g-1"}}, nil
	}
	return nil, nil
}

func (f fakeReader) Organization(_ context.Context, id string) (*expr.Row, error) {
	if id == "org-1" {
		return &expr.Row{ID: "org-1", Name: "Acme", Fields: map[string]any{"customers_managers": "g-2"}}, nil
	}
	return nil, nil
}

func (f fakeReader) FindOrganization(ctx context.Context, name string) (*expr.Row, error) {
	if strings.EqualFold(name, "Acme") {
		return f.Organization(ctx, "org-1")
	}
	return nil, nil
}

func (f fakeReader) InGroup(_ context.Context, name, userID string) (bool, error) {
	return strings.EqualFold(name, "Service Desk") && userID == "u1", nil
}

func run(t *testing.T, src string, env script.Env) (*script.Result, error) {
	t.Helper()
	p, err := script.Compile(src, nil)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return p.Run(context.Background(), env)
}

var request = &expr.Record{ID: "r1", Reference: "REQ1", Title: "New laptop", Status: "open", Fields: map[string]any{"model": "x1"}}

// A script loops over records and asks for changes; nothing is changed by the script itself.
func TestAScriptAsksForChanges(t *testing.T) {
	reader := fakeReader{"r1": {
		{ID: "t1", Reference: "TASK1", StateCategory: "open"},
		{ID: "t2", Reference: "TASK2", StateCategory: "done"},
		{ID: "t3", Reference: "TASK3", StateCategory: "open"},
	}}
	res, err := run(t, `
closed = []
for task in children(record, open=True):
    update(task, {"status": "cancelled", "priority": 2}, comment="The request was withdrawn.")
    closed.append(task.reference)
print("closed", len(closed), "for", record.fields["model"])
if not closed:
    return {"next": "nothing_open"}
return {"vars": {"closed": closed}, "next": "done"}
`, script.Env{Record: request, Reader: reader, Allow: script.Allow{Others: true, Comments: true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Updates) != 2 || res.Updates[0].Record != "t1" || res.Updates[0].Status != "cancelled" ||
		res.Updates[0].Fields["priority"] != int64(2) || res.Updates[1].Comment != "The request was withdrawn." {
		t.Errorf("updates: %+v", res.Updates)
	}
	if res.Next != "done" || len(res.Vars["closed"].([]any)) != 2 || res.Printed[0] != "closed 2 for x1" {
		t.Errorf("result: %+v", res)
	}
}

// Mistakes are found when the script is compiled, with the script's own line numbers.
func TestMistakesAreFoundWhenCompiling(t *testing.T) {
	for src, want := range map[string]string{
		"x = 1\nupate(record, {})":      "line 2: undefined: upate",
		"for x in [1]\n    pass":        "want ':'",
		"load('a.star', 'b')":           "this app has no script file a.star",
		"":                              "the script is empty",
		strings.Repeat("x = 1\n", 5000): "longer than",
	} {
		_, err := script.Compile(src, nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.30q: want %q, got %v", src, want, err)
		}
	}
}

// A run is bounded: endless loops and slow scripts stop with a reason; errors say on which line.
func TestRunsAreBoundedAndErrorsHaveLines(t *testing.T) {
	_, err := run(t, "while True:\n    pass", script.Env{Limits: script.Limits{Steps: 10_000, Time: time.Second}})
	if err == nil || !strings.Contains(err.Error(), "more than 10000 steps") {
		t.Errorf("an endless loop: %v", err)
	}
	_, err = run(t, "x = 1\ny = x + 'a'", script.Env{})
	var se *script.Error
	if !errors.As(err, &se) || se.Line != 2 {
		t.Errorf("a runtime error: %#v", err)
	}
	_, err = run(t, "abort('Not on a Friday')", script.Env{Allow: script.Allow{Abort: true}})
	var ab *script.Abort
	if !errors.As(err, &ab) || ab.Message != "Not on a Friday" {
		t.Errorf("abort: %#v", err)
	}
}

// What a script may ask for depends on where it runs: a before rule changes only its own record.
func TestWhatAScriptMayDoDependsOnWhereItRuns(t *testing.T) {
	before := script.Env{Record: request, Reader: fakeReader{}, Allow: script.Allow{Own: true, Abort: true}}
	res, err := run(t, `update(record, {"title": record.title.upper()})`, before)
	if err != nil || res.Updates[0].Fields["title"] != "NEW LAPTOP" {
		t.Errorf("own record: %v %+v", err, res)
	}
	for src, want := range map[string]string{
		`comment(record, "hi")`:                          "comment() is not available here",
		`update("TASK9", {"title": "x"})`:                "there is no record TASK9",
		`abort("x") if False else update({"id": 1}, {})`: "give a record",
	} {
		if _, err := run(t, src, before); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", src, want, err)
		}
	}
	if _, err := run(t, `update("t1", {"title": "x"})`, script.Env{Record: request, Reader: fakeReader{"r1": {{ID: "t1", Reference: "TASK1"}}}, Allow: script.Allow{Own: true}}); err == nil ||
		!strings.Contains(err.Error(), "only change the record this runs for") {
		t.Errorf("another record from a before rule: %v", err)
	}
	if _, err := run(t, `return {"vars": 1}`, script.Env{}); err == nil || !strings.Contains(err.Error(), "vars must be a dict") {
		t.Errorf("a bad result: %v", err)
	}
}

// count() runs a lookup through the caller, as rules' lookups do.
func TestCount(t *testing.T) {
	var got []expr.Filter
	env := script.Env{Count: func(_ context.Context, target string, f []expr.Filter) (int64, error) {
		got = f
		return 3, nil
	}}
	res, err := run(t, `return {"vars": {"n": count("tasks", {"status": "open", "priority": {"lte": 2}})}}`, env)
	if err != nil || res.Vars["n"] != int64(3) || len(got) != 2 {
		t.Errorf("count: %v %+v %+v", err, res, got)
	}
}

var appFiles = map[string]string{
	"requests.star": `load("text.star", "sentence")

def cancel_open(record, reason):
    """Cancel the open records under one, each with a note."""
    done = []
    for task in children(record, open=True):
        update(task, {"status": "cancelled"}, comment=sentence(reason))
        done.append(task.reference)
    return done

def _private():
    pass

def broken(record):
    return record.title + 1
`,
	"text.star": `def sentence(s):
    return s[0].upper() + s[1:] + "."
`,
	"loop_a.star": `load("loop_b.star", "b")
def a():
    pass
`,
	"loop_b.star": `load("loop_a.star", "a")
def b():
    pass
`,
}

// Functions in the app's script files are loaded by an inline script and called from it; their changes join the run's.
func TestScriptFilesAreLoadedAndCalled(t *testing.T) {
	p, err := script.Compile("load(\"requests.star\", \"cancel_open\")\n\ndone = cancel_open(record, \"the request was withdrawn\")\nreturn {\"vars\": {\"done\": done}}", appFiles)
	if err != nil {
		t.Fatal(err)
	}
	reader := fakeReader{"r1": {{ID: "t1", Reference: "TASK1", StateCategory: "open"}, {ID: "t2", Reference: "TASK2", StateCategory: "done"}}}
	res, err := p.Run(context.Background(), script.Env{Record: request, Reader: reader, Allow: script.Allow{Others: true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Updates) != 1 || res.Updates[0].Comment != "The request was withdrawn." || len(res.Vars["done"].([]any)) != 1 {
		t.Errorf("result: %+v", res)
	}
	if got := script.Files("load(\"requests.star\", \"cancel_open\")\nx = 1", appFiles); strings.Join(got, ",") != "requests.star,text.star" {
		t.Errorf("files it needs: %v", got)
	}

	// A mistake inside a file says both where the script called it and where in the file it went wrong.
	p, err = script.Compile("load(\"requests.star\", \"broken\")\nbroken(record)", appFiles)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Run(context.Background(), script.Env{Record: request})
	var se *script.Error
	if !errors.As(err, &se) || se.Line != 2 || se.File != "requests.star" || se.FileLine != 15 {
		t.Errorf("an error in a file: %#v", err)
	}
}

// Loads are checked when the script compiles: only this app's files, only names they define, and no loops.
func TestLoadsAreChecked(t *testing.T) {
	for src, want := range map[string]string{
		`load("nope.star", "x")`:                       "this app has no script file nope.star",
		`load("requests.star", "cancel_all")`:          "requests.star defines no cancel_all",
		`load("@other//requests.star", "x")`:           "only this app's script files can be loaded",
		`load("loop_a.star", "a")`:                     "load each other in a loop",
		"x = 1\nload(\"requests.star\", \"_private\")": "load",
	} {
		_, err := script.Compile(src, appFiles)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", src, want, err)
		}
	}
	if err := script.CheckFile("Bad.star", "x = 1"); err == nil || !strings.Contains(err.Error(), "not a script file name") {
		t.Errorf("a bad file name: %v", err)
	}
	if err := script.CheckFile("ok.star", "def f(:\n    pass"); err == nil || !strings.Contains(err.Error(), "ok.star line 1") {
		t.Errorf("a file's syntax error: %v", err)
	}
}

// find_person, find_group and in_group answer from the reader, None (or False) when it finds nothing, and are not
// there where other records cannot be read.
func TestScriptsFindPeopleAndGroups(t *testing.T) {
	env := script.Env{Reader: fakeReader{}, Limits: script.RunLimits}
	res, err := run(t, `
p = find_person("ANA@x.test")
g = find_group("service desk")
return {"vars": {
    "person": [p.id, p.name, p.email, p.role],
    "group": [g.id, g.name, g.restricted],
    "member": in_group("Service Desk", p.id),
    "not_member": in_group("Service Desk", "u2"),
    "nobody": find_person("nobody@x.test") == None,
    "no_group": find_group("Nope") == None,
}}`, env)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"person": []any{"u1", "Ana", "ana@x.test", "agent"}, "group": []any{"g1", "Service Desk", true},
		"member": true, "not_member": false, "nobody": true, "no_group": true,
	}
	if !reflect.DeepEqual(res.Vars, want) {
		t.Errorf("vars: %#v", res.Vars)
	}
	for _, src := range []string{`find_person("ana@x.test")`, `find_group("x")`, `in_group("x", "u1")`} {
		_, err := run(t, src, script.Env{Limits: script.RunLimits})
		if err == nil || !strings.Contains(err.Error(), "is not available here") {
			t.Errorf("%s without a reader: %v", src, err)
		}
	}
	// The script checker knows them, so the editor does not call them undefined.
	if _, err := script.Compile(`return find_person("a") and find_group("b") and in_group("b", "c")`, nil); err != nil {
		t.Errorf("compiling: %v", err)
	}
}

// update()'s at= says when a change happened, as RFC 3339 text; anything else is refused, and so is giving one where
// changes happen with the save they belong to (a before rule).
func TestUpdateSaysWhenItHappened(t *testing.T) {
	env := script.Env{Reader: fakeReader{"p": {{ID: "t1", Reference: "INC1"}}}, Limits: script.RunLimits, Allow: script.Allow{Own: true, Others: true}}
	res, err := run(t, `update("INC1", {"status": "resolved"}, at="2026-03-03T12:00:00Z")
update("INC1", {"status": "closed"})`, env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Updates) != 2 || res.Updates[0].At == nil || !res.Updates[0].At.Equal(time.Date(2026, 3, 3, 12, 0, 0, 0, time.UTC)) || res.Updates[1].At != nil {
		t.Errorf("updates: %+v", res.Updates)
	}
	if _, err := run(t, `update("INC1", {"status": "resolved"}, at="3 March")`, env); err == nil || !strings.Contains(err.Error(), "RFC 3339") {
		t.Errorf("a time that is not RFC 3339: %v", err)
	}
	before := script.Env{Record: &expr.Record{ID: "r1"}, Limits: script.BeforeLimits, Allow: script.Allow{Own: true, Abort: true}}
	if _, err := run(t, `update(record, {"priority": 2}, at="2026-03-03T12:00:00Z")`, before); err == nil || !strings.Contains(err.Error(), "before rule") {
		t.Errorf("at= in a before rule: %v", err)
	}
}

// create() files records in a workflow step, in order, and hands back what update() and parent= take; nowhere else.
func TestCreateAsksForRecords(t *testing.T) {
	env := script.Env{Now: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Allow: script.Allow{Others: true, Create: true},
		Initial: func(string) string { return "submitted" }}
	res, err := run(t, `
req = create("request", "A desk", created_at="2026-02-01T09:00:00Z", fields={"servicenow_sync_number": "RITM1"})
task = create("work_task", "Deliver it", parent=req)
update(task, {"status": "done"})
update("new:1", {"title": "A standing desk"})
return {"vars": {"status": req.status, "ref": req.reference, "when": str(req.updated_at.unix)}}
`, env)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Creates) != 2 || res.Creates[1].Parent != "new:1" || res.Creates[0].Fields["servicenow_sync_number"] != "RITM1" ||
		res.Creates[0].CreatedAt == nil || !res.Creates[0].CreatedAt.Equal(time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("creates: %+v", res.Creates)
	}
	if len(res.Updates) != 2 || res.Updates[0].Record != "new:2" || res.Updates[0].Status != "done" || res.Updates[1].Record != "new:1" {
		t.Errorf("updates: %+v", res.Updates)
	}
	if res.Vars["status"] != "submitted" || res.Vars["ref"] != "" || res.Vars["when"] != "1769936400" {
		t.Errorf("what create() returned: %v", res.Vars)
	}
	for _, src := range []string{`update("new:7", {"title": "x"})`, `create("", "x")`} {
		if _, err := run(t, src, env); err == nil {
			t.Errorf("%s: no error", src)
		}
	}
	// A rule's script may not file records.
	if _, err := run(t, `create("incident", "x")`, script.Env{Allow: script.Allow{Others: true}}); err == nil || !strings.Contains(err.Error(), "only available in a workflow") {
		t.Errorf("create() in a rule: %v", err)
	}
}

// row() and find_row() read an app's table; share() asks for a record to be shared with a group, applied by the
// caller after the run, and only where comments may be made (never in a before rule).
func TestScriptsReadRowsAndShare(t *testing.T) {
	rec := &expr.Record{ID: "r1", Reference: "INC1"}
	env := script.Env{Reader: fakeReader{}, Record: rec, Limits: script.RunLimits, Allow: script.Allow{Own: true, Comments: true}}
	res, err := run(t, `
c = find_row("companies", "acme")
if c:
    share(record, c.fields["it_group"], access="work")
    share(record, "Acme managers")
    share(record, "Old group", access=None)
return {"vars": {"name": c.name, "none": find_row("companies", "Globex") == None, "row": row("companies", "x") == None}}`, env)
	if err != nil {
		t.Fatal(err)
	}
	want := []script.Share{{Record: "r1", Group: "g-1", Access: "work"}, {Record: "r1", Group: "Acme managers", Access: "read"}, {Record: "r1", Group: "Old group"}}
	if !reflect.DeepEqual(res.Shares, want) {
		t.Errorf("shares: %#v", res.Shares)
	}
	if res.Vars["name"] != "Acme" || res.Vars["none"] != true || res.Vars["row"] != true {
		t.Errorf("vars: %#v", res.Vars)
	}
	for src, wantErr := range map[string]string{
		`share(record, "g", access="admin")`: `access must be "read", "work" or None`,
		`share(record, "")`:                  "name the group",
	} {
		if _, err := run(t, src, env); err == nil || !strings.Contains(err.Error(), wantErr) {
			t.Errorf("%s: want %q, got %v", src, wantErr, err)
		}
	}
	before := script.Env{Reader: fakeReader{}, Record: rec, Limits: script.BeforeLimits, Allow: script.Allow{Own: true, Abort: true}}
	if _, err := run(t, `share(record, "g")`, before); err == nil || !strings.Contains(err.Error(), "not available here") {
		t.Errorf("share() in a before rule: %v", err)
	}
}
