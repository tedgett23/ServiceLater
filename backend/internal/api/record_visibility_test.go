package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/servicelater/servicelater/backend/internal/db"
)

// A change to ordinary record visibility must agree across detail, the indexed queue, signed SQL,
// notifications' recipient check and ordinary ticket-change events.
func TestRecordReadVisibility(t *testing.T) {
	hub := startHub(t)
	h, pool, _, reg := build(t, time.Minute*10, hub)
	if err := installBundle(t, pool, reg, tylerBundle(t)); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	requester := newActor(t, h, pool, "requester@x.test", "end_user")
	reader := newActor(t, h, pool, "reader@x.test", "agent")
	member := newActor(t, h, pool, "member@x.test", "agent")
	shared := newActor(t, h, pool, "shared@x.test", "end_user")
	for _, a := range []actor{reader, member, shared, requester} {
		customRole(t, h, pool, admin, "query-only", a, "query:run")
	}
	group := decodeBody[groupRow](t, admin.do(h, "POST", "/api/v1/groups", `{"name":"Restricted","restricted":true}`)).ID
	expect(t, admin.do(h, "PUT", "/api/v1/groups/"+group+"/members/"+member.id, ""), 204, "join restricted group")
	customer := makeGroup(t, h, admin, "Customer", shared)
	restricted := decodeBody[ticket](t, requester.do(h, "POST", "/api/v1/tickets", `{"title":"Restricted incident"}`)).ID
	path := "/api/v1/tickets/" + restricted
	expect(t, admin.do(h, "PATCH", path, `{"assignment_group_id":"`+group+`"}`), 200, "route incident")
	expect(t, admin.do(h, "PUT", path+"/shares/"+customer, `{"access":"read"}`), 200, "share incident")
	private := decodeBody[ticket](t, admin.do(h, "POST", "/api/v1/tickets", `{"type":"tyler_thing","title":"Private thing"}`)).ID

	check := visibilityCheck(t, h, pool, srv)
	check("requester", requester, restricted, true)
	check("outside restricted group", reader, restricted, false)
	check("restricted group member", member, restricted, true)
	check("read share", shared, restricted, true)
	for _, tc := range []struct {
		internal string
		want     int
	}{{"false", 1}, {"true", 0}} {
		w := admin.do(h, "GET", path+"/mentionable?q=shared%40x.test&internal="+tc.internal, "")
		expect(t, w, 200, "mention candidates")
		items := decodeBody[struct{ Items []struct{ ID string } }](t, w).Items
		if len(items) != tc.want || (len(items) == 1 && items[0].ID != shared.id) {
			t.Errorf("internal=%s returned %v", tc.internal, items)
		}
	}
	w := admin.do(h, "POST", path+"/comments", `{"body":"Please check","mentions":["`+shared.id+`"]}`)
	expect(t, w, 201, "mention reader with a share")
	check("wildcard cannot read private type", reader, private, false)
	check("restricted reader", admin, restricted, true)
	expect(t, admin.do(h, "DELETE", path+"/shares/"+customer, ""), 204, "revoke share")
	check("revoked share", shared, restricted, false)
	// An existing assignee keeps the record after leaving its group.
	expect(t, admin.do(h, "PATCH", path, fmt.Sprintf(`{"assignee_id":"%s"}`, member.id)), 200, "assign record")
	expect(t, admin.do(h, "DELETE", "/api/v1/groups/"+group+"/members/"+member.id, ""), 204, "leave group")
	check("assignee outside group", member, restricted, true)
}

// Organizations bound type permissions: someone in an organization who holds records:read:* (an agent there) reads
// only that organization's records, plus their own and what is shared with them; never another organization's, even
// filtering the queue by it, nor the provider's. The provider's agents read everything. Regressed: a customer's agent
// filtered the queue to another customer and saw its incidents (the filter itself had been left in the browser by
// the person signed in before).
func TestOrganizationsBoundTypeReaders(t *testing.T) {
	hub := startHub(t)
	h, pool, _, _ := build(t, time.Minute*10, hub)
	srv := httptest.NewServer(h)
	defer srv.Close()
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	providerAgent := newActor(t, h, pool, "agent@x.test", "agent")
	acmeUser := newActor(t, h, pool, "ann@acme.test", "end_user")
	acmeAgent := newActor(t, h, pool, "alf@acme.test", "agent")
	globexAgent := newActor(t, h, pool, "gus@globex.test", "agent")
	for _, a := range []actor{providerAgent, acmeAgent, globexAgent} {
		customRole(t, h, pool, admin, "query-only", a, "query:run")
	}
	org := func(name string) string {
		w := admin.do(h, "POST", "/api/v1/organizations", `{"name":"`+name+`"}`)
		expect(t, w, 201, "an organization")
		return decodeBody[struct{ ID string }](t, w).ID
	}
	acme, globex := org("Acme"), org("Globex")
	for _, c := range []struct {
		who actor
		org string
	}{{acmeUser, acme}, {acmeAgent, acme}, {globexAgent, globex}} {
		expect(t, admin.do(h, "PATCH", "/api/v1/users/"+c.who.id, `{"organization_id":"`+c.org+`"}`), 200, "placed")
	}

	acmeInc := decodeBody[ticket](t, acmeUser.do(h, "POST", "/api/v1/tickets", `{"title":"Acme printer"}`)).ID
	ours := decodeBody[ticket](t, providerAgent.do(h, "POST", "/api/v1/tickets", `{"title":"Our own"}`)).ID
	globexOwn := decodeBody[ticket](t, globexAgent.do(h, "POST", "/api/v1/tickets", `{"title":"Globex laptop"}`)).ID

	check := visibilityCheck(t, h, pool, srv)
	check("provider agent reads a customer's record", providerAgent, acmeInc, true)
	check("the customer's own agent reads it", acmeAgent, acmeInc, true)
	check("another customer's agent does not", globexAgent, acmeInc, false)
	check("nor the provider's records", globexAgent, ours, false)
	check("an organization's agent reads its own records", globexAgent, globexOwn, true)
	check("and not another organization's", acmeAgent, globexOwn, false)

	// The queue filtered to another organization is empty, not a window onto it.
	w := globexAgent.do(h, "GET", "/api/v1/tickets?organization="+acme, "")
	expect(t, w, 200, "queue filtered to Acme")
	if items := decodeBody[list](t, w).Items; len(items) != 0 {
		t.Errorf("Globex's agent lists Acme's records: %v", items)
	}
	expect(t, globexAgent.do(h, "PATCH", "/api/v1/tickets/"+acmeInc, `{"priority":1}`), 404, "nor changes one")
	expect(t, globexAgent.do(h, "POST", "/api/v1/tickets", `{"title":"Planted","organization_id":"`+acme+`"}`), 422,
		"nor files one into another organization (it cannot even name it)")
	expect(t, acmeAgent.do(h, "PATCH", "/api/v1/tickets/"+acmeInc, `{"priority":2}`), 200, "Acme's agent works its own")
	expect(t, acmeAgent.do(h, "PATCH", "/api/v1/tickets/"+acmeInc, `{"organization_id":"`+globex+`"}`), 422,
		"but cannot hand it to another organization (one it cannot name)")

	// Row-level security holds the line on its own, whatever Go checks first.
	err := db.WithUser(t.Context(), pool, uuid.MustParse(acmeAgent.id), func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `UPDATE tasks SET organization_id = $1 WHERE id = $2`, globex, acmeInc)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "row-level security") {
		t.Errorf("an organization's agent moved a record out of it under RLS: %v", err)
	}
	err = db.WithUser(t.Context(), pool, uuid.MustParse(globexAgent.id), func(tx pgx.Tx) error {
		tag, err := tx.Exec(t.Context(), `UPDATE tasks SET priority = 1 WHERE id = $1`, acmeInc)
		if err == nil && tag.RowsAffected() != 0 {
			t.Error("another organization's agent changed the record under RLS")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// visibilityCheck checks that a record's visibility agrees across detail, the indexed queue, signed SQL,
// notifications' recipient check and ordinary ticket-change events.
func visibilityCheck(t *testing.T, h http.Handler, pool *pgxpool.Pool, srv *httptest.Server) func(name string, a actor, id string, visible bool) {
	return func(name string, a actor, id string, visible bool) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			status := 404
			if visible {
				status = 200
			}
			expect(t, a.do(h, "GET", "/api/v1/tickets/"+id, ""), status, "detail")
			w := a.do(h, "GET", "/api/v1/tickets", "")
			expect(t, w, 200, "queue")
			queue := decodeBody[list](t, w).Items
			if slices.ContainsFunc(queue, func(row ticket) bool { return row.ID == id }) != visible {
				t.Errorf("queue visibility, want %v", visible)
			}
			// All active records fit on one page. Compare the queue's indexed candidate
			// lookup with a plain RLS read, including ordering and duplicate IDs.
			err := db.WithUser(t.Context(), pool, uuid.MustParse(a.id), func(tx pgx.Tx) error {
				rows, err := tx.Query(t.Context(), `SELECT t.id::text FROM tasks t JOIN task_types tt ON tt.type=t.type
					WHERE tt.retired_at IS NULL ORDER BY t.created_at DESC, t.id DESC`)
				if err != nil {
					return err
				}
				want, err := pgx.CollectRows(rows, pgx.RowTo[string])
				if err != nil {
					return err
				}
				var got []string
				for _, row := range queue {
					got = append(got, row.ID)
				}
				if !slices.Equal(got, want) {
					t.Errorf("queue %v differs from RLS %v", got, want)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			w = a.do(h, "QUERY", "/api/v1/query", `{"sql":"SELECT id FROM records WHERE id = $1::uuid","params":["`+id+`"]}`)
			expect(t, w, 200, "signed query")
			if rows := decodeBody[struct{ Rows [][]string }](t, w).Rows; (len(rows) == 1) != visible {
				t.Errorf("report returned %v, want visible=%v", rows, visible)
			}
			var recipient bool
			if err := pool.QueryRow(t.Context(), `SELECT coalesce(app_user_sees_task($1, type, requester_id, assignee_id, assignment_group_id, id), false) FROM tasks WHERE id = $2`, a.id, id).Scan(&recipient); err != nil || recipient != visible {
				t.Errorf("notification recipient %v, want %v (%v)", recipient, visible, err)
			}
			// A personal notification fences the ticket hint on the hub's LISTEN connection.
			// Drain earlier setup events before observing this transaction.
			c := mustDial(t, srv, a)
			notify := `SELECT pg_notify('notification_changes', json_build_object('user_id', $1::uuid)::text)`
			if _, err := pool.Exec(t.Context(), notify, a.id); err != nil {
				t.Fatal(err)
			}
			for {
				select {
				case e := <-c.events:
					if e["type"] != "notification.changed" {
						continue
					}
				case <-time.After(3 * time.Second):
					t.Fatal("hub did not drain setup events")
				}
				break
			}
			if _, err := pool.Exec(t.Context(), `SELECT task_notify($1)`, id); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(t.Context(), notify, a.id); err != nil {
				t.Fatal(err)
			}
			if visible {
				if e := c.next(t, "ticket.changed"); e["id"] != id {
					t.Fatalf("unexpected ticket hint %v", e)
				}
			}
			c.next(t, "notification.changed")
		})
	}
}

// Scope narrowing applies to the restricted-group exception on both identity paths.
func TestRestrictedRecordWithScopedKey(t *testing.T) {
	h, pool := setup(t)
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	group := decodeBody[groupRow](t, admin.do(h, "POST", "/api/v1/groups", `{"name":"HR","restricted":true}`)).ID
	id := decodeBody[ticket](t, admin.do(h, "POST", "/api/v1/tickets", `{"title":"Restricted request"}`)).ID
	expect(t, admin.do(h, "PATCH", "/api/v1/tickets/"+id, `{"assignment_group_id":"`+group+`"}`), 200, "route")
	account := decodeBody[struct{ ID string }](t, admin.do(h, "POST", "/api/v1/service-accounts", `{"name":"Reports","role":"admin"}`)).ID
	for _, tc := range []struct {
		name, scopes string
		status, rows int
	}{
		{"incident reader", `["query:run","records:read:incident"]`, 404, 0},
		{"restricted reader", `["query:run","records:read:incident","restricted:read"]`, 200, 1},
	} {
		w := admin.do(h, "POST", "/api/v1/users/"+account+"/api-keys", fmt.Sprintf(`{"name":%q,"scopes":%s}`, tc.name, tc.scopes))
		expect(t, w, 201, "scoped key")
		key := decodeBody[keyBody](t, w).Key
		expect(t, withKey(h, key, "GET", "/api/v1/tickets/"+id, ""), tc.status, tc.name)
		w = withKey(h, key, "QUERY", "/api/v1/query", `{"sql":"SELECT id FROM records WHERE id=$1::uuid","params":["`+id+`"]}`)
		expect(t, w, 200, tc.name)
		if rows := decodeBody[struct{ Rows [][]string }](t, w).Rows; len(rows) != tc.rows {
			t.Errorf("%s saw %v", tc.name, rows)
		}
	}
}
