package workflowengine_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/workflow"
)

// A quiet import (create(..., quiet=True)): the record is filed as it ended up, in one write, with the history of
// its updates at their times, and no SLA clocks or alerts; it takes records:backdate.
func TestAQuietImportFilesARecordAsItEndedUp(t *testing.T) {
	w := setup(t)
	flow := map[string]string{"workflows/import.yaml": `kind: workflow
name: import
record_type: incident
start: create
steps:
  create:
    type: script
    script: |
      r = create("incident", "Imported quietly", created_at = "2026-03-02T09:00:00Z", quiet = True)
      update(r, {"resolution": "Rebooted the router"}, at = "2026-03-02T09:00:00Z")
      update(r, {"status": "resolved"}, at = "2026-03-03T12:00:00Z")
      update(r, {"status": "closed"}, at = "2026-03-05T09:00:00Z")
    next: done
  done:
    type: end
`}
	if err := w.installFiles(t, "importer", importPerms, flow); err != nil {
		t.Fatal(err)
	}
	run := w.start(t, "importer", "import", w.agent)
	w.settle(t)
	if ex := w.execution(t, run); ex.Status != workflow.Done {
		t.Fatalf("run: %s %s", ex.Status, ex.Error)
	}
	ctx := context.Background()
	var id uuid.UUID
	var n int
	var resolution string
	if err := db.WithSystem(ctx, w.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*), min(id::text)::uuid FROM tasks WHERE title = 'Imported quietly'`).Scan(&n, &id); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT resolution FROM incidents WHERE task_id = $1`, id).Scan(&resolution)
	}); err != nil {
		t.Fatal(err)
	}
	if n != 1 || resolution != "Rebooted the router" {
		t.Fatalf("filed %d, resolution %q", n, resolution)
	}
	s := w.look(t, id)
	if s.status != "closed" || !s.created.Equal(opened) || !s.updated.Equal(closed) {
		t.Errorf("as it ended up: %s created %s updated %s", s.status, s.created, s.updated)
	}
	var got []string
	for _, h := range s.history {
		if h.field == "created" {
			h.value = "" // the summary of what was filed, as for any record
		}
		got = append(got, h.field+" "+h.value+" @"+h.at.UTC().Format("01-02 15:04"))
	}
	if want := "created  @03-02 09:00|status resolved @03-03 12:00|status closed @03-05 09:00"; strings.Join(got, "|") != want {
		t.Errorf("history:\n%s\nwant\n%s", strings.Join(got, "|"), want)
	}
	if len(s.clocks) != 0 || s.alerts != 0 {
		t.Errorf("no SLA data: %d clocks, %d alerts", len(s.clocks), s.alerts)
	}
	var resolutionHistory int
	if err := db.WithSystem(ctx, w.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM record_history WHERE subject_id = $1 AND field = 'resolution' AND at = $2`, id, opened).Scan(&resolutionHistory)
	}); err != nil {
		t.Fatal(err)
	}
	if resolutionHistory != 1 {
		t.Errorf("resolution history at its time: %d rows", resolutionHistory)
	}

	// Without records:backdate it is refused.
	if err := w.installFiles(t, "plain", "[records:read:*, records:update:*, records:create:incident]", map[string]string{
		"workflows/import.yaml": strings.Replace(strings.Replace(flow["workflows/import.yaml"], "Imported quietly", "Not allowed", 1),
			`created_at = "2026-03-02T09:00:00Z", `, "", 1)}); err == nil {
		run := w.start(t, "plain", "import", w.agent)
		w.settle(t)
		if ex := w.execution(t, run); ex.Status != workflow.Failed || !strings.Contains(ex.Error, "backdate") {
			t.Errorf("without records:backdate: %s %s", ex.Status, ex.Error)
		}
	}
}

// The quiet-import pieces in the database never touch a record that already has history: its history cannot be
// replaced, nor silenced while it is saved.
func TestQuietImportCannotRewriteAnExistingRecordsHistory(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	if err := db.WithSystem(ctx, w.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.quiet_task', $1, true)`, w.ticket.String()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE tasks SET title = 'Renamed while marked quiet' WHERE id = $1`, w.ticket)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var renamed int
	if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM record_history WHERE subject_id = $1 AND field = 'title'`, w.ticket).Scan(&renamed); err != nil {
		t.Fatal(err)
	}
	if renamed != 1 {
		t.Errorf("a change to an existing record is recorded however it is marked: %d", renamed)
	}
	err := db.WithSystem(ctx, w.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT app_import_history($1, '[{"at": "2026-01-01T00:00:00Z", "action": "changed", "field": "status", "new": "closed"}]')`, w.ticket)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "only a record being filed") {
		t.Errorf("history added to an existing record: %v", err)
	}
}
