package api_test

import (
	"strings"
	"testing"
)

// A custom app's records are private: the agent's records:<verb>:* does not cover its types until an admin lets the
// agent role (or everyone) see them, per app; grants that name the type (the app's own role) always count; only
// someone who may manage roles chooses; and the navigation, search and lists follow.
func TestACustomAppsRecordsArePrivate(t *testing.T) {
	h, pool, reg := setupApps(t)
	if err := installBundle(t, pool, reg, tylerBundle(t)); err != nil { // the app's records as it comes: private
		t.Fatal(err)
	}
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	keeper := newActor(t, h, pool, "keeper@x.test", "agent")
	expect(t, admin.do(h, "POST", "/api/v1/roles/thing-keeper/grants", `{"user_id":"`+keeper.id+`"}`), 201, "granting the app's own role")

	thing := decodeBody[thingDTO](t, admin.do(h, "POST", "/api/v1/tickets", `{"type":"tyler_thing","title":"Secret lamp"}`))
	if thing.Reference == "" {
		t.Fatal("an admin files a Thing")
	}
	access := decodeBody[appAccessBody](t, admin.do(h, "GET", "/api/v1/apps/tyler/record-access", ""))
	if access.Visibility != "roles" || strings.Join(access.Roles, ",") != "admin" || access.Set || len(access.Types) != 1 {
		t.Fatalf("the default: %+v", access)
	}

	hidden := func(a actor, what string) {
		t.Helper()
		expect(t, a.do(h, "GET", "/api/v1/tickets/"+thing.Reference, ""), 404, what+": opening it")
		if list := a.do(h, "GET", "/api/v1/tickets?type=tyler_thing", "").Body.String(); strings.Contains(list, thing.Reference) {
			t.Errorf("%s: listing it: %s", what, list)
		}
		if s := a.do(h, "GET", "/api/v1/sections", "").Body.String(); strings.Contains(s, `"app":"tyler"`) {
			t.Errorf("%s: its section: %s", what, s)
		}
		refusal(t, a.do(h, "POST", "/api/v1/tickets", `{"type":"tyler_thing","title":"Mine"}`), 403, "records:create:tyler_thing", what+": filing one")
	}
	seen := func(a actor, what string) {
		t.Helper()
		expect(t, a.do(h, "GET", "/api/v1/tickets/"+thing.Reference, ""), 200, what+": opening it")
		if s := a.do(h, "GET", "/api/v1/sections", "").Body.String(); !strings.Contains(s, `"app":"tyler"`) {
			t.Errorf("%s: no section: %s", what, s)
		}
	}
	hidden(agent, "an agent")
	seen(keeper, "someone holding the app's own role")
	if me := agent.do(h, "GET", "/api/v1/auth/me", "").Body.String(); !strings.Contains(me, "!private:tyler_thing") {
		t.Errorf("the agent's permissions carry the marker: %s", me)
	}

	refusal(t, agent.do(h, "PUT", "/api/v1/apps/tyler/record-access", `{"visibility":"everyone"}`), 403, "", "an agent opening it")
	refusal(t, admin.do(h, "PUT", "/api/v1/apps/tyler/record-access", `{"visibility":"roles","roles":[]}`), 422, "at least one role", "no roles")
	refusal(t, admin.do(h, "PUT", "/api/v1/apps/tyler/record-access", `{"visibility":"roles","roles":["nope"]}`), 422, "no role nope", "a role that is not")
	refusal(t, admin.do(h, "PUT", "/api/v1/apps/tyler/record-access", `{"visibility":"some"}`), 422, "roles or everyone", "a visibility that is not")

	// The agent role, chosen for this app: agents see it; the other app types (none here) would stay as they are.
	w := admin.do(h, "PUT", "/api/v1/apps/tyler/record-access", `{"visibility":"roles","roles":["agent","admin","agent"]}`)
	expect(t, w, 200, "letting agents see it")
	if got := decodeBody[appAccessBody](t, w); strings.Join(got.Roles, ",") != "admin,agent" || !got.Set {
		t.Errorf("saved: %+v", got)
	}
	seen(agent, "an agent once the agent role may")
	expect(t, agent.do(h, "POST", "/api/v1/tickets", `{"type":"tyler_thing","title":"Mine"}`), 201, "an agent filing one")

	// Back to admins only, then open to everyone who works every type.
	expect(t, admin.do(h, "PUT", "/api/v1/apps/tyler/record-access", `{"visibility":"roles","roles":["admin"]}`), 200, "admins only")
	hidden(agent, "an agent, admins only again")
	expect(t, admin.do(h, "PUT", "/api/v1/apps/tyler/record-access", `{"visibility":"everyone"}`), 200, "everyone")
	seen(agent, "an agent, everyone")
	expect(t, admin.do(h, "GET", "/api/v1/apps/incident-management/record-access", ""), 200, "an app with no types of its own")
	expect(t, admin.do(h, "GET", "/api/v1/apps/no-such-app/record-access", ""), 404, "an app that is not there")
}

type appAccessBody struct {
	Visibility string   `json:"visibility"`
	Roles      []string `json:"roles"`
	Set        bool     `json:"set"`
	Types      []struct {
		Type string `json:"type"`
	} `json:"types"`
}
