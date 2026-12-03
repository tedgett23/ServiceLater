package api_test

import (
	"strings"
	"testing"

	"github.com/servicelater/servicelater/backend/internal/apps"
)

const refManifest = `apiVersion: 1
name: accounts
version: 1.0.0
author: t
description: "Companies, and who records belong to."
dependencies:
  - core-itsm: ">=0.1.0"
permissions:
  - records:read:*
  - records:update:incident
`

const sitesTable = `kind: table
name: sites
label: Site
display: name
fields:
  name: { type: text, label: Name }
  company: { type: reference, to: "table:companies", label: Company }
  contact: { type: reference, to: person, label: Contact }
  team: { type: reference, to: group, label: Team }
`

const refIncidentFields = `kind: fields
record_type: incident
section: Customer
fields:
  accounts_company: { type: reference, to: "table:companies", label: Company }
`

// Reference fields point at a table's row, a person or a group: a save refuses one pointing at nothing, responses
// carry the names to show, pickers list what may be chosen, and CSV files name them (people by email) both ways.
func TestReferenceFieldsPointAtRowsPeopleAndGroups(t *testing.T) {
	h, pool, reg := setupApps(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	lena := newActor(t, h, pool, "lena@x.test", "end_user")
	if err := installBundle(t, pool, reg, &apps.Bundle{Files: map[string][]byte{
		"app.yaml":                      []byte(refManifest),
		"default/tables/companies.yaml": []byte(companiesTable),
		"default/tables/sites.yaml":     []byte(sitesTable),
		"default/fields/incident.yaml":  []byte(refIncidentFields),
	}}); err != nil {
		t.Fatal(err)
	}
	team := makeGroup(t, h, admin, "Site Team")
	acme := decodeBody[struct{ ID string }](t, admin.do(h, "POST", "/api/v1/tables/companies/rows", `{"fields":{"name":"Acme Corp"}}`)).ID
	const nowhere = "0b1c2d3e-0000-4000-8000-000000000000"

	// A row of one table points at another's, at a person and at a group.
	expect(t, admin.do(h, "POST", "/api/v1/tables/sites/rows", `{"fields":{"name":"HQ","company":"`+nowhere+`"}}`), 422, "a company that does not exist")
	expect(t, admin.do(h, "POST", "/api/v1/tables/sites/rows", `{"fields":{"name":"HQ","contact":"`+team+`"}}`), 422, "a group is not a person")
	expect(t, admin.do(h, "POST", "/api/v1/tables/sites/rows", `{"fields":{"name":"HQ","company":"not an id"}}`), 422, "not an id")
	w := admin.do(h, "POST", "/api/v1/tables/sites/rows", `{"fields":{"name":"HQ","company":"`+acme+`","contact":"`+agent.id+`","team":"`+team+`"}}`)
	expect(t, w, 201, "a site")
	site := decodeBody[struct {
		ID        string
		RefLabels map[string]string `json:"ref_labels"`
	}](t, w)
	if site.RefLabels[acme] != "Acme Corp" || site.RefLabels[team] != "Site Team" || site.RefLabels[agent.id] == "" {
		t.Errorf("names to show: %+v", site.RefLabels)
	}
	if got := agent.do(h, "GET", "/api/v1/tables/sites/rows", "").Body.String(); !strings.Contains(got, `"`+acme+`":"Acme Corp"`) {
		t.Errorf("a list names them too: %s", got)
	}

	// Pickers.
	if got := agent.do(h, "GET", "/api/v1/references?to=table:companies&q=acm", "").Body.String(); !strings.Contains(got, `"label":"Acme Corp"`) {
		t.Errorf("company picker: %s", got)
	}
	if got := agent.do(h, "GET", "/api/v1/references?to=person&q=agent@x", "").Body.String(); !strings.Contains(got, agent.id) {
		t.Errorf("person picker: %s", got)
	}
	if got := agent.do(h, "GET", "/api/v1/references?to=group&q=site", "").Body.String(); !strings.Contains(got, team) {
		t.Errorf("group picker: %s", got)
	}
	expect(t, lena.do(h, "GET", "/api/v1/references?to=table:companies", ""), 404, "an end user may not read companies")
	expect(t, agent.do(h, "GET", "/api/v1/references?to=things", ""), 400, "an unknown target")

	// CSV: exported by name (people by email) and read back the same way.
	csv := admin.do(h, "GET", "/api/v1/tables/sites/csv", "").Body.String()
	if !strings.Contains(csv, "HQ,Acme Corp,agent@x.test,Site Team") {
		t.Errorf("export names references: %q", csv)
	}
	expect(t, admin.do(h, "POST", "/api/v1/tables/sites/csv?apply=true", "name,company,contact,team\nBranch,acme corp,agent@x.test,site team\n"), 200, "import by name")
	if got := admin.do(h, "GET", "/api/v1/tables/sites/csv", "").Body.String(); !strings.Contains(got, "Branch,Acme Corp,agent@x.test,Site Team") {
		t.Errorf("imported by name: %q", got)
	}
	w = admin.do(h, "POST", "/api/v1/tables/sites/csv?apply=true", "name,company\nAnnex,Globex\n")
	expect(t, w, 422, "a company that is not in the table")
	if !strings.Contains(w.Body.String(), `\"Globex\" is not in companies`) {
		t.Errorf("says which: %s", w.Body.String())
	}

	// A record's field points at a company: checked on save, named in the record and in the queue.
	expect(t, agent.do(h, "POST", "/api/v1/tickets", `{"title":"Down","fields":{"accounts_company":"`+nowhere+`"}}`), 422, "an incident for no company")
	w = agent.do(h, "POST", "/api/v1/tickets", `{"title":"Printer down","fields":{"accounts_company":"`+acme+`"}}`)
	expect(t, w, 201, "an incident for Acme")
	inc := decodeBody[struct {
		ID        string
		RefLabels map[string]string `json:"ref_labels"`
	}](t, w)
	if inc.RefLabels[acme] != "Acme Corp" {
		t.Errorf("the incident names its company: %+v", inc.RefLabels)
	}
	if got := agent.do(h, "GET", "/api/v1/tickets?type=incident", "").Body.String(); !strings.Contains(got, `"ref_labels":{"`+acme+`":"Acme Corp"}`) {
		t.Errorf("the queue names it: %s", got)
	}
	// History names what a reference pointed at before and after.
	globex := decodeBody[struct{ ID string }](t, admin.do(h, "POST", "/api/v1/tables/companies/rows", `{"fields":{"name":"Globex"}}`)).ID
	expect(t, agent.do(h, "PATCH", "/api/v1/tickets/"+inc.ID, `{"fields":{"accounts_company":"`+globex+`"}}`), 200, "moved to Globex")
	if got := agent.do(h, "GET", "/api/v1/tickets/"+inc.ID+"/history", "").Body.String(); !strings.Contains(got, `"old_text":"Acme Corp","new_text":"Globex"`) {
		t.Errorf("history names the companies, not their ids: %s", got)
	}
	expect(t, admin.do(h, "PATCH", "/api/v1/tables/sites/rows/"+site.ID, `{"fields":{"company":"`+globex+`"}}`), 200, "site moved")
	if got := admin.do(h, "GET", "/api/v1/tables/sites/rows/"+site.ID+"/history", "").Body.String(); !strings.Contains(got, `"`+acme+`":"Acme Corp"`) || !strings.Contains(got, `"`+globex+`":"Globex"`) {
		t.Errorf("a row's history names what its references point at: %s", got)
	}
	expect(t, agent.do(h, "PATCH", "/api/v1/tickets/"+inc.ID, `{"fields":{"accounts_company":"`+acme+`"}}`), 200, "back to Acme")
	// Renaming the company renames it everywhere: only the id is stored.
	expect(t, admin.do(h, "PATCH", "/api/v1/tables/companies/rows/"+acme, `{"fields":{"name":"Acme Inc"}}`), 200, "renamed")
	if got := agent.do(h, "GET", "/api/v1/tickets/"+inc.ID, "").Body.String(); !strings.Contains(got, `"`+acme+`":"Acme Inc"`) {
		t.Errorf("the new name: %s", got)
	}
	// A company in use stays deletable (the record keeps the id and shows it as gone), but cannot be pointed at again.
	expect(t, admin.do(h, "DELETE", "/api/v1/tables/companies/rows/"+acme, ""), 204, "deleted")
	if got := agent.do(h, "GET", "/api/v1/tickets/"+inc.ID, "").Body.String(); strings.Contains(got, "Acme Inc") {
		t.Errorf("no name for a deleted company: %s", got)
	}
	expect(t, agent.do(h, "PATCH", "/api/v1/tickets/"+inc.ID, `{"title":"Printer still down"}`), 200, "other changes still save")
}

// A reference field must say what it points at.
func TestAReferenceFieldNamesWhatItPointsAt(t *testing.T) {
	for _, tc := range []struct{ field, want string }{
		{`{ type: reference, label: X }`, "a reference needs to: person, group, organization or table:<name>"},
		{`{ type: reference, to: things, label: X }`, `got "things"`},
		{`{ type: text, to: person, label: X }`, "only a reference has to:"},
	} {
		_, err := (&apps.Bundle{Files: map[string][]byte{
			"app.yaml":                  []byte("apiVersion: 1\nname: accounts\nversion: 1.0.0\ndescription: d\n"),
			"default/tables/sites.yaml": []byte("kind: table\nname: sites\nlabel: Site\ndisplay: name\nfields:\n  name: { type: text, label: Name }\n  x: " + tc.field + "\n"),
		}}).Compile()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", tc.field, tc.want, err)
		}
	}
}

// Security review M4: the directory's details are for users:read. Without it a person picker finds people by name
// only (three characters at least) and gives names, never emails; group member lists are refused.
func TestThePersonPickerKeepsTheDirectoryToThoseWhoMayReadIt(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	lena := newActor(t, h, pool, "lena@acme.test", "end_user")
	g := makeGroup(t, h, admin, "Desk", agent)
	expect(t, admin.do(h, "PATCH", "/api/v1/users/"+agent.id, `{"name":"Ada Agent"}`), 200, "a name that is not an address")
	expect(t, admin.do(h, "PATCH", "/api/v1/users/"+admin.id, `{"name":"Boss"}`), 200, "nor is this")

	if got := lena.do(h, "GET", "/api/v1/references?to=person&q=ada", "").Body.String(); !strings.Contains(got, agent.id) || strings.Contains(got, "@") {
		t.Errorf("by name, names only: %s", got)
	}
	if got := lena.do(h, "GET", "/api/v1/references?to=person&q=x.test", "").Body.String(); got != "[]\n" && got != "[]" {
		t.Errorf("not by email: %s", got)
	}
	if got := lena.do(h, "GET", "/api/v1/references?to=person&q=ad", "").Body.String(); strings.Contains(got, agent.id) {
		t.Errorf("at least three characters: %s", got)
	}
	if got := agent.do(h, "GET", "/api/v1/references?to=person&q=x.test", "").Body.String(); !strings.Contains(got, `"detail":"agent@x.test"`) {
		t.Errorf("users:read finds by email, with emails: %s", got)
	}
	expect(t, lena.do(h, "GET", "/api/v1/groups/"+g+"/members", ""), 403, "an end user lists no group's members")
	expect(t, agent.do(h, "GET", "/api/v1/groups/"+g+"/members", ""), 200, "an agent does")
}
