package api_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/servicelater/servicelater/backend/internal/apps"
)

const syncManifest = `apiVersion: 1
name: sn-sync
version: 1.0.0
author: t
description: "Brings records in from ServiceNow."
dependencies:
  - core-itsm: ">=0.1.0"
permissions:
  - records:read:*
  - records:update:incident
  - records:update:request
`

func syncBundle(incidentFields string) *apps.Bundle {
	return &apps.Bundle{Files: map[string][]byte{
		"app.yaml":                     []byte(syncManifest),
		"default/fields/incident.yaml": []byte(incidentFields),
		"default/fields/request.yaml": []byte(`kind: fields
record_type: request
section: ServiceNow
fields:
  sn_sync_correlation_id: { type: text, label: Correlation ID }
`),
	}}
}

const syncIncidentFields = `kind: fields
record_type: incident
section: ServiceNow
fields:
  sn_sync_number: { type: text, label: ServiceNow number }
`

type fieldsTicket struct {
	ID     string         `json:"id"`
	Fields map[string]any `json:"fields"`
}

// An app adds fields to incidents and requests, which incident-management and service-catalog own: every record of
// those types has them, a request ordered from any catalog item included, and taking the app away keeps the values.
func TestAnAppAddsFieldsToRecordTypesItDoesNotOwn(t *testing.T) {
	h, pool, reg := setupApps(t)
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	lena := newActor(t, h, pool, "lena@x.test", "end_user")
	if err := installBundle(t, pool, reg, syncBundle(syncIncidentFields)); err != nil {
		t.Fatal(err)
	}

	// The incident form keeps its own fields and gains the app's, in a section of its own.
	form := decodeBody[struct {
		Fields []struct{ Name string } `json:"fields"`
		Detail []struct {
			Label  string   `json:"label"`
			Fields []string `json:"fields"`
		} `json:"detail"`
	}](t, agent.do(h, "GET", "/api/v1/forms/incident", ""))
	names := []string{}
	for _, f := range form.Fields {
		names = append(names, f.Name)
	}
	if !strings.Contains(strings.Join(names, ","), "category") || !strings.Contains(strings.Join(names, ","), "sn_sync_number") {
		t.Errorf("the incident form's fields: %v", names)
	}
	if last := form.Detail[len(form.Detail)-1]; last.Label != "ServiceNow" || strings.Join(last.Fields, ",") != "sn_sync_number" {
		t.Errorf("the added section: %+v", form.Detail)
	}

	// An incident takes the field (and still its owner's), and the queue filters by it.
	w := agent.do(h, "POST", "/api/v1/tickets", `{"title":"Imported","fields":{"sn_sync_number":"INC0000601","category":"hardware"}}`)
	expect(t, w, 201, "filing an incident with the added field")
	inc := decodeBody[fieldsTicket](t, w)
	if inc.Fields["sn_sync_number"] != "INC0000601" {
		t.Errorf("the incident's fields: %v", inc.Fields)
	}
	if list := decodeBody[struct{ Items []fieldsTicket }](t, agent.do(h, "GET", "/api/v1/tickets?fields.sn_sync_number=INC0000601", "")); len(list.Items) != 1 {
		t.Errorf("filtering by the added field: %d", len(list.Items))
	}

	// A request ordered from a catalog item takes the request field too, though the item's form never named it.
	w = lena.do(h, "POST", "/api/v1/catalog/something-else/request", `{"fields":{"what":"A lamp"},"description":"For reading."}`)
	expect(t, w, 201, "ordering")
	req := decodeBody[fieldsTicket](t, w)
	expect(t, agent.do(h, "PATCH", "/api/v1/tickets/"+req.ID, `{"fields":{"sn_sync_correlation_id":"RITM0010001"}}`), 200, "tagging an ordered request")
	itemForm := decodeBody[struct {
		Create []string `json:"create"`
		Detail []struct {
			Label string `json:"label"`
		} `json:"detail"`
	}](t, agent.do(h, "GET", "/api/v1/forms/request?item=something-else", ""))
	if itemForm.Detail[len(itemForm.Detail)-1].Label != "ServiceNow" || strings.Contains(strings.Join(itemForm.Create, ","), "sn_sync") {
		t.Errorf("the item's form: %+v", itemForm)
	}
	// The order page asks only the item's questions.
	order := decodeBody[struct {
		Form struct {
			Create []string `json:"create"`
		} `json:"form"`
	}](t, lena.do(h, "GET", "/api/v1/catalog/something-else", ""))
	if strings.Contains(strings.Join(order.Form.Create, ","), "sn_sync") {
		t.Errorf("the order page: %v", order.Form.Create)
	}
	// A field no app adds is still refused.
	refusal(t, agent.do(h, "PATCH", "/api/v1/tickets/"+req.ID, `{"fields":{"sn_sync_other":"x"}}`), 422, "sn_sync_other", "an undeclared field")

	// The form editor edits incident-management's form alone, and says what other apps add.
	def := decodeBody[struct {
		Form struct {
			Fields []struct{ Name string } `json:"fields"`
		} `json:"form"`
		Added []struct {
			App    string   `json:"app"`
			Fields []string `json:"fields"`
		} `json:"added"`
	}](t, admin.do(h, "GET", "/api/v1/forms/incident/definition", ""))
	for _, f := range def.Form.Fields {
		if strings.HasPrefix(f.Name, "sn_sync") {
			t.Errorf("the editor's form has another app's field %s", f.Name)
		}
	}
	if len(def.Added) != 1 || def.Added[0].App != "sn-sync" || def.Added[0].Fields[0] != "ServiceNow number" {
		t.Errorf("the editor's note of added fields: %+v", def.Added)
	}

	// Taking the app away hides the fields; the values stay, and the record can still be changed.
	if _, err := apps.Uninstall(context.Background(), pool, "sn-sync"); err != nil {
		t.Fatal(err)
	}
	if err := reg.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	expect(t, agent.do(h, "PATCH", "/api/v1/tickets/"+inc.ID, `{"title":"Imported, still"}`), 200, "changing the incident after")
	if got := decodeBody[fieldsTicket](t, agent.do(h, "GET", "/api/v1/tickets/"+inc.ID, "")); got.Fields["sn_sync_number"] != "INC0000601" {
		t.Errorf("the value is kept: %v", got.Fields)
	}
	refusal(t, agent.do(h, "PATCH", "/api/v1/tickets/"+inc.ID, `{"fields":{"sn_sync_number":"x"}}`), 422, "sn_sync_number", "writing a field no app adds now")
}

// Two apps cannot add the same name to a type, nor can an app add one the type's form or a catalog item has; the
// owner cannot later take a name another app added.
func TestAddedFieldNamesNeverMeet(t *testing.T) {
	_, pool, reg := setupApps(t)
	if err := installBundle(t, pool, reg, syncBundle(syncIncidentFields)); err != nil {
		t.Fatal(err)
	}
	// Another app whose name makes the same prefix-and-name (sn + sync_number).
	other := &apps.Bundle{Files: map[string][]byte{
		"app.yaml": []byte(strings.NewReplacer("name: sn-sync", "name: sn", "records:update:request\n", "").Replace(syncManifest)),
		"default/fields/incident.yaml": []byte(`kind: fields
record_type: incident
section: Other
fields:
  sn_sync_number: { type: text, label: Theirs }
`),
	}}
	if err := installBundle(t, pool, reg, other); err == nil || !strings.Contains(err.Error(), "already have a field sn_sync_number, in sn-sync") {
		t.Errorf("a second app adding the same name: %v", err)
	}

	// A catalog item of another app whose question has the name an added request field has.
	item := &apps.Bundle{Files: map[string][]byte{
		"app.yaml": []byte("apiVersion: 1\nname: shop\nversion: 1.0.0\nauthor: t\ndescription: \"Shop.\"\ndependencies:\n  - service-catalog: \">=0.1.0\"\n"),
		"default/catalog/mug.yaml": []byte(`kind: catalog_item
name: mug
label: Mug
category: General
summary: A mug.
title: Mug
fields:
  sn_sync_correlation_id: { type: text, label: Which }
`),
	}}
	if err := installBundle(t, pool, reg, item); err == nil || !strings.Contains(err.Error(), "already have a field sn_sync_correlation_id, in sn-sync") {
		t.Errorf("a catalog question with an added field's name: %v", err)
	}
}

const syncRule = `kind: rule
name: imported-hardware
record_type: incident
timing: before
on: [create]
when: has(record.fields.sn_sync_number) && !has(record.fields.category)
run:
  - action: set
    field: fields.category
    value: hardware
  - action: set
    field: fields.subcategory
    value: printer
`

// An app's rules read and set the fields of the form another app provides (incident-management's category), typed
// by the form installed; a field that form lacks, or a use its type does not allow, is refused at install; and the
// owner cannot then take the field away, by editing its form or by being uninstalled.
func TestAnAppsRulesUseTheOwnersFields(t *testing.T) {
	h, pool, reg := setupApps(t)
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	withRule := func(rule string) *apps.Bundle {
		b := syncBundle(syncIncidentFields)
		b.Files["default/rules/imported.yaml"] = []byte(rule)
		return b
	}

	// A field no installed form has, and a use its type does not allow, are refused.
	if err := installBundle(t, pool, reg, withRule(strings.Replace(syncRule, "fields.subcategory", "fields.subcategoy", 1))); err == nil ||
		!strings.Contains(err.Error(), "incident records have no field subcategoy") {
		t.Errorf("a misspelt field: %v", err)
	}
	if err := installBundle(t, pool, reg, withRule(strings.Replace(syncRule, "!has(record.fields.category)", "record.fields.category == 1", 1))); err == nil ||
		!strings.Contains(err.Error(), "no matching overload") {
		t.Errorf("a choice compared with a number: %v", err)
	}

	if err := installBundle(t, pool, reg, withRule(syncRule)); err != nil {
		t.Fatal(err)
	}
	// What is stored has the real types, so every load compiles it the same way.
	var fields string
	if err := pool.QueryRow(context.Background(), `SELECT body->>'fields' FROM app_definitions
		WHERE app_name = 'sn-sync' AND kind = 'rule' AND current`).Scan(&fields); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fields, `"category": "text"`) || strings.Contains(fields, "any") {
		t.Errorf("the stored rule's fields: %s", fields)
	}
	w := agent.do(h, "POST", "/api/v1/tickets", `{"title":"Imported printer","fields":{"sn_sync_number":"INC0000602"}}`)
	expect(t, w, 201, "filing an imported incident")
	if got := decodeBody[fieldsTicket](t, w); got.Fields["category"] != "hardware" || got.Fields["subcategory"] != "printer" {
		t.Errorf("the rule set the owner's fields: %v", got.Fields)
	}

	// incident-management may not take subcategory away while sn-sync's rule sets it.
	inc := decodeBody[formDef](t, admin.do(h, "GET", "/api/v1/forms/incident/definition", ""))
	noSub, _ := json.Marshal(map[string]any{"form": without(inc.Form, "subcategory")})
	refusal(t, admin.do(h, "PUT", "/api/v1/forms/incident/definition", string(noSub)), 422,
		"sn-sync's rule imported-hardware uses fields.subcategory on incident records, which this would take away", "taking off a field another app uses")
	if _, err := apps.Uninstall(context.Background(), pool, "incident-management"); err == nil || !strings.Contains(err.Error(), "sn-sync's rule imported-hardware") {
		t.Errorf("uninstalling the owner: %v", err)
	}
	// Once sn-sync is gone, both are allowed again.
	if _, err := apps.Uninstall(context.Background(), pool, "sn-sync"); err != nil {
		t.Fatal(err)
	}
	expect(t, admin.do(h, "PUT", "/api/v1/forms/incident/definition", string(noSub)), 200, "taking off subcategory now")
}
