package api_test

import (
	"strings"
	"testing"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/ruleruns"
	"github.com/servicelater/servicelater/backend/internal/ruleworker"
)

// The customers app (first-party, not installed by default), on the platform's organizations: a record takes its
// requester's organization; the app shares it with the organization's managers (to read) and IT team (to work on);
// moving a record to another organization moves the sharing; customers in neither group see only their own records.
func TestTheCustomersApp(t *testing.T) {
	h, pool, reg := setupApps(t)
	b, err := apps.LoadBundled("customers")
	if err != nil {
		t.Fatal(err)
	}
	if err := installBundle(t, pool, reg, b); err != nil {
		t.Fatal(err)
	}
	work := func() { runJobs(t, pool, ruleruns.Kind, ruleworker.Handler(pool, reg)) }

	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	pat := newActor(t, h, pool, "pat@acme.test", "end_user")   // an Acme employee
	pam := newActor(t, h, pool, "pam@acme.test", "end_user")   // another, in neither group
	mona := newActor(t, h, pool, "mona@acme.test", "end_user") // Acme's manager
	ivan := newActor(t, h, pool, "ivan@acme.test", "end_user") // Acme's IT person
	gina := newActor(t, h, pool, "gina@globex.test", "end_user")
	acmeManagers := makeGroup(t, h, admin, "Acme managers", mona)
	acmeIT := makeGroup(t, h, admin, "Acme IT", ivan)
	globexManagers := makeGroup(t, h, admin, "Globex managers", gina)

	org := func(body string) string {
		w := admin.do(h, "POST", "/api/v1/organizations", body)
		expect(t, w, 201, "an organization")
		return decodeBody[struct{ ID string }](t, w).ID
	}
	acme := org(`{"name":"Acme","fields":{"customers_domains":"acme.test","customers_managers_group":"` + acmeManagers + `","customers_it_group":"` + acmeIT + `"}}`)
	globex := org(`{"name":"Globex","fields":{"customers_managers_group":"` + globexManagers + `"}}`)
	for _, p := range []actor{pat, pam, mona, ivan} {
		expect(t, admin.do(h, "PATCH", "/api/v1/users/"+p.id, `{"organization_id":"`+acme+`"}`), 200, "an Acme person")
	}
	expect(t, admin.do(h, "PATCH", "/api/v1/users/"+gina.id, `{"organization_id":"`+globex+`"}`), 200, "a Globex person")
	if got := admin.do(h, "GET", "/api/v1/organizations/"+acme, "").Body.String(); !strings.Contains(got, `"`+acmeIT+`":"Acme IT"`) {
		t.Errorf("the organization's groups by name: %s", got)
	}

	// Pat files an incident: it is Acme's, and once the app has run, Acme's groups have it.
	w := pat.do(h, "POST", "/api/v1/tickets", `{"title":"Printer down"}`)
	expect(t, w, 201, "filed")
	inc := decodeBody[struct {
		ID             string
		OrganizationID string `json:"organization_id"`
	}](t, w)
	if inc.OrganizationID != acme {
		t.Fatalf("the incident takes Pat's organization: %+v", inc)
	}
	work()
	expect(t, mona.do(h, "GET", "/api/v1/tickets/"+inc.ID, ""), 200, "Acme's manager reads it")
	expect(t, mona.do(h, "PATCH", "/api/v1/tickets/"+inc.ID, `{"priority":1}`), 403, "but does not change it")
	expect(t, ivan.do(h, "PATCH", "/api/v1/tickets/"+inc.ID, `{"priority":2}`), 200, "Acme's IT works on it")
	expect(t, ivan.do(h, "PATCH", "/api/v1/tickets/"+inc.ID, `{"organization_id":"`+globex+`"}`), 403, "but cannot move it to another organization")
	expect(t, pam.do(h, "GET", "/api/v1/tickets/"+inc.ID, ""), 404, "another Acme employee does not see it")
	expect(t, gina.do(h, "GET", "/api/v1/tickets/"+inc.ID, ""), 404, "nor does Globex")
	if got := agent.do(h, "GET", "/api/v1/tickets/"+inc.ID, "").Body.String(); !strings.Contains(got, `"organization_name":"Acme"`) ||
		!strings.Contains(got, `"group_name":"Acme IT","access":"work"`) || !strings.Contains(got, `"group_name":"Acme managers","access":"read"`) {
		t.Errorf("an agent sees the organization and its shares: %s", got)
	}

	// An agent moves it to Globex: Acme's groups lose it, Globex's managers get it.
	expect(t, agent.do(h, "PATCH", "/api/v1/tickets/"+inc.ID, `{"organization_id":"`+globex+`"}`), 200, "moved to Globex")
	work()
	expect(t, mona.do(h, "GET", "/api/v1/tickets/"+inc.ID, ""), 404, "Acme's manager no longer")
	expect(t, ivan.do(h, "GET", "/api/v1/tickets/"+inc.ID, ""), 404, "nor Acme's IT")
	w = gina.do(h, "GET", "/api/v1/tickets/"+inc.ID, "")
	expect(t, w, 200, "Globex's manager now")
	if strings.Contains(w.Body.String(), "pat@acme.test") {
		t.Errorf("Globex's manager learns the name of Acme's requester: %s", w.Body.String())
	}
	expect(t, pat.do(h, "GET", "/api/v1/tickets/"+inc.ID, ""), 200, "the requester always")

	// Globex gets an IT team later: its existing records are shared with it once share-organization-records runs.
	gus := newActor(t, h, pool, "gus@globex.test", "end_user")
	globexIT := makeGroup(t, h, admin, "Globex IT", gus)
	expect(t, admin.do(h, "PATCH", "/api/v1/organizations/"+globex, `{"fields":{"customers_it_group":"`+globexIT+`"}}`), 200, "Globex gets an IT team")
	expect(t, gus.do(h, "GET", "/api/v1/tickets/"+inc.ID, ""), 404, "not until the workflow runs")
	startFlowWorker(t, pool, reg)
	w = admin.do(h, "POST", "/api/v1/workflow-runs", `{"workflow":"customers/share-organization-records","vars":{"organization":"globex"}}`)
	expect(t, w, 201, "started")
	runID := decodeBody[run](t, w).ID
	waitFor(t, "the run to finish", func() bool {
		r := decodeBody[run](t, admin.do(h, "GET", "/api/v1/workflow-runs/"+runID, ""))
		if r.Status == "failed" {
			t.Fatalf("the run failed: %s", r.Error)
		}
		return r.Status == "done"
	})
	expect(t, gus.do(h, "PATCH", "/api/v1/tickets/"+inc.ID, `{"priority":3}`), 200, "Globex's IT works on it now")
	expect(t, gina.do(h, "GET", "/api/v1/tickets/"+inc.ID, ""), 200, "and its managers still read it")
	expect(t, admin.do(h, "POST", "/api/v1/workflow-runs", `{"workflow":"customers/share-organization-records","vars":{"organization":"Nope"}}`), 201, "an unknown organization starts, then fails")

	// Someone of your own files one: it belongs to no organization, and nothing is shared.
	w = agent.do(h, "POST", "/api/v1/tickets", `{"title":"Ours"}`)
	expect(t, w, 201, "filed")
	work()
	if got := agent.do(h, "GET", "/api/v1/tickets/"+decodeBody[struct{ ID string }](t, w).ID, "").Body.String(); strings.Contains(got, `"shares"`) {
		t.Errorf("nothing to share: %s", got)
	}
}

// Apps that come with ServiceLater but are not installed by default are offered under Admin -> Apps: installed from
// there (permissions approved by shipping), then removable again, unlike the ones installed at every start.
func TestOptionalFirstPartyAppsInstallFromTheAdminPages(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	if got := admin.do(h, "GET", "/api/v1/apps/available", "").Body.String(); !strings.Contains(got, `"name":"customers"`) || strings.Contains(got, `"name":"core-itsm"`) {
		t.Fatalf("available: %s", got)
	}
	expect(t, agent.do(h, "POST", "/api/v1/apps/available/customers", ""), 403, "installing needs apps:manage")
	expect(t, admin.do(h, "POST", "/api/v1/apps/available/nope", ""), 404, "not one of ours")
	w := admin.do(h, "POST", "/api/v1/apps/available/customers", "")
	expect(t, w, 200, "installed")
	if !strings.Contains(w.Body.String(), `share-organization-records`) {
		t.Errorf("the plan: %s", w.Body.String())
	}
	if got := admin.do(h, "GET", "/api/v1/apps/available", "").Body.String(); strings.Contains(got, "customers") {
		t.Errorf("no longer offered: %s", got)
	}
	if got := admin.do(h, "GET", "/api/v1/organizations/fields", "").Body.String(); !strings.Contains(got, "customers_managers_group") {
		t.Errorf("its organization fields: %s", got)
	}
	expect(t, admin.do(h, "DELETE", "/api/v1/apps/core-itsm?confirm=core-itsm", ""), 409, "an app installed at every start stays")
	expect(t, admin.do(h, "DELETE", "/api/v1/apps/customers?confirm=customers", ""), 204, "an optional one goes")
}
