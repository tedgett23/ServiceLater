package api_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/servicelater/servicelater/backend/internal/apps"
)

// Admin → Apps → New app: an app made here, its manifest edited (new permissions approved by an admin), a definition
// added in an editor, and the whole app downloaded with that edit folded into default/, ready to install elsewhere.
func TestAnAppIsMadeEditedAndDownloadedHere(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")

	expect(t, agent.do(h, "POST", "/api/v1/apps", `{"name":"my-team","description":"x"}`), 403, "an agent")
	w := admin.do(h, "POST", "/api/v1/apps", `{"name":"my-team","description":"What my team does","dependencies":[{"name":"core-itsm","constraint":">=0.1.0"}]}`)
	expect(t, w, 201, "made")
	expect(t, admin.do(h, "POST", "/api/v1/apps", `{"name":"my-team","description":"again"}`), 409, "the name is taken")
	expect(t, admin.do(h, "POST", "/api/v1/apps", `{"name":"core-itsm","description":"mine"}`), 409, "a first-party name")

	// The manifest, as the form has it, gains a permission and a navigation section.
	got := decodeBody[struct {
		Definition apps.Manifest `json:"definition"`
		YAML       string        `json:"yaml"`
	}](t, admin.do(h, "GET", "/api/v1/apps/my-team/manifest", ""))
	if got.Definition.Version != apps.NewAppVersion || !strings.Contains(got.YAML, "core-itsm") {
		t.Fatalf("manifest: %+v", got)
	}
	m := got.Definition
	m.Permissions = []string{"records:read:incident"}
	m.Section = &apps.NavSection{Label: "My team", Icon: "people"}
	body, _ := json.Marshal(map[string]any{"definition": m})
	check := admin.do(h, "POST", "/api/v1/apps/my-team/manifest/check", string(body))
	expect(t, check, 200, "checked")
	if !strings.Contains(check.Body.String(), `"new_permissions":["records:read:incident"]`) {
		t.Errorf("the plan names the new permission: %s", check.Body)
	}
	renamed := strings.Replace(string(body), `"name":"my-team"`, `"name":"your-team"`, 1)
	expect(t, admin.do(h, "PUT", "/api/v1/apps/my-team/manifest", renamed), 422, "renaming")
	expect(t, admin.do(h, "PUT", "/api/v1/apps/my-team/manifest", string(body)), 200, "saved")
	// Regressed: a change to the manifest alone (same version, same definitions) was taken as no change.
	expect(t, admin.do(h, "PUT", "/api/v1/apps/my-team/manifest", `{"yaml":"apiVersion: 1\nname: my-team\nversion: 0.1.0\ndescription: Only this changed\npermissions: [records:read:incident]\n"}`), 200, "a description alone")
	if got := admin.do(h, "GET", "/api/v1/apps/my-team/manifest", "").Body.String(); !strings.Contains(got, "Only this changed") {
		t.Errorf("the description is kept: %s", got)
	}
	expect(t, admin.do(h, "PUT", "/api/v1/apps/my-team/manifest", string(body)), 200, "saved again")
	expect(t, admin.do(h, "PUT", "/api/v1/apps/core-itsm/manifest", `{"yaml":"apiVersion: 1\nname: core-itsm\nversion: 9.9.9\ndescription: x\n"}`), 409, "a first-party manifest")

	// A template made in the definition editor belongs to the app.
	expect(t, admin.do(h, "PUT", "/api/v1/definitions/notification/my-team/hello", `{"definition":{"title":"Hello {{record.reference}}","channels":["in_app"]}}`), 200, "a template")
	app := admin.do(h, "GET", "/api/v1/apps/my-team", "")
	expect(t, app, 200, "the app")
	if !strings.Contains(app.Body.String(), `"kind":"notification","name":"hello","edited":true`) || !strings.Contains(app.Body.String(), `"records:read:incident"`) {
		t.Errorf("the app: %s", app.Body)
	}

	// Downloaded: one layer, installable elsewhere.
	w = admin.do(h, "GET", "/api/v1/apps/my-team/download", "")
	expect(t, w, 200, "downloaded")
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, "my-team-0.1.0.zip") {
		t.Errorf("file name: %s", cd)
	}
	b, err := apps.LoadArchive(w.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Files["default/notifications/hello.yaml"]; !ok {
		t.Errorf("the edit is folded into default/: %v", keys(b.Files))
	}
	if !strings.Contains(string(b.Files["app.yaml"]), "label: My team") {
		t.Errorf("the edited manifest: %s", b.Files["app.yaml"])
	}
	if _, err := b.Compile(); err != nil {
		t.Errorf("it compiles: %v", err)
	}
}

func keys(m map[string][]byte) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	return out
}
