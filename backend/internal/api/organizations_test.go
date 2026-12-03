package api_test

import (
	"strings"
	"testing"
)

// Organizations: someone in an organization sees only its people, groups and memberships and the provider's
// (staff); the provider's people see everyone. Moving people and groups between organizations needs
// organizations:manage; an organization anyone or anything belongs to cannot be removed.
func TestOrganizationsKeepCustomersApart(t *testing.T) {
	h, pool := setup(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	ann := newActor(t, h, pool, "ann@acme.test", "end_user")
	ari := newActor(t, h, pool, "ari@acme.test", "end_user")
	gil := newActor(t, h, pool, "gil@globex.test", "end_user")
	peopleManager := newActor(t, h, pool, "pm@x.test", "end_user")
	customRole(t, h, pool, admin, "people-manager", peopleManager, "users:manage", "users:read")

	org := func(name string) string {
		w := admin.do(h, "POST", "/api/v1/organizations", `{"name":"`+name+`"}`)
		expect(t, w, 201, "an organization")
		return decodeBody[struct{ ID string }](t, w).ID
	}
	acme, globex := org("Acme"), org("Globex")
	expect(t, admin.do(h, "POST", "/api/v1/organizations", `{"name":"ACME"}`), 409, "a name taken (any case)")
	expect(t, agent.do(h, "POST", "/api/v1/organizations", `{"name":"Initech"}`), 403, "an agent cannot add one")

	expect(t, peopleManager.do(h, "PATCH", "/api/v1/users/"+ann.id, `{"organization_id":"`+acme+`"}`), 403, "users:manage alone cannot move people between organizations")
	for _, c := range []struct {
		who actor
		org string
	}{{ann, acme}, {ari, acme}, {gil, globex}} {
		expect(t, admin.do(h, "PATCH", "/api/v1/users/"+c.who.id, `{"organization_id":"`+c.org+`"}`), 200, "placed")
	}
	acmeGroup := decodeBody[struct{ ID string }](t, admin.do(h, "POST", "/api/v1/groups", `{"name":"Acme managers","organization_id":"`+acme+`"}`)).ID
	globexGroup := decodeBody[struct{ ID string }](t, admin.do(h, "POST", "/api/v1/groups", `{"name":"Globex IT","organization_id":"`+globex+`"}`)).ID
	desk := makeGroup(t, h, admin, "Service Desk", agent)
	expect(t, admin.do(h, "PUT", "/api/v1/groups/"+acmeGroup+"/members/"+ann.id, ""), 204, "a member")
	expect(t, admin.do(h, "PUT", "/api/v1/groups/"+globexGroup+"/members/"+gil.id, ""), 204, "a member")

	// Ann (Acme) sees Acme and the staff, never Globex.
	people := ann.do(h, "GET", "/api/v1/references?to=person&q=test", "").Body.String()
	if !strings.Contains(people, ari.id) || !strings.Contains(people, agent.id) || strings.Contains(people, gil.id) {
		t.Errorf("Ann's people: %s", people)
	}
	groups := ann.do(h, "GET", "/api/v1/groups", "").Body.String()
	if !strings.Contains(groups, "Acme managers") || !strings.Contains(groups, "Service Desk") || strings.Contains(groups, "Globex") {
		t.Errorf("Ann's groups: %s", groups)
	}
	expect(t, ann.do(h, "GET", "/api/v1/groups/"+globexGroup, ""), 404, "another organization's group")
	expect(t, ann.do(h, "GET", "/api/v1/groups/"+desk, ""), 200, "the provider's group")
	if got := ann.do(h, "GET", "/api/v1/organizations", "").Body.String(); !strings.Contains(got, `"name":"Acme"`) || strings.Contains(got, "Globex") {
		t.Errorf("Ann's organizations: %s", got)
	}
	expect(t, ann.do(h, "GET", "/api/v1/organizations/"+globex, ""), 404, "another organization")
	if got := ann.do(h, "GET", "/api/v1/references?to=organization", "").Body.String(); strings.Contains(got, "Globex") {
		t.Errorf("the organization picker: %s", got)
	}

	// The provider's people see everyone.
	if got := agent.do(h, "GET", "/api/v1/references?to=person&q=test", "").Body.String(); !strings.Contains(got, gil.id) || !strings.Contains(got, ann.id) {
		t.Errorf("the agent's people: %s", got)
	}
	if got := agent.do(h, "GET", "/api/v1/organizations", "").Body.String(); !strings.Contains(got, `"name":"Acme","fields":{},"people":2,"groups":1`) || !strings.Contains(got, "Globex") {
		t.Errorf("the agent's organizations: %s", got)
	}
	if got := agent.do(h, "GET", "/api/v1/organizations/"+acme, "").Body.String(); !strings.Contains(got, ann.id) || !strings.Contains(got, "Acme managers") {
		t.Errorf("Acme's people and groups: %s", got)
	}

	expect(t, admin.do(h, "DELETE", "/api/v1/organizations/"+acme, ""), 409, "people still belong to it")
	expect(t, admin.do(h, "PATCH", "/api/v1/organizations/"+globex, `{"name":"Globex Corp"}`), 200, "renamed")
	expect(t, admin.do(h, "PATCH", "/api/v1/users/"+gil.id, `{"organization_id":null}`), 200, "back to the provider")
	expect(t, admin.do(h, "PATCH", "/api/v1/groups/"+globexGroup, `{"organization_id":null}`), 200, "the group too")
	expect(t, admin.do(h, "DELETE", "/api/v1/organizations/"+globex, ""), 204, "removed when empty")
}

// A record takes its requester's organization as it is filed; staff may move it (and file into another), which is
// in its history; the queue filters by it; the requester cannot move it.
func TestRecordsBelongToTheirRequestersOrganization(t *testing.T) {
	h, pool := setup(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	ann := newActor(t, h, pool, "ann@acme.test", "end_user")
	acme := decodeBody[struct{ ID string }](t, admin.do(h, "POST", "/api/v1/organizations", `{"name":"Acme"}`)).ID
	globex := decodeBody[struct{ ID string }](t, admin.do(h, "POST", "/api/v1/organizations", `{"name":"Globex"}`)).ID
	expect(t, admin.do(h, "PATCH", "/api/v1/users/"+ann.id, `{"organization_id":"`+acme+`"}`), 200, "placed")

	type rec struct {
		ID               string
		OrganizationID   *string `json:"organization_id"`
		OrganizationName *string `json:"organization_name"`
	}
	w := ann.do(h, "POST", "/api/v1/tickets", `{"title":"Printer"}`)
	expect(t, w, 201, "filed")
	got := decodeBody[rec](t, w)
	if got.OrganizationID == nil || *got.OrganizationID != acme || got.OrganizationName == nil || *got.OrganizationName != "Acme" {
		t.Fatalf("the record's organization: %+v", got)
	}
	expect(t, ann.do(h, "PATCH", "/api/v1/tickets/"+got.ID, `{"organization_id":"`+globex+`"}`), 403, "the requester cannot move it")
	expect(t, agent.do(h, "PATCH", "/api/v1/tickets/"+got.ID, `{"organization_id":"`+globex+`"}`), 200, "staff move it")
	if h := agent.do(h, "GET", "/api/v1/tickets/"+got.ID+"/history", "").Body.String(); !strings.Contains(h, `"Globex"`) {
		t.Errorf("history: %s", h)
	}
	mine := decodeBody[rec](t, agent.do(h, "POST", "/api/v1/tickets", `{"title":"Ours"}`))
	if mine.OrganizationID != nil {
		t.Errorf("staff's own record: %+v", mine)
	}
	into := decodeBody[rec](t, agent.do(h, "POST", "/api/v1/tickets", `{"title":"For Acme","organization_id":"`+acme+`"}`))
	if into.OrganizationID == nil || *into.OrganizationID != acme {
		t.Errorf("filed into Acme: %+v", into)
	}
	list := agent.do(h, "GET", "/api/v1/tickets?organization="+globex, "").Body.String()
	if !strings.Contains(list, got.ID) || strings.Contains(list, into.ID) || strings.Contains(list, mine.ID) {
		t.Errorf("filtered by Globex: %s", list)
	}
	if list := agent.do(h, "GET", "/api/v1/tickets?organization=none", "").Body.String(); !strings.Contains(list, mine.ID) || strings.Contains(list, got.ID) {
		t.Errorf("the provider's own: %s", list)
	}
	expect(t, agent.do(h, "GET", "/api/v1/tickets?sort=organization", ""), 200, "sorted by organization")
}
