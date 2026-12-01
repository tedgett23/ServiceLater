package workflowengine_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/records"
	"github.com/servicelater/servicelater/backend/internal/ruleruns"
	"github.com/servicelater/servicelater/backend/internal/slaclock"
	"github.com/servicelater/servicelater/backend/internal/slatimer"
	"github.com/servicelater/servicelater/backend/internal/workflow"
)

// Saying when things happened (records:backdate, docs/apps-platform.md §7.8 "Importing history").

const importPerms = "[records:read:*, records:update:*, records:create:incident, records:backdate:incident, comments:internal]"

var (
	opened   = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC) // a Monday, as business hours start (UTC 9 to 5)
	resolved = time.Date(2026, 3, 3, 12, 0, 0, 0, time.UTC)
	closed   = time.Date(2026, 3, 5, 9, 0, 0, 0, time.UTC)
)

// importFlow files an incident created at opened, then moves it (in a subflow on that record, or a script) to
// resolved and closed at their times.
func importFlow(finish string) map[string]string {
	return map[string]string{
		"workflows/import.yaml": `kind: workflow
name: import
record_type: incident
start: create
steps:
  create:
    type: record.create
    record_type: incident
    title: Imported from ServiceNow
    created_at: "2026-03-02T09:00:00Z"
    next: finish
` + finish,
		"workflows/settle.yaml": `kind: workflow
name: settle
record_type: incident
start: resolve
steps:
  resolve:
    type: record.transition
    to: resolved
    at: =vars.resolved_at
    next: close
  close:
    type: record.transition
    to: closed
    at: "2026-03-05T09:00:00Z"
    next: done
  done:
    type: end
`,
	}
}

const finishBySubflow = `  finish:
    type: subflow
    workflow: settle
    record: =string(vars.create_id)
    inputs:
      resolved_at: "2026-03-03T12:00:00Z"
    next: done
  done:
    type: end
`

const finishByScript = `  finish:
    type: script
    script: |
      update(vars["create_reference"], {"status": "resolved"}, at="2026-03-03T12:00:00Z")
      update(vars["create_reference"], {"status": "closed"}, at="2026-03-05T09:00:00Z")
    next: done
  done:
    type: end
`

// runImport installs the importer with finish and runs it, returning the record it filed.
func (w *world) runImport(t *testing.T, finish string) uuid.UUID {
	t.Helper()
	if err := w.installFiles(t, "importer", importPerms, importFlow(finish)); err != nil {
		t.Fatal(err)
	}
	id := w.start(t, "importer", "import", w.agent)
	w.settle(t)
	ex := w.execution(t, id)
	if ex.Status != workflow.Done {
		t.Fatalf("run: %s %s", ex.Status, ex.Error)
	}
	rid, err := uuid.Parse(w.vars(t, id)["create_id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return rid
}

type stamped struct {
	created, updated time.Time
	status           string
	history          []historyRow
	clocks           map[string]slaclock.Clock
	alerts           int
}

type historyRow struct {
	field, value string
	at, recorded time.Time
}

// look reads a record's times, history, clocks and the SLA alerts queued for it, as the system.
func (w *world) look(t *testing.T, id uuid.UUID) stamped {
	t.Helper()
	var s stamped
	ctx := context.Background()
	if err := db.WithSystem(ctx, w.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT created_at, updated_at, status FROM tasks WHERE id = $1`, id).Scan(&s.created, &s.updated, &s.status); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT CASE WHEN action = 'created' THEN 'created' ELSE field END, coalesce(new #>> '{}', ''), at, recorded_at
			FROM record_history WHERE subject = 'task' AND subject_id = $1 AND (action = 'created' OR field = 'status') ORDER BY id`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var h historyRow
			if err := rows.Scan(&h.field, &h.value, &h.at, &h.recorded); err != nil {
				return err
			}
			s.history = append(s.history, h)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		clocks, err := dbgen.New(tx).ListTaskSLAsForUpdate(ctx, id)
		if err != nil {
			return err
		}
		s.clocks = map[string]slaclock.Clock{}
		for _, c := range clocks {
			s.clocks[c.Sla] = slaclock.FromRow(c)
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'sla.alert'
			AND (payload ->> 'clock_id')::uuid IN (SELECT id FROM task_slas WHERE task_id = $1)`, id).Scan(&s.alerts)
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

// businessHours is the working time between two moments by the business-hours calendar.
func (w *world) businessHours(t *testing.T, from, to time.Time) time.Duration {
	t.Helper()
	var d time.Duration
	if err := db.WithSystem(context.Background(), w.pool, func(tx pgx.Tx) error {
		cal, _, err := slaclock.NewCalendars(dbgen.New(tx)).Get(context.Background(), "business-hours")
		if err != nil {
			return err
		}
		d = cal.Elapsed(from, to)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return d
}

// checkImported checks a record filed at opened, resolved at resolved and closed at closed: its times, its history
// (with when it was really written beside each line), and its SLA clocks, stopped at the real resolution with the
// breach recorded but never sent.
func (w *world) checkImported(t *testing.T, id uuid.UUID, began time.Time) {
	t.Helper()
	s := w.look(t, id)
	if !s.created.Equal(opened) || !s.updated.Equal(closed) || s.status != "closed" {
		t.Errorf("record: created %s, updated %s, %s; want %s, %s, closed", s.created, s.updated, s.status, opened, closed)
	}
	want := []struct {
		field, value string
		at           time.Time
	}{{"created", "", opened}, {"status", "resolved", resolved}, {"status", "closed", closed}}
	if len(s.history) != len(want) {
		t.Fatalf("history: %+v", s.history)
	}
	for i, h := range s.history {
		if h.field != want[i].field || (want[i].value != "" && h.value != want[i].value) || !h.at.Equal(want[i].at) {
			t.Errorf("history %d: %s %s at %s, want %s %s at %s", i, h.field, h.value, h.at, want[i].field, want[i].value, want[i].at)
		}
		if h.recorded.Before(began.Add(-time.Second)) || h.recorded.After(time.Now().Add(time.Second)) {
			t.Errorf("history %d: recorded at %s, want about now", i, h.recorded)
		}
	}
	// Respond (4 working hours for a P3) ran from the opening until the resolution, so it breached on the first
	// afternoon; resolve (24 working hours) was met. Neither may tell anyone: it all happened months ago.
	respond, resolve := s.clocks["respond"], s.clocks["resolve"]
	worked := w.businessHours(t, opened, resolved)
	for name, c := range map[string]slaclock.Clock{"respond": respond, "resolve": resolve} {
		if c.Stage != slaclock.Stopped || !c.StartedAt.Equal(opened) || !c.StoppedAt.Equal(resolved) || c.Elapsed != worked {
			t.Errorf("%s: %s, started %s, stopped %s, used %s; want stopped, %s to %s, %s", name, c.Stage, c.StartedAt, c.StoppedAt, c.Elapsed, opened, resolved, worked)
		}
	}
	if want := opened.Add(4 * time.Hour); !respond.BreachedAt.Equal(want) {
		t.Errorf("respond breached at %s, want %s", respond.BreachedAt, want)
	}
	if !resolve.BreachedAt.IsZero() || resolve.WarningsSent != 0 {
		// Settling the open record up to today recorded a breach on March 4; the resolution on March 3 takes it back.
		t.Errorf("resolve: breached at %s, %d warnings; it was met", resolve.BreachedAt, resolve.WarningsSent)
	}
	if s.alerts != 0 {
		t.Errorf("%d SLA alerts queued for an import of the past", s.alerts)
	}
}

// A workflow files an incident saying when it was opened, then moves it saying when it was resolved and closed:
// the record, its history and its SLA clocks follow those times.
func TestAWorkflowImportsWhenThingsHappened(t *testing.T) {
	w := setup(t)
	began := time.Now()
	w.checkImported(t, w.runImport(t, finishBySubflow), began)
}

// The same through a script: each update() says when it happened.
func TestAScriptImportsWhenThingsHappened(t *testing.T) {
	w := setup(t)
	began := time.Now()
	w.checkImported(t, w.runImport(t, finishByScript), began)
}

// An app that says when a change happened without records:backdate for the type is refused at install, naming the
// permission it lacks.
func TestBackdatingNeedsThePermissionAtInstall(t *testing.T) {
	w := setup(t)
	without := "[records:read:*, records:update:*, records:create:incident]"
	err := w.installFiles(t, "importer", without, importFlow(finishBySubflow))
	if err == nil || !strings.Contains(err.Error(), "records:backdate:incident") {
		t.Fatalf("installed without records:backdate:incident: %v", err)
	}
	for _, step := range []string{"created_at", "step resolve: at", "step close: at"} {
		if !strings.Contains(err.Error(), step) {
			t.Errorf("no problem for %s in %v", step, err)
		}
	}
	// Another type's permission does not do, the every-type one does.
	if err := w.installFiles(t, "importer", "[records:read:*, records:update:*, records:create:incident, records:backdate:change]", importFlow(finishBySubflow)); err == nil {
		t.Error("records:backdate:change let it say when incidents happened")
	}
	if err := w.installFiles(t, "importer", "[records:read:*, records:update:*, records:create:incident, records:backdate:*]", importFlow(finishBySubflow)); err != nil {
		t.Errorf("records:backdate:* refused: %v", err)
	}
	// A literal time is checked as the app is installed.
	bad := importFlow(finishBySubflow)
	bad["workflows/import.yaml"] = strings.Replace(bad["workflows/import.yaml"], `"2026-03-02T09:00:00Z"`, `"2 March 2026"`, 1)
	if err := w.installFiles(t, "importer", importPerms, bad); err == nil || !strings.Contains(err.Error(), "RFC 3339") {
		t.Errorf("a time that is not RFC 3339: %v", err)
	}
}

// asApp runs fn as an app's principal, for nobody, with the actor the save path needs.
func (w *world) asApp(t *testing.T, app string, fn func(q *dbgen.Queries, a records.Actor) error) error {
	t.Helper()
	ctx := context.Background()
	var principal uuid.UUID
	if err := db.WithSystem(ctx, w.pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id FROM users WHERE app_name = $1`, app).Scan(&principal)
	}); err != nil {
		t.Fatal(err)
	}
	return db.WithPrincipal(ctx, w.pool, principal, uuid.Nil, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		a, err := records.ActorIn(ctx, q, principal)
		if err != nil {
			return err
		}
		return fn(q, a)
	})
}

func refusal(err error) string {
	var re *records.Error
	if errors.As(err, &re) {
		return re.Msg
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// A time is refused in the future, before the record was created and before its last change, each saying why;
// a change that alters nothing is never refused for its time; without the permission, every way is refused.
func TestTimesThatAreRefused(t *testing.T) {
	w := setup(t)
	if err := w.installFiles(t, "importer", importPerms, nil); err != nil {
		t.Fatal(err)
	}
	if err := w.installFiles(t, "plain", "[records:read:*, records:update:*, records:create:incident]", nil); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	at := func(t time.Time) *time.Time { return &t }
	var id uuid.UUID
	if err := w.asApp(t, "importer", func(q *dbgen.Queries, a records.Actor) error {
		if _, err := w.svc.Create(ctx, q, a, ruleruns.Cause{}, records.CreateInput{Type: "incident", Title: "Later", CreatedAt: at(time.Now().Add(time.Hour))}); !strings.Contains(refusal(err), "in the future") {
			t.Errorf("created in an hour: %v", err)
		}
		saved, err := w.svc.Create(ctx, q, a, ruleruns.Cause{}, records.CreateInput{Type: "incident", Title: "Imported", CreatedAt: at(opened)})
		if err != nil {
			return err
		}
		id = saved.ID
		title := "Renamed"
		_, err = w.svc.Update(ctx, q, a, ruleruns.Cause{}, id, records.Patch{Title: &title, At: at(closed)})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	try := func(app string, fn func(q *dbgen.Queries, a records.Actor) error) string {
		t.Helper()
		return refusal(w.asApp(t, app, fn))
	}
	title := "Again"
	cases := []struct {
		name, want string
		fn         func(q *dbgen.Queries, a records.Actor) error
	}{
		{"in the future", "in the future", func(q *dbgen.Queries, a records.Actor) error {
			_, err := w.svc.Update(ctx, q, a, ruleruns.Cause{}, id, records.Patch{Title: &title, At: at(time.Now().Add(10 * time.Minute))})
			return err
		}},
		{"before it was created", "before the record was created", func(q *dbgen.Queries, a records.Actor) error {
			_, err := w.svc.TransitionAt(ctx, q, a, ruleruns.Cause{}, id, "resolved", at(opened.Add(-time.Hour)))
			return err
		}},
		{"before its last change", "before the record's last change", func(q *dbgen.Queries, a records.Actor) error {
			_, err := w.svc.TransitionAt(ctx, q, a, ruleruns.Cause{}, id, "resolved", at(resolved))
			return err
		}},
		{"without the permission", "records:backdate:incident", func(q *dbgen.Queries, a records.Actor) error {
			_, err := w.svc.Update(ctx, q, a, ruleruns.Cause{}, id, records.Patch{Title: &title, At: at(time.Now())})
			return err
		}},
	}
	for _, c := range cases {
		app := "importer"
		if c.name == "without the permission" {
			app = "plain"
		}
		if got := try(app, c.fn); !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want it to say %q", c.name, got, c.want)
		}
	}
	// A re-run import changes nothing, so its old time is no reason to refuse it.
	renamed := "Renamed"
	if got := try("importer", func(q *dbgen.Queries, a records.Actor) error {
		_, err := w.svc.Update(ctx, q, a, ruleruns.Cause{}, id, records.Patch{Title: &renamed, At: at(opened)})
		return err
	}); got != "" {
		t.Errorf("a change that alters nothing was refused: %s", got)
	}
	// Later changes in order are fine, and a change given no time happens now.
	if got := try("importer", func(q *dbgen.Queries, a records.Actor) error {
		if _, err := w.svc.TransitionAt(ctx, q, a, ruleruns.Cause{}, id, "resolved", at(closed.Add(time.Hour))); err != nil {
			return err
		}
		_, err := w.svc.Update(ctx, q, a, ruleruns.Cause{}, id, records.Patch{Title: &title})
		return err
	}); got != "" {
		t.Fatal(got)
	}
	if s := w.look(t, id); time.Since(s.updated) > time.Minute {
		t.Errorf("a change given no time was dated %s", s.updated)
	}
}

// The database refuses a time from a transaction whose actor may not give one, in case code forgets to check.
func TestTheDatabaseRefusesATimeWithoutThePermission(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	err := db.WithUser(ctx, w.pool, w.agent, func(tx pgx.Tx) error {
		if err := dbgen.New(tx).SetEffectiveAt(ctx, opened.Format(time.RFC3339)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE tasks SET title = 'Backdated' WHERE id = $1`, w.ticket)
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "42501" || !strings.Contains(pg.Message, "records:backdate:incident") {
		t.Fatalf("an agent's backdated save: %v", err)
	}
}

// An incident imported as still open has clocks running since it was really opened: already breached, recorded but
// not sent. One opened a moment ago breaches after the save, and that is sent as usual.
func TestOpenImportsKeepTheirClocksQuiet(t *testing.T) {
	w := setup(t)
	if err := w.installFiles(t, "importer", importPerms, nil); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	file := func(at time.Time) uuid.UUID {
		var id uuid.UUID
		if err := w.asApp(t, "importer", func(q *dbgen.Queries, a records.Actor) error {
			saved, err := w.svc.Create(ctx, q, a, ruleruns.Cause{}, records.CreateInput{Type: "incident", Title: "Still open", CreatedAt: &at})
			id = saved.ID
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	old := w.look(t, file(opened))
	for name, c := range old.clocks {
		if c.Stage != slaclock.Running || !c.StartedAt.Equal(opened) || c.BreachedAt.IsZero() {
			t.Errorf("%s: %s since %s, breached %s; want running since %s, breached", name, c.Stage, c.StartedAt, c.BreachedAt, opened)
		}
		if !c.NextAlertAt.IsZero() {
			t.Errorf("%s: the timer would look again at %s, with nothing left to send", name, c.NextAlertAt)
		}
	}
	if want := opened.Add(4 * time.Hour); !old.clocks["respond"].BreachedAt.Equal(want) {
		t.Errorf("respond breached at %s, want %s", old.clocks["respond"].BreachedAt, want)
	}
	if old.alerts != 0 {
		t.Errorf("%d alerts queued for breaches months ago", old.alerts)
	}
	if n, err := slatimer.Tick(ctx, w.pool, time.Now()); err != nil || n != 0 {
		t.Errorf("the timer found %d due clocks (%v)", n, err)
	}

	recent := file(time.Now().Add(-time.Minute))
	if s := w.look(t, recent); s.alerts != 0 || s.clocks["respond"].NextAlertAt.IsZero() {
		t.Fatalf("a moment-old import: %d alerts, next look %s", s.alerts, s.clocks["respond"].NextAlertAt)
	}
	// A month on (as the SLA tests move time: the clock started a month earlier and is due now), its clocks fall due
	// after the save: those alerts are sent.
	if err := db.WithSystem(ctx, w.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE task_slas SET running_since = running_since - interval '30 days',
			started_at = started_at - interval '30 days', next_alert_at = now() WHERE task_id = $1`, recent)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := slatimer.Tick(ctx, w.pool, time.Now()); err != nil {
		t.Fatal(err)
	}
	if s := w.look(t, recent); s.alerts == 0 {
		t.Error("a breach after the save was not sent")
	}
}
