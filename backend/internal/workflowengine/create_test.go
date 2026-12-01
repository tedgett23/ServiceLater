package workflowengine_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/workflow"
)

const pagePerms = "[records:read:*, records:update:*, records:create:incident, records:backdate:incident]"

func pageFlow(src string) string {
	var b strings.Builder
	b.WriteString("kind: workflow\nname: import\nrecord_type: incident\nstart: page\nsteps:\n  page:\n    type: script\n    script: |\n")
	for _, line := range strings.Split(strings.Trim(src, "\n"), "\n") {
		b.WriteString("      " + line + "\n")
	}
	b.WriteString("    on_error: fallback\n    next: done\n  fallback:\n    type: end\n  done:\n    type: end\n")
	return b.String()
}

// One script step brings in a page: it files records (saying when), then updates each, all in the step's transaction.
// What it files at a past time notifies nobody, though the assignment would notify its assignee if it happened now.
func TestAScriptFilesAPageOfRecords(t *testing.T) {
	w := setup(t)
	w.installWith(t, "house", pagePerms, map[string]string{"import": pageFlow(`
made = []
for i in range(3):
    r = create("incident", "Imported %d" % i, created_at="2026-01-0%dT09:00:00Z" % (i + 1), fields={"category": "hardware"})
    if r.status != "new" or r.reference != "":
        abort("not as it will start: %s %s" % (r.status, r.reference))
    update(r, {"assignee_id": vars["agent"], "status": "in_progress"}, at="2026-01-0%dT10:00:00Z" % (i + 1))
    made.append(r.id)
return {"vars": {"made": made}}
`)}, nil)
	// Someone other than the person the run is for, whom an assignment made now would notify.
	var bob uuid.UUID
	ctx := context.Background()
	if err := db.WithSystem(ctx, w.pool, func(tx pgx.Tx) error {
		u, err := dbgen.New(tx).CreateUser(ctx, dbgen.CreateUserParams{Email: "bob@x.test", Name: "Bob", Role: "agent"})
		bob = u.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := db.WithUser(ctx, w.pool, w.agent, func(tx pgx.Tx) (err error) {
		id, err = workflow.Start(ctx, dbgen.New(tx), workflow.StartParams{Def: w.reg.Workflow("house", "import"), RecordID: &w.ticket,
			UserID: w.agent, Vars: map[string]any{"agent": bob.String()}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.run(id); err != nil {
		t.Fatal(err)
	}
	if ex := w.execution(t, id); ex.Status != "done" {
		t.Fatalf("execution: %s %s", ex.Status, ex.Error)
	}
	if got := stepIDs(w.steps(t, id)); got != "page:ok done:ok" {
		t.Errorf("steps: %s", got)
	}
	if n := w.count(t, `SELECT count(*) FROM tasks WHERE title LIKE 'Imported %' AND status = 'in_progress' AND assignee_id IS NOT NULL
		AND fields->>'category' = 'hardware' AND created_at < '2026-01-04' AND updated_at < '2026-01-04'`); n != 3 {
		t.Errorf("%d records filed and moved at their times", n)
	}
	if n := w.count(t, "SELECT count(*) FROM notifications WHERE user_id = $1", bob); n != 0 {
		t.Errorf("an import notified the assignee %d times", n)
	}
	// The same assignment made now does.
	w.installWith(t, "house", pagePerms, map[string]string{"import": pageFlow(`
r = create("incident", "Filed now")
update(r, {"assignee_id": vars["agent"]})
`)}, nil)
	if err := db.WithUser(ctx, w.pool, w.agent, func(tx pgx.Tx) (err error) {
		id, err = workflow.Start(ctx, dbgen.New(tx), workflow.StartParams{Def: w.reg.Workflow("house", "import"), RecordID: &w.ticket,
			UserID: w.agent, Vars: map[string]any{"agent": bob.String()}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.run(id); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, "SELECT count(*) FROM notifications WHERE user_id = $1", bob); n != 1 {
		t.Errorf("an assignment made now notified the assignee %d times", n)
	}
}

// When one of a script's changes is refused, none of them is made and the run leaves by on_error.
func TestARefusedPageLeavesByOnError(t *testing.T) {
	w := setup(t)
	w.installWith(t, "house", pagePerms, map[string]string{"import": pageFlow(`
a = create("incident", "Kept apart A")
b = create("incident", "Kept apart B")
update(b, {"status": "no-such-status"})
`)}, nil)
	id := w.start(t, "house", "import", w.agent)
	if err := w.run(id); err != nil {
		t.Fatal(err)
	}
	ex := w.execution(t, id)
	if ex.Status != "done" {
		t.Fatalf("execution: %s %s", ex.Status, ex.Error)
	}
	steps := w.steps(t, id)
	if got := stepIDs(steps); got != "page:failed fallback:ok" || !strings.Contains(string(steps[0].Detail), "was refused") {
		t.Errorf("steps: %s %s", got, steps[0].Detail)
	}
	if n := w.count(t, "SELECT count(*) FROM tasks WHERE title LIKE 'Kept apart%'"); n != 0 {
		t.Errorf("%d records kept from a refused page", n)
	}
}

// create() files a record with its group and assignee in the one write: its history has the creation and nothing
// else, and an assignee outside the group is refused as an update would refuse it.
func TestCreateFilesTheAssignmentWithTheRecord(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	if err := db.WithSystem(ctx, w.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		g, err := q.CreateGroup(ctx, dbgen.CreateGroupParams{Name: "Network"})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO group_members (group_id, user_id) VALUES ($1, $2)", g.ID, w.agent)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.installWith(t, "house", pagePerms, map[string]string{"import": pageFlow(`
create("incident", "Routed at once", assignment_group="network", assignee_id=vars["agent"], created_at="2026-01-05T09:00:00Z")
`)}, nil)
	var id uuid.UUID
	start := func() {
		t.Helper()
		if err := db.WithUser(ctx, w.pool, w.agent, func(tx pgx.Tx) (err error) {
			id, err = workflow.Start(ctx, dbgen.New(tx), workflow.StartParams{Def: w.reg.Workflow("house", "import"), RecordID: &w.ticket,
				UserID: w.agent, Vars: map[string]any{"agent": w.agent.String()}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := w.run(id); err != nil {
			t.Fatal(err)
		}
	}
	start()
	if got := stepIDs(w.steps(t, id)); got != "page:ok done:ok" {
		t.Fatalf("steps: %s", got)
	}
	if n := w.count(t, `SELECT count(*) FROM tasks t JOIN groups g ON g.id = t.assignment_group_id
		WHERE t.title = 'Routed at once' AND g.name = 'Network' AND t.assignee_id = $1`, w.agent); n != 1 {
		t.Errorf("%d records filed routed and assigned", n)
	}
	if n := w.count(t, `SELECT count(*) FROM record_history h JOIN tasks t ON t.id = h.subject_id
		WHERE t.title = 'Routed at once' AND h.action <> 'created'`); n != 0 {
		t.Errorf("filing it took %d changes after its creation", n)
	}

	// Someone outside the group is refused.
	w.installWith(t, "house", pagePerms, map[string]string{"import": pageFlow(`
create("incident", "Routed wrongly", assignment_group="network", assignee_id=vars["agent"])
`)}, nil)
	if _, err := w.pool.Exec(ctx, "DELETE FROM group_members"); err != nil {
		t.Fatal(err)
	}
	start()
	steps := w.steps(t, id)
	if got := stepIDs(steps); got != "page:failed fallback:ok" || !strings.Contains(string(steps[0].Detail), "not a member of the assignment group") {
		t.Errorf("an assignee outside the group: %s %s", got, steps[0].Detail)
	}
}
