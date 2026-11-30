package api_test

import (
	"strings"
	"testing"
)

type sectionBody struct {
	App   string `json:"app"`
	Label string `json:"label"`
	Icon  string `json:"icon"`
	Types []struct {
		Type string `json:"type"`
	} `json:"types"`
	Links []struct {
		Label string `json:"label"`
		Href  string `json:"href"`
	} `json:"links"`
	New *struct {
		Label string `json:"label"`
		Type  string `json:"type"`
		Href  string `json:"href"`
	} `json:"new"`
}

// Each app is a section of its own for those who can use it, in the order the apps say, with what its New button
// does; plumbing (core-itsm) has none, and someone who reads none of an app's records sees only the pages it offers
// everyone.
func TestTheNavigationHasASectionPerApp(t *testing.T) {
	h, pool, reg := setupApps(t)
	installTyler(t, pool, reg)
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	lena := newActor(t, h, pool, "lena@x.test", "end_user")

	list := func(a actor) []sectionBody {
		w := a.do(h, "GET", "/api/v1/sections", "")
		expect(t, w, 200, "the sections")
		return decodeBody[struct {
			Items []sectionBody `json:"items"`
		}](t, w).Items
	}
	labels := func(ss []sectionBody) string {
		var out []string
		for _, s := range ss {
			out = append(out, s.Label)
		}
		return strings.Join(out, ",")
	}
	find := func(ss []sectionBody, app string) *sectionBody {
		for i := range ss {
			if ss[i].App == app {
				return &ss[i]
			}
		}
		return nil
	}

	a := list(admin)
	if got := labels(a); got != "Incidents,Problems,Changes,Requests,Knowledge,CMDB,Things" {
		t.Fatalf("an admin's sections: %s", got)
	}
	inc := find(a, "incident-management")
	if inc.Icon != "alert" || len(inc.Types) != 1 || inc.Types[0].Type != "incident" || inc.New == nil || inc.New.Label != "New incident" || inc.New.Type != "incident" {
		t.Errorf("incidents: %+v", inc)
	}
	req := find(a, "service-catalog")
	if len(req.Types) != 2 || req.New == nil || req.New.Href != "/catalog" {
		t.Errorf("requests: %+v", req)
	}
	if cmdb := find(a, "cmdb"); len(cmdb.Types) != 0 || len(cmdb.Links) != 2 || cmdb.New == nil || cmdb.New.Href != "/cmdb/new" {
		t.Errorf("an admin's CMDB: %+v", cmdb)
	}
	if things := find(a, "tyler"); things.Icon != "box" || things.New == nil || things.New.Label != "New thing" {
		t.Errorf("a custom app with no section of its own: %+v", things)
	}
	if find(a, "core-itsm") != nil {
		t.Error("core-itsm is plumbing and has no section")
	}

	if cmdb := find(list(agent), "cmdb"); cmdb == nil || len(cmdb.Links) != 1 || cmdb.New != nil {
		t.Errorf("an agent's CMDB (items, no import, nothing new): %+v", cmdb)
	}

	l := list(lena)
	if got := labels(l); got != "Requests,Knowledge" {
		t.Fatalf("an end user's sections: %s", got)
	}
	if req := find(l, "service-catalog"); len(req.Types) != 0 || req.New == nil || req.New.Href != "/catalog" {
		t.Errorf("an end user's requests (the catalog only): %+v", req)
	}
	if kb := find(l, "knowledge-base"); kb.New != nil {
		t.Errorf("an end user writes no articles: %+v", kb)
	}
}

// A section's views list and count its own types: type takes several, separated by commas.
func TestTheQueueTakesSeveralTypes(t *testing.T) {
	h, pool := setup(t)
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	expect(t, admin.do(h, "POST", "/api/v1/tickets", `{"title":"Broken"}`), 201, "an incident")
	expect(t, admin.do(h, "POST", "/api/v1/tickets", `{"type":"change","title":"Patch"}`), 201, "a change")
	expect(t, admin.do(h, "POST", "/api/v1/tickets", `{"type":"problem","title":"Why"}`), 201, "a problem")
	count := func(q string) int64 {
		return decodeBody[struct {
			Open int64 `json:"open"`
		}](t, admin.do(h, "GET", "/api/v1/tickets/counts"+q, "")).Open
	}
	if count("") != 3 || count("?type=incident") != 1 || count("?type=incident,change") != 2 {
		t.Errorf("counts: %d, %d, %d", count(""), count("?type=incident"), count("?type=incident,change"))
	}
	list := decodeBody[struct {
		Items []ticket `json:"items"`
	}](t, admin.do(h, "GET", "/api/v1/tickets?type=change,problem", ""))
	if len(list.Items) != 2 {
		t.Errorf("the list: %d", len(list.Items))
	}
	expect(t, admin.do(h, "GET", "/api/v1/tickets?type=incident,nope", ""), 400, "a type that is not")
	expect(t, admin.do(h, "GET", "/api/v1/tickets/counts?type=task", ""), 400, "task is no type of its own")
}
