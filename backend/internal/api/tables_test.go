package api_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/servicelater/servicelater/backend/internal/apps"
)

const companiesTable = `kind: table
name: companies
label: Company
plural: Companies
display: name
fields:
  name:
    type: text
    label: Name
    max_length: 200
  domain:
    type: text
    label: Email domain
  tier:
    type: choice
    label: Tier
    options:
      - {value: gold, label: Gold}
      - {value: silver, label: Silver}
`

// installTables installs an app with a companies table.
func installTables(t *testing.T, pool *pgxpool.Pool, reg *apps.Registry) {
	t.Helper()
	c, err := (&apps.Bundle{Files: map[string][]byte{
		"app.yaml":                      []byte("apiVersion: 1\nname: accounts\nversion: 1.0.0\ndescription: Tables test.\n"),
		"default/tables/companies.yaml": []byte(companiesTable),
	}}).Compile()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apps.Install(context.Background(), pool, c, apps.InstallOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// An app's table: admins add, change and delete rows (data:write:*), agents read them (data:read:*), end users
// see no table at all; names are unique, fields are checked, and each change is in the row's history.
func TestAnAppsTableHoldsRowsAsItsPermissionsSay(t *testing.T) {
	h, pool, reg := setupApps(t)
	installTables(t, pool, reg)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	lena := newActor(t, h, pool, "lena@x.test", "end_user")

	if got := admin.do(h, "GET", "/api/v1/tables", "").Body.String(); !strings.Contains(got, `"name":"companies"`) || !strings.Contains(got, `"can_write":true`) {
		t.Fatalf("tables: %s", got)
	}
	if got := lena.do(h, "GET", "/api/v1/tables", "").Body.String(); strings.Contains(got, "companies") {
		t.Errorf("an end user sees no table: %s", got)
	}
	expect(t, lena.do(h, "GET", "/api/v1/tables/companies/rows", ""), 404, "an end user's rows")

	w := admin.do(h, "POST", "/api/v1/tables/companies/rows", `{"fields":{"name":"Acme Corp","domain":"acme.example","tier":"gold"}}`)
	expect(t, w, 201, "added")
	acme := decodeBody[struct {
		ID      string
		Display string
	}](t, w)
	if acme.Display != "Acme Corp" {
		t.Errorf("named by its name: %+v", acme)
	}
	expect(t, admin.do(h, "POST", "/api/v1/tables/companies/rows", `{"fields":{"name":"ACME CORP"}}`), 409, "a name taken (any case)")
	expect(t, admin.do(h, "POST", "/api/v1/tables/companies/rows", `{"fields":{"name":"Bad","tier":"platinum"}}`), 422, "a choice it does not offer")
	expect(t, admin.do(h, "POST", "/api/v1/tables/companies/rows", `{"fields":{"domain":"x.example"}}`), 422, "no name")
	expect(t, agent.do(h, "POST", "/api/v1/tables/companies/rows", `{"fields":{"name":"Agent Co"}}`), 403, "an agent adding")

	list := agent.do(h, "GET", "/api/v1/tables/companies/rows?q=acme", "")
	expect(t, list, 200, "an agent reads")
	if !strings.Contains(list.Body.String(), `"total":1`) {
		t.Errorf("found by name: %s", list.Body)
	}
	expect(t, admin.do(h, "PATCH", "/api/v1/tables/companies/rows/"+acme.ID, `{"fields":{"tier":"silver","domain":null}}`), 200, "changed")
	got := agent.do(h, "GET", "/api/v1/tables/companies/rows/"+acme.ID, "").Body.String()
	if !strings.Contains(got, `"tier":"silver"`) || strings.Contains(got, "acme.example") {
		t.Errorf("after the change: %s", got)
	}
	hist := agent.do(h, "GET", "/api/v1/tables/companies/rows/"+acme.ID+"/history", "").Body.String()
	if !strings.Contains(hist, `"action":"created"`) || !strings.Contains(hist, `"field":"fields.tier","old":"gold","new":"silver"`) {
		t.Errorf("history: %s", hist)
	}
	expect(t, admin.do(h, "DELETE", "/api/v1/tables/companies/rows/"+acme.ID, ""), 204, "deleted")
	expect(t, agent.do(h, "GET", "/api/v1/tables/companies/rows/"+acme.ID, ""), 404, "gone")
}

// A table's CSV: exported as columns of fields, imported by name (changing what matches, adding the rest), checked
// first, refused with every problem unless problems are skipped.
func TestAnAppsTableImportsAndExportsCSV(t *testing.T) {
	h, pool, reg := setupApps(t)
	installTables(t, pool, reg)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	expect(t, admin.do(h, "POST", "/api/v1/tables/companies/rows", `{"fields":{"name":"Acme Corp","tier":"gold"}}`), 201, "added")

	send := func(q, body string) *httptest.ResponseRecorder {
		return admin.do(h, "POST", "/api/v1/tables/companies/csv"+q, body)
	}
	file := "name,Email domain,tier\nacme corp,acme.example,\nGlobex,globex.example,silver\nInitech,,platinum\n"
	w := send("", file)
	expect(t, w, 200, "previewed")
	if b := w.Body.String(); !strings.Contains(b, `"added":1`) || !strings.Contains(b, `"updated":1`) || !strings.Contains(b, `"line":4`) {
		t.Errorf("preview: %s", b)
	}
	expect(t, send("?apply=true", file), 422, "a file with a problem")
	expect(t, send("?apply=true&skip_errors=true", file), 200, "the rest brought in")
	csv := admin.do(h, "GET", "/api/v1/tables/companies/csv", "").Body.String()
	if !strings.Contains(csv, "Acme Corp,acme.example,gold") || !strings.Contains(csv, "Globex,globex.example,silver") || strings.Contains(csv, "Initech") {
		t.Errorf("export:\n%s", csv)
	}
}
