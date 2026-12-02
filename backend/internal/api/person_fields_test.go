package api_test

import (
	"strings"
	"testing"

	"github.com/servicelater/servicelater/backend/internal/apps"
)

const personCompany = `kind: person_fields
section: Customer
fields:
  accounts_company: { type: reference, to: "table:companies", label: Company }
  accounts_vip: { type: boolean, label: VIP }
`

const companyFromRequester = `kind: rule
name: company-from-requester
record_type: incident
timing: before
on: [create]
when: has(record.requester_fields.accounts_company) && !has(record.fields.accounts_company)
run:
  - action: set
    field: fields.accounts_company
    value: =record.requester_fields.accounts_company
`

// An app adds fields to people: admins set them on the person (checked like any field, references included), the
// person reads their own, agents (users:read) read anyone's, every change is in the person's history, and a rule
// reads the requester's to fill in a new incident's company.
func TestAnAppAddsFieldsToPeople(t *testing.T) {
	h, pool, reg := setupApps(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	lena := newActor(t, h, pool, "lena@x.test", "end_user")
	if err := installBundle(t, pool, reg, &apps.Bundle{Files: map[string][]byte{
		"app.yaml":                      []byte(refManifest),
		"default/tables/companies.yaml": []byte(companiesTable),
		"default/fields/incident.yaml":  []byte(refIncidentFields),
		"default/people/customer.yaml":  []byte(personCompany),
		"default/rules/company.yaml":    []byte(companyFromRequester),
	}}); err != nil {
		t.Fatal(err)
	}
	acme := decodeBody[struct{ ID string }](t, admin.do(h, "POST", "/api/v1/tables/companies/rows", `{"fields":{"name":"Acme Corp"}}`)).ID

	if got := lena.do(h, "GET", "/api/v1/people/fields", "").Body.String(); !strings.Contains(got, `"section":"Customer"`) || !strings.Contains(got, `"accounts_company"`) {
		t.Fatalf("the fields: %s", got)
	}

	expect(t, admin.do(h, "PATCH", "/api/v1/users/"+lena.id, `{"fields":{"accounts_company":"0b1c2d3e-0000-4000-8000-000000000000"}}`), 422, "a company that does not exist")
	expect(t, admin.do(h, "PATCH", "/api/v1/users/"+lena.id, `{"fields":{"accounts_vip":"very"}}`), 422, "not yes or no")
	expect(t, admin.do(h, "PATCH", "/api/v1/users/"+lena.id, `{"fields":{"other":"x"}}`), 422, "a field no app adds")
	expect(t, agent.do(h, "PATCH", "/api/v1/users/"+lena.id, `{"fields":{"accounts_vip":true}}`), 403, "an agent may not change people")
	expect(t, admin.do(h, "PATCH", "/api/v1/users/"+lena.id, `{"fields":{"accounts_company":"`+acme+`","accounts_vip":true}}`), 200, "set")

	got := admin.do(h, "GET", "/api/v1/users/"+lena.id, "").Body.String()
	if !strings.Contains(got, `"accounts_company":"`+acme+`"`) || !strings.Contains(got, `"`+acme+`":"Acme Corp"`) {
		t.Errorf("the person carries them, named: %s", got)
	}
	expect(t, admin.do(h, "PATCH", "/api/v1/users/"+lena.id, `{"fields":{"accounts_vip":null}}`), 200, "cleared one")
	hist := admin.do(h, "GET", "/api/v1/users/"+lena.id+"/history", "").Body.String()
	if !strings.Contains(hist, `"field":"accounts_vip","old":true`) || !strings.Contains(hist, `"`+acme+`":"Acme Corp"`) {
		t.Errorf("history: %s", hist)
	}

	// Lena files an incident: the rule copies her company onto it, reading her fields as her.
	w := lena.do(h, "POST", "/api/v1/tickets", `{"title":"Printer down"}`)
	expect(t, w, 201, "filed")
	if got := w.Body.String(); !strings.Contains(got, `"accounts_company":"`+acme+`"`) {
		t.Errorf("the incident has her company: %s", got)
	}
	// An agent filing for her: the agent reads her fields (users:read), so the rule still fills it.
	w = agent.do(h, "POST", "/api/v1/tickets", `{"title":"Monitor flickers","requester_id":"`+lena.id+`"}`)
	expect(t, w, 201, "filed for her")
	if got := w.Body.String(); !strings.Contains(got, `"accounts_company":"`+acme+`"`) {
		t.Errorf("filed for her, with her company: %s", got)
	}
	// Someone with no company: nothing is set.
	w = agent.do(h, "POST", "/api/v1/tickets", `{"title":"Mouse broken"}`)
	if got := w.Body.String(); !strings.Contains(got, `"fields":{}`) {
		t.Errorf("no company to copy: %s", got)
	}
}

// Fields added to people start with the app's name, are never required and have no conditions.
func TestFieldsAddedToPeopleAreChecked(t *testing.T) {
	for _, tc := range []struct{ field, want string }{
		{`company: { type: text, label: Company }`, "starts with the app's name, accounts_"},
		{`accounts_x: { type: text, label: X, required: true }`, "cannot be required"},
		{`accounts_x: { type: text, label: X, visible_when: "true" }`, "have no conditions"},
		{`email: { type: text, label: X }`, "people have a field of their own called email"},
	} {
		_, err := (&apps.Bundle{Files: map[string][]byte{
			"app.yaml":                   []byte(refManifest),
			"default/people/people.yaml": []byte("kind: person_fields\nsection: S\nfields:\n  " + tc.field + "\n"),
		}}).Compile()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", tc.field, tc.want, err)
		}
	}
}
