package api_test

import (
	"strings"
	"testing"
)

type queryList struct {
	Items []struct {
		Title    string `json:"title"`
		Priority int    `json:"priority"`
		Type     string `json:"type"`
	} `json:"items"`
	HasMore bool `json:"has_more"`
}

func foundTitles(l queryList) string {
	var out []string
	for _, it := range l.Items {
		out = append(out, it.Title)
	}
	return strings.Join(out, ",")
}

// QUERY /tickets finds records by a structured filter (and, or, not; operators; form fields), as the caller may see
// them, sorted and paged like GET /tickets; a filter that cannot be used is a 422 saying where.
func TestRecordsAreFoundByAStructuredFilter(t *testing.T) {
	h, pool, _ := setupApps(t)
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	lena := newActor(t, h, pool, "lena@x.test", "end_user")
	file := func(who actor, body string) {
		t.Helper()
		expect(t, who.do(h, "POST", "/api/v1/tickets", body), 201, body)
	}
	file(agent, `{"title":"VPN down","priority":1,"fields":{"category":"network"}}`)
	file(agent, `{"title":"Printer jam","priority":3,"fields":{"category":"hardware"}}`)
	file(lena, `{"title":"My vpn is slow","priority":4}`)
	file(agent, `{"type":"problem","title":"VPN concentrator"}`)

	q := func(who actor, body string) queryList {
		t.Helper()
		w := who.do(h, "QUERY", "/api/v1/tickets", body)
		expect(t, w, 200, body)
		return decodeBody[queryList](t, w)
	}
	if got := foundTitles(q(agent, `{"where":{"or":[{"priority":{"eq":1}},{"title":{"ilike":"%printer%"}}]},"sort":"priority"}`)); got != "VPN down,Printer jam" {
		t.Errorf("or, sorted by priority: %s", got)
	}
	if got := foundTitles(q(agent, `{"where":{"fields.category":{"in":["network","software"]}}}`)); got != "VPN down" {
		t.Errorf("a form field: %s", got)
	}
	if got := foundTitles(q(agent, `{"where":{"and":[{"title":{"ilike":"%vpn%"}},{"not":{"type":{"eq":"problem"}}}]},"sort":"title"}`)); got != "My vpn is slow,VPN down" {
		t.Errorf("and/not: %s", got)
	}
	if got := foundTitles(q(agent, `{"types":["problem"]}`)); got != "VPN concentrator" {
		t.Errorf("by type: %s", got)
	}
	if l := q(agent, `{"where":{"priority":{"gte":1}},"limit":2,"sort":"priority"}`); len(l.Items) != 2 || !l.HasMore {
		t.Errorf("paged: %d, more %v", len(l.Items), l.HasMore)
	}
	// A requester finds only her own.
	if got := foundTitles(q(lena, `{"where":{"title":{"ilike":"%vpn%"}}}`)); got != "My vpn is slow" {
		t.Errorf("as the requester: %s", got)
	}
	// The same through POST, for networks that drop QUERY.
	w := agent.do(h, "POST", "/api/v1/tickets/query", `{"where":{"priority":{"eq":3}},"types":["incident"]}`)
	expect(t, w, 200, "POST alias")
	if got := foundTitles(decodeBody[queryList](t, w)); got != "Printer jam" {
		t.Errorf("POST alias: %s", got)
	}

	for body, why := range map[string]string{
		`{"where":{"colour":{"eq":"red"}}}`:      "colour is not a column",
		`{"where":{"priority":{"eq":"high"}}}`:   "high",
		`{"where":{"title":{"approx":"x"}}}`:     "not an operator",
		`{"types":["spaceship"]}`:                "not a record type in use",
		`{"where":{"created_at":{"gt":"soon"}}}`: "soon",
	} {
		w := agent.do(h, "QUERY", "/api/v1/tickets", body)
		if w.Code != 422 || !strings.Contains(w.Body.String(), why) {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	expect(t, agent.do(h, "QUERY", "/api/v1/tickets", `{"sort":"colour"}`), 400, "a bad sort")
}
