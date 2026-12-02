package api_test

import (
	"strings"
	"testing"
)

// A record shared with a group: members of a read share see it, comment publicly and nothing more; members of a work
// share also change it, move it and may be assigned it; neither can pass it on, read internal notes or see other
// records; notifications reach them; unsharing takes it away; and each change is in the record's history.
func TestARecordSharedWithAGroup(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	pat := newActor(t, h, pool, "pat@x.test", "end_user")     // the requester
	lena := newActor(t, h, pool, "lena@x.test", "end_user")   // a customer's manager
	kai := newActor(t, h, pool, "kai@x.test", "end_user")     // a customer's own IT person
	other := newActor(t, h, pool, "other@x.test", "end_user") // in no group
	managers := makeGroup(t, h, admin, "Acme managers", lena)
	it := makeGroup(t, h, admin, "Acme IT", kai)

	id := decodeBody[struct{ ID string }](t, pat.do(h, "POST", "/api/v1/tickets", `{"title":"Printer down"}`)).ID
	other2 := decodeBody[struct{ ID string }](t, pat.do(h, "POST", "/api/v1/tickets", `{"title":"Not shared"}`)).ID
	expect(t, agent.do(h, "POST", "/api/v1/tickets/"+id+"/comments", `{"body":"Agents only","internal":true}`), 201, "an internal note")
	for _, a := range []actor{lena, kai, other} {
		expect(t, a.do(h, "GET", "/api/v1/tickets/"+id, ""), 404, "not shared yet")
	}

	expect(t, kai.do(h, "PUT", "/api/v1/tickets/"+id+"/shares/"+it, `{"access":"work"}`), 403, "an end user cannot share")
	expect(t, agent.do(h, "PUT", "/api/v1/tickets/"+id+"/shares/"+managers, `{"access":"admin"}`), 422, "no such access")
	expect(t, agent.do(h, "PUT", "/api/v1/tickets/"+id+"/shares/"+managers, `{"access":"read"}`), 200, "shared to read")
	expect(t, agent.do(h, "PUT", "/api/v1/tickets/"+id+"/shares/"+it, `{"access":"work"}`), 200, "shared to work")

	// Read: sees it (and in the list), comments publicly, changes nothing, offered no moves, no internal notes.
	w := lena.do(h, "GET", "/api/v1/tickets/"+id, "")
	expect(t, w, 200, "a read share sees it")
	if got := w.Body.String(); strings.Contains(got, `"can_update":true`) || strings.Contains(got, `"moves"`) {
		t.Errorf("a read share may not change it: %s", got)
	}
	if got := lena.do(h, "GET", "/api/v1/tickets", "").Body.String(); !strings.Contains(got, id) || strings.Contains(got, other2) {
		t.Errorf("the list holds the shared record only: %s", got)
	}
	if got := lena.do(h, "GET", "/api/v1/tickets/"+id+"/comments", "").Body.String(); strings.Contains(got, "Agents only") {
		t.Errorf("internal notes stay internal: %s", got)
	}
	expect(t, lena.do(h, "POST", "/api/v1/tickets/"+id+"/comments", `{"body":"Any news?"}`), 201, "a read share comments")
	expect(t, lena.do(h, "POST", "/api/v1/tickets/"+id+"/comments", `{"body":"x","internal":true}`), 403, "but not internally")
	expect(t, lena.do(h, "PATCH", "/api/v1/tickets/"+id, `{"title":"Changed"}`), 403, "a read share cannot change it")

	// Work: changes it, moves it, may be assigned it, attaches files; still cannot share it or see other records.
	w = kai.do(h, "GET", "/api/v1/tickets/"+id, "")
	if got := w.Body.String(); !strings.Contains(got, `"can_update":true`) || !strings.Contains(got, `"moves"`) || !strings.Contains(got, `"can_attach":true`) {
		t.Errorf("a work share works it: %s", got)
	}
	expect(t, kai.do(h, "PATCH", "/api/v1/tickets/"+id, `{"title":"Printer down on 3rd floor","priority":2}`), 200, "a work share changes it")
	expect(t, kai.do(h, "POST", "/api/v1/tickets/"+id+"/transitions", `{"to":"in_progress"}`), 200, "and moves it")
	expect(t, agent.do(h, "PATCH", "/api/v1/tickets/"+id, `{"assignee_id":"`+kai.id+`"}`), 200, "assigned to a work share")
	expect(t, agent.do(h, "PATCH", "/api/v1/tickets/"+other2, `{"assignee_id":"`+kai.id+`"}`), 422, "but not to a record not shared with them")
	expect(t, kai.do(h, "PUT", "/api/v1/tickets/"+id+"/shares/"+managers, `{"access":"work"}`), 403, "a work share cannot pass it on")
	expect(t, kai.do(h, "GET", "/api/v1/tickets/"+other2, ""), 404, "nor see other records")
	expect(t, kai.do(h, "PATCH", "/api/v1/tickets/"+other2, `{"title":"x"}`), 404, "nor change them")

	// The requester's comment reaches the assignee, who sees it only by the share.
	expect(t, pat.do(h, "POST", "/api/v1/tickets/"+id+"/comments", `{"body":"Still broken"}`), 201, "the requester comments")
	if got := kai.do(h, "GET", "/api/v1/notifications", "").Body.String(); !strings.Contains(got, "Still broken") {
		t.Errorf("the assignee by share is told: %s", got)
	}

	if got := agent.do(h, "GET", "/api/v1/tickets/"+id, "").Body.String(); !strings.Contains(got, `"group_name":"Acme IT","access":"work"`) {
		t.Errorf("the record lists its shares: %s", got)
	}
	expect(t, agent.do(h, "DELETE", "/api/v1/tickets/"+id+"/shares/"+managers, ""), 204, "unshared")
	expect(t, lena.do(h, "GET", "/api/v1/tickets/"+id, ""), 404, "gone again")
	expect(t, agent.do(h, "DELETE", "/api/v1/tickets/"+id+"/shares/"+managers, ""), 404, "not shared any more")

	hist := agent.do(h, "GET", "/api/v1/tickets/"+id+"/history", "").Body.String()
	for _, want := range []string{`"new_text":"Acme managers (to read)"`, `"new_text":"Acme IT (to work on)"`, `"old_text":"Acme managers (to read)"`} {
		if !strings.Contains(hist, want) {
			t.Errorf("history lacks %s: %s", want, hist)
		}
	}
}
