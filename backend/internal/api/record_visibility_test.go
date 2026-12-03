package api_test

import (
	"fmt"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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

	check := func(name string, a actor, id string, visible bool) {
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
