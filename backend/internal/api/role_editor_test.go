package api_test

import (
	"slices"
	"strings"
	"testing"
)

type roleOut struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	App         string   `json:"app"`
	Edited      bool     `json:"edited"`
}

// Roles are made and changed in Admin → Roles as an app would ship them: in an app's studio layer, a shipped role
// keeping only what changed, and undone back to the app's version (or away, for one made here).
func TestRolesAreMadeAndChangedHereAsAnAppWould(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")

	night := `{"app":"core-itsm","label":"Night shift","description":"Works incidents overnight.","permissions":["records:update:incident","records:read:incident"]}`
	expect(t, agent.do(h, "PUT", "/api/v1/roles/night-shift", night), 403, "an agent")
	w := admin.do(h, "PUT", "/api/v1/roles/night-shift", night)
	expect(t, w, 200, "a new role")
	got := decodeBody[roleOut](t, w)
	if got.App != "core-itsm" || got.Label != "Night shift" || !got.Edited || !slices.Equal(got.Permissions, []string{"records:read:incident", "records:update:incident"}) {
		t.Errorf("made: %+v", got)
	}
	// It can be granted like any role.
	expect(t, admin.do(h, "POST", "/api/v1/roles/night-shift/grants", `{"user_id":"`+agent.id+`"}`), 201, "granted")

	// Changed: the same app, whatever is sent; a role cannot move between apps.
	expect(t, admin.do(h, "PUT", "/api/v1/roles/night-shift", strings.Replace(night, `"core-itsm"`, `"incident-management"`, 1)), 422, "moving it")
	w = admin.do(h, "PUT", "/api/v1/roles/night-shift", `{"label":"Night desk","permissions":["records:read:incident"]}`)
	expect(t, w, 200, "changed")
	if got := decodeBody[roleOut](t, w); got.Label != "Night desk" || len(got.Permissions) != 1 || got.Description != "" {
		t.Errorf("changed: %+v", got)
	}

	for body, why := range map[string]string{
		`{"app":"core-itsm","label":"X","permissions":["records:fly:incident"]}`: "permissions",
		`{"app":"core-itsm","label":"","permissions":["users:read"]}`:            "label is required",
		`{"label":"X","permissions":["users:read"]}`:                             "the app it goes in",
	} {
		w := admin.do(h, "PUT", "/api/v1/roles/other-role", body)
		if w.Code != 422 || !strings.Contains(w.Body.String(), why) {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	expect(t, admin.do(h, "PUT", "/api/v1/roles/admin", night), 422, "a built-in role")

	// A role the app ships: changed here, then back to the app's version.
	before := decodeBody[roleOut](t, admin.do(h, "GET", "/api/v1/roles/ticket-viewer", ""))
	w = admin.do(h, "PUT", "/api/v1/roles/ticket-viewer", `{"label":"`+before.Label+`","description":"`+before.Description+`","permissions":["records:read:*","users:read"]}`)
	expect(t, w, 200, "a shipped role")
	if got := decodeBody[roleOut](t, w); !got.Edited || !slices.Contains(got.Permissions, "users:read") || got.Label != before.Label {
		t.Errorf("shipped, changed: %+v", got)
	}
	w = admin.do(h, "DELETE", "/api/v1/roles/ticket-viewer/edits", "")
	expect(t, w, 200, "back to the app's")
	if got := decodeBody[roleOut](t, w); got.Edited || !slices.Equal(got.Permissions, before.Permissions) {
		t.Errorf("reset: %+v, was %+v", got, before)
	}
	expect(t, admin.do(h, "DELETE", "/api/v1/roles/ticket-viewer/edits", ""), 404, "no edits left")

	// One made here goes away, grants and all.
	expect(t, admin.do(h, "DELETE", "/api/v1/roles/night-shift/edits", ""), 204, "removed")
	expect(t, admin.do(h, "GET", "/api/v1/roles/night-shift", ""), 404, "gone")
}
