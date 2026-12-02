package api_test

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The save-path benchmark from docs/apps-platform.md: what a lifecycle guard adds to a real transition request,
// through the HTTP handlers and the database. It is a test so it can reuse the same setup, and is skipped unless
// asked for:
//
//	SL_BENCH=1 SL_TEST_DATABASE_URL=... go test -run SavePath -v ./internal/api
func TestSavePathBenchmark(t *testing.T) {
	if os.Getenv("SL_BENCH") == "" {
		t.Skip("set SL_BENCH=1 to run the benchmark")
	}
	h, pool, reg := setupApps(t)
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	tk := decodeBody[ticket](t, agent.do(h, "POST", "/api/v1/tickets", `{"title":"bench"}`))
	path := "/api/v1/tickets/" + tk.ID

	// A ticket that can be toggled between two states indefinitely.
	toggle := func(b *testing.B) {
		for b.Loop() {
			if w := agent.do(h, "POST", path+"/transitions", `{"to":"on_hold"}`); w.Code != 200 {
				b.Fatalf("to on_hold: %d %s", w.Code, w.Body)
			}
			if w := agent.do(h, "POST", path+"/transitions", `{"to":"in_progress"}`); w.Code != 200 {
				b.Fatalf("to in_progress: %d %s", w.Code, w.Body)
			}
		}
	}
	read := func(b *testing.B) {
		for b.Loop() {
			if w := agent.do(h, "GET", path, ""); w.Code != 200 {
				b.Fatalf("get: %d", w.Code)
			}
		}
	}
	if w := agent.do(h, "POST", path+"/transitions", `{"to":"in_progress"}`); w.Code != 200 {
		t.Fatal(w.Body)
	}

	guard := `has(record.assignee_id) || (user.role in ["admin", "agent"] && record.priority <= 4 && now - record.created_at > duration("0s"))`
	guarded := strings.NewReplacer("__G__", guard).Replace(`kind: lifecycle
record_type: incident
initial: new
states:
  new:         { label: New,         category: open }
  in_progress: { label: In progress, category: open }
  on_hold:     { label: On hold,     category: waiting }
transitions:
  - { from: new,         to: in_progress, verb: Start }
  - { from: in_progress, to: on_hold,     verb: Hold, when: '__G__', error: no }
  - { from: on_hold,     to: in_progress, verb: Resume, when: '__G__', error: no }
`)

	per := func(r testing.BenchmarkResult, requests int) string {
		return fmt.Sprintf("%8.0f µs/request  (%d requests)", float64(r.NsPerOp())/float64(requests)/1000, r.N*requests)
	}
	noGuardWrite := testing.Benchmark(toggle)
	noGuardRead := testing.Benchmark(read)

	installApp(t, pool, reg, guarded)
	// Installing replaced the ticket's lifecycle; put the ticket where the loop expects it.
	if _, err := pool.Exec(t.Context(), `UPDATE tasks SET status = 'in_progress', state_category = 'open'`); err != nil {
		t.Fatal(err)
	}
	guardWrite := testing.Benchmark(toggle)
	guardRead := testing.Benchmark(read)

	t.Logf("transition, no guards:        %s", per(noGuardWrite, 2))
	t.Logf("transition, one guard each:   %s", per(guardWrite, 2))
	t.Logf("read ticket + moves, no guard: %s", per(noGuardRead, 1))
	t.Logf("read ticket + moves, guarded:  %s", per(guardRead, 1))
	overhead := (float64(guardWrite.NsPerOp()) - float64(noGuardWrite.NsPerOp())) / 2 / 1000
	t.Logf("guard overhead on a transition: about %.0f µs per request", overhead)
	if overhead > 1000 {
		t.Errorf("a guard adds %.0f µs to a transition; the budget is 1000 µs", overhead)
	}
}

// The queue at scale: 500,000 incidents, then pages of the list as an admin, an agent and an end user, by each common
// sort. Each page must come back in well under a second (one query sorting every record took over 30 s).
//
//	SL_BENCH=1 SL_TEST_DATABASE_URL=... go test -run TheQueueAtScale -v ./internal/api
func TestTheQueueAtScale(t *testing.T) {
	if os.Getenv("SL_BENCH") == "" {
		t.Skip("set SL_BENCH=1 to run the benchmark")
	}
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	lena := newActor(t, h, pool, "lena@x.test", "end_user")
	ctx := t.Context()
	start := time.Now()
	// Loaded with this connection's triggers off (numbering, history, notifications): the benchmark is the reading.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "SET session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO tasks (type, number, title, priority, requester_id, status, state_category, created_at, updated_at)
		SELECT 'incident', 100000 + i, 'Bench ' || i, 1 + i % 4, $1::uuid, CASE WHEN i % 10 = 0 THEN 'new' ELSE 'closed' END,
		       CASE WHEN i % 10 = 0 THEN 'open' ELSE 'closed' END, now() - i * interval '1 minute', now() - i * interval '30 seconds'
		FROM generate_series(1, 500000) i`, agent.id); err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Exec(ctx, "SET session_replication_role = origin")
	conn.Release()
	if _, err := pool.Exec(ctx, "ANALYZE tasks"); err != nil {
		t.Fatal(err)
	}
	t.Logf("500,000 incidents in %s", time.Since(start).Round(time.Second))
	// A customer's manager: an end user in a group 2,000 of them are shared with (docs §9.9).
	mia := newActor(t, h, pool, "mia@x.test", "end_user")
	g := decodeBody[struct{ ID string }](t, admin.do(h, "POST", "/api/v1/groups", `{"name":"Customer managers"}`)).ID
	expect(t, admin.do(h, "PUT", "/api/v1/groups/"+g+"/members/"+mia.id, ""), 204, "a manager")
	if _, err := pool.Exec(ctx, `INSERT INTO task_shares (task_id, group_id, access)
		SELECT id, $1::uuid, 'read' FROM tasks ORDER BY number LIMIT 2000`, g); err != nil {
		t.Fatal(err)
	}
	for _, who := range []struct {
		name string
		a    actor
	}{{"admin", admin}, {"agent", agent}, {"end user", lena}, {"manager", mia}} {
		for _, q := range []string{"type=incident", "type=incident&sort=updated", "type=incident&sort=number", "type=incident&sort=created&dir=asc",
			"type=incident&open=true", "type=incident&offset=1000", "", "type=incident&q=Bench%2012345"} {
			began := time.Now()
			w := who.a.do(h, "GET", "/api/v1/tickets?"+q, "")
			took := time.Since(began)
			expect(t, w, 200, q)
			t.Logf("%-8s %-40s %s", who.name, q, took.Round(time.Millisecond))
			if took > time.Second && !strings.Contains(q, "q=") {
				t.Errorf("%s %s took %s", who.name, q, took)
			}
		}
	}
}
