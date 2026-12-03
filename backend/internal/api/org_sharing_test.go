package api_test

import (
	"strings"
	"testing"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/ruleruns"
	"github.com/servicelater/servicelater/backend/internal/ruleworker"
)

// orgShareApp is what a customers app does on organizations (the customers app, kept outside the binary, is the full
// version): fields on organizations naming a managers group and an IT team, and an async rule whose script shares each
// incident with its organization's groups, moving the sharing when the incident moves to another organization.
var orgShareApp = map[string][]byte{
	"app.yaml": []byte("apiVersion: 1\nname: orgshare\nversion: 1.0.0\nauthor: t\ndescription: \"Test.\"\n" +
		"permissions: [records:read:incident, records:update:incident]\n"),
	"default/organizations/customer.yaml": []byte(`kind: organization_fields
section: Customer
fields:
  orgshare_managers_group: { type: reference, to: group, label: Managers }
  orgshare_it_group: { type: reference, to: group, label: IT team }
`),
	"default/fields/incident.yaml": []byte(`kind: fields
record_type: incident
section: Customer
fields:
  orgshare_shared_for: { type: text, label: Shared for, visible_when: "false", history: false }
`),
	"default/rules/share.yaml": []byte(`kind: rule
name: share
record_type: incident
timing: async
on: [create, update]
when: >-
  (has(record.organization_id) ? record.organization_id : "") !=
  (has(record.fields.orgshare_shared_for) ? record.fields.orgshare_shared_for : "")
run:
  - action: script
    script: |
      load("sharing.star", "share_with_organization")
      share_with_organization(record)
`),
	"default/scripts/sharing.star": []byte(`def _groups(org_id):
    o = organization(org_id) if org_id else None
    if not o:
        return []
    out = []
    if o.fields.get("orgshare_managers_group"):
        out.append((o.fields["orgshare_managers_group"], "read"))
    if o.fields.get("orgshare_it_group"):
        out.append((o.fields["orgshare_it_group"], "work"))
    return out

def share_with_organization(record):
    now = record.organization_id or ""
    keep = {}
    for g, access in _groups(now):
        keep[g] = access
    for g, _ in _groups(record.fields.get("orgshare_shared_for", "")):
        if g not in keep:
            share(record, g, access = None)
    for g, access in keep.items():
        share(record, g, access = access)
    update(record, {"fields.orgshare_shared_for": now})
`),
}

// Sharing by organization, as a customers app does it: a record takes its requester's organization; the app shares it
// with the organization's managers (to read) and IT team (to work on); moving a record to another organization moves
// the sharing; customers in neither group see only their own records.
func TestAnAppSharesRecordsByOrganization(t *testing.T) {
	h, pool, reg := setupApps(t)
	if err := installBundle(t, pool, reg, &apps.Bundle{Files: orgShareApp}); err != nil {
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
	acme := org(`{"name":"Acme","fields":{"orgshare_managers_group":"` + acmeManagers + `","orgshare_it_group":"` + acmeIT + `"}}`)
	globex := org(`{"name":"Globex","fields":{"orgshare_managers_group":"` + globexManagers + `"}}`)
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

	// Someone of your own files one: it belongs to no organization, and nothing is shared.
	w = agent.do(h, "POST", "/api/v1/tickets", `{"title":"Ours"}`)
	expect(t, w, 201, "filed")
	work()
	if got := agent.do(h, "GET", "/api/v1/tickets/"+decodeBody[struct{ ID string }](t, w).ID, "").Body.String(); strings.Contains(got, `"shares"`) {
		t.Errorf("nothing to share: %s", got)
	}
}

// Apps that come with ServiceLater but are not installed by default would be offered under Admin -> Apps; none ship in
// the binary now (optional first-party apps are installed like any other), so the list is empty and nothing installs.
func TestOptionalFirstPartyAppsInstallFromTheAdminPages(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	if got := admin.do(h, "GET", "/api/v1/apps/available", "").Body.String(); strings.Contains(got, `"name":"core-itsm"`) {
		t.Fatalf("available: %s", got)
	}
	expect(t, agent.do(h, "POST", "/api/v1/apps/available/customers", ""), 403, "installing needs apps:manage")
	expect(t, admin.do(h, "POST", "/api/v1/apps/available/customers", ""), 404, "not in the binary")
	expect(t, admin.do(h, "DELETE", "/api/v1/apps/core-itsm?confirm=core-itsm", ""), 409, "an app installed at every start stays")
}
