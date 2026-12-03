package workflowengine_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/workflow"
)

const directoryPerms = "[records:read:*, users:manage, users:read, groups:manage, data:read:companies, data:write:companies]"

// A script brings in directory data, as an import does: rows of an app's table, groups, people with a field pointing
// at a row and a password, and memberships, each matched by name or email and brought up to date when run again.
// role "agent" raises an end user; it never lowers anyone or touches an admin.
func TestAScriptBringsInRowsGroupsAndPeople(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	src := `
put_row("companies", "Acme", {"domains": "acme.test"})
put_group("Acme Service Desk", description="Acme's own desk")
c = find_row("companies", "Acme")
put_person("Pat@Acme.test", name="Pat Doe", fields={"importer_company": c.id if c else None}, password="Password123")
put_person("ivan@acme.test", name="Ivan", password="Password123")
put_person("ivan@acme.test", role="agent")
put_person("agent@x.test", role="end_user")
add_member("Acme Service Desk", "ivan@acme.test")
`
	files := map[string][]byte{
		"app.yaml":                      []byte("apiVersion: 1\nname: importer\nversion: 1.0.0\nauthor: t\ndescription: \"Test.\"\npermissions: " + directoryPerms + "\n"),
		"default/workflows/import.yaml": []byte(pageFlow(src)),
		"default/tables/companies.yaml": []byte("kind: table\nname: companies\nlabel: Company\nplural: Companies\ndisplay: name\nfields:\n" +
			"  name: { type: text, label: Name }\n  domains: { type: text, label: Domains }\n"),
		"default/people/company.yaml": []byte("kind: person_fields\nsection: Company\nfields:\n  importer_company: { type: reference, to: \"table:companies\", label: Company }\n"),
	}
	c, err := (&apps.Bundle{Files: files}).Compile()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apps.Install(ctx, w.pool, c, apps.InstallOptions{ApprovePermissions: true}); err != nil {
		t.Fatal(err)
	}
	if err := w.reg.Load(ctx); err != nil {
		t.Fatal(err)
	}
	runOnce := func() {
		t.Helper()
		var id uuid.UUID
		if err := db.WithUser(ctx, w.pool, w.agent, func(tx pgx.Tx) (err error) {
			id, err = workflow.Start(ctx, dbgen.New(tx), workflow.StartParams{Def: w.reg.Workflow("importer", "import"), UserID: w.agent})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := w.run(id); err != nil {
			t.Fatal(err)
		}
		if ex := w.execution(t, id); ex.Status != "done" || stepIDs(w.steps(t, id)) != "page:ok done:ok" {
			t.Fatalf("execution: %s %s %s", ex.Status, ex.Error, stepIDs(w.steps(t, id)))
		}
	}
	// The company row exists only after the first run, so a person's company comes on the second (an import runs
	// companies before people for this reason).
	runOnce()
	runOnce()
	for q, want := range map[string]int{
		"SELECT count(*) FROM app_rows WHERE table_name = 'companies' AND display = 'Acme' AND fields->>'domains' = 'acme.test'":        1,
		"SELECT count(*) FROM groups WHERE name = 'Acme Service Desk' AND description = 'Acme''s own desk'":                             1,
		"SELECT count(*) FROM users WHERE email = 'pat@acme.test' AND name = 'Pat Doe' AND role = 'end_user'":                           1,
		"SELECT count(*) FROM users WHERE email = 'ivan@acme.test' AND role = 'agent'":                                                  1,
		"SELECT count(*) FROM users WHERE email = 'agent@x.test' AND role = 'agent'":                                                    1,
		"SELECT count(*) FROM user_credentials c JOIN users u ON u.id = c.user_id WHERE u.email IN ('pat@acme.test', 'ivan@acme.test')": 2,
		`SELECT count(*) FROM person_fields f JOIN users u ON u.id = f.user_id JOIN app_rows r ON r.id::text = f.fields->>'importer_company'
		  WHERE u.email = 'pat@acme.test' AND r.display = 'Acme'`: 1,
		`SELECT count(*) FROM group_members m JOIN groups g ON g.id = m.group_id JOIN users u ON u.id = m.user_id
		  WHERE g.name = 'Acme Service Desk' AND u.email = 'ivan@acme.test'`: 1,
	} {
		if got := w.count(t, q); got != want {
			t.Errorf("%d, want %d: %s", got, want, q)
		}
	}

	// Without the permissions, nothing is brought in: the step fails (its on_error) and the run says why.
	w.installWith(t, "weak", "[records:read:*]", map[string]string{"import": pageFlow(`put_group("Nope")`)}, nil)
	var id uuid.UUID
	if err := db.WithUser(ctx, w.pool, w.agent, func(tx pgx.Tx) (err error) {
		id, err = workflow.Start(ctx, dbgen.New(tx), workflow.StartParams{Def: w.reg.Workflow("weak", "import"), UserID: w.agent})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_ = w.run(id)
	if got := stepIDs(w.steps(t, id)); got != "page:failed fallback:ok" {
		t.Errorf("steps: %s", got)
	}
	if n := w.count(t, "SELECT count(*) FROM groups WHERE name = 'Nope'"); n != 0 {
		t.Errorf("a group made without groups:manage")
	}
}

// A script brings in organizations and puts people and groups in them; a record filed for someone takes their
// organization, which the script reads back.
func TestAScriptBringsInOrganizations(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	src := `
put_organization("Acme")
put_group("Acme managers", organization="Acme")
put_person("pat@acme.test", name="Pat", organization="Acme")
put_person("lee@acme.test", name="Lee", organization="Acme")
put_person("lee@acme.test", organization="")
if not vars.get("filed"):
    r = create("incident", "For Acme")
    update(r, {"organization": "Acme"})
o = find_organization("acme")
return {"vars": {"filed": True, "org": o.name if o else None, "same": (organization(o.id).name if o else None), "none": find_organization("Globex") == None}}
`
	w.installWith(t, "importer", "[records:read:*, records:create:incident, records:update:incident, users:manage, users:read, groups:manage, organizations:manage]",
		map[string]string{"import": pageFlow(src)}, nil)
	for range 2 {
		var id uuid.UUID
		if err := db.WithUser(ctx, w.pool, w.agent, func(tx pgx.Tx) (err error) {
			id, err = workflow.Start(ctx, dbgen.New(tx), workflow.StartParams{Def: w.reg.Workflow("importer", "import"), UserID: w.agent})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := w.run(id); err != nil {
			t.Fatal(err)
		}
		if ex := w.execution(t, id); ex.Status != "done" {
			t.Fatalf("execution: %s %s %s", ex.Status, ex.Error, stepIDs(w.steps(t, id)))
		}
	}
	for q, want := range map[string]int{
		"SELECT count(*) FROM organizations WHERE name = 'Acme'":                                                                            1,
		"SELECT count(*) FROM groups g JOIN organizations o ON o.id = g.organization_id WHERE g.name = 'Acme managers' AND o.name = 'Acme'": 1,
		"SELECT count(*) FROM users u JOIN organizations o ON o.id = u.organization_id WHERE u.email = 'pat@acme.test' AND o.name = 'Acme'": 1,
		"SELECT count(*) FROM users WHERE email = 'lee@acme.test' AND organization_id IS NULL":                                              1,
	} {
		if got := w.count(t, q); got != want {
			t.Errorf("%d, want %d: %s", got, want, q)
		}
	}
	// Without organizations:manage, no organization is made.
	w.installWith(t, "weak", "[records:read:*, users:manage]", map[string]string{"import": pageFlow(`put_organization("Nope")`)}, nil)
	var id uuid.UUID
	if err := db.WithUser(ctx, w.pool, w.agent, func(tx pgx.Tx) (err error) {
		id, err = workflow.Start(ctx, dbgen.New(tx), workflow.StartParams{Def: w.reg.Workflow("weak", "import"), UserID: w.agent})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_ = w.run(id)
	if n := w.count(t, "SELECT count(*) FROM organizations WHERE name = 'Nope'"); n != 0 {
		t.Errorf("an organization made without organizations:manage")
	}
}
