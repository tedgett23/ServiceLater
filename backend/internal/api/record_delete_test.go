package api_test

import (
	"context"
	"strings"
	"testing"
)

// Deleting a record: records:delete:<type> (admins), refused while other records point at it, its runs cancelled, its
// comments gone with it, and what was deleted kept for those who may delete.
func TestARecordIsDeletedForGoodAndKeptInTheAudit(t *testing.T) {
	h, pool, reg := setupApps(t)
	installFlows(t, pool, reg, map[string]string{"nap": wfSrc("nap", "nap", napFlow)},
		map[string]string{"start": strings.ReplaceAll(startOnCreate, "triage", "nap")})
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")

	tk := decodeBody[problemBody](t, agent.do(h, "POST", "/api/v1/tickets", `{"title":"Delete me"}`))
	expect(t, agent.do(h, "POST", "/api/v1/tickets/"+tk.ID+"/comments", `{"body":"a comment"}`), 201, "a comment")
	expect(t, agent.do(h, "DELETE", "/api/v1/tickets/"+tk.ID, ""), 403, "an agent (no records:delete)")
	expect(t, agent.do(h, "GET", "/api/v1/record-deletions", ""), 403, "an agent reading the audit")

	// A problem with an incident linked cannot go; the incident can, and then the problem.
	inc := decodeBody[ticket](t, agent.do(h, "POST", "/api/v1/tickets", `{"title":"Linked"}`))
	w := agent.do(h, "POST", "/api/v1/tickets", `{"type":"problem","title":"The cause","incidents":["`+inc.ID+`"]}`)
	expect(t, w, 201, "a problem")
	prb := decodeBody[ticket](t, w)
	w = admin.do(h, "DELETE", "/api/v1/tickets/"+prb.ID, "")
	expect(t, w, 409, "a problem with an incident")
	if !strings.Contains(w.Body.String(), "1 incident point at it") {
		t.Errorf("why: %s", w.Body)
	}

	expect(t, admin.do(h, "DELETE", "/api/v1/tickets/"+tk.Reference, ""), 204, "deleting by reference")
	expect(t, admin.do(h, "GET", "/api/v1/tickets/"+tk.ID, ""), 404, "gone")
	expect(t, admin.do(h, "DELETE", "/api/v1/tickets/"+tk.ID, ""), 404, "deleting it again")
	var comments, running int
	if err := pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM task_comments WHERE task_id = $1),
		(SELECT count(*) FROM workflow_executions WHERE record_id = $1 AND status <> 'cancelled')`, tk.ID).Scan(&comments, &running); err != nil {
		t.Fatal(err)
	}
	if comments != 0 || running != 0 {
		t.Errorf("left behind: %d comments, %d runs not cancelled", comments, running)
	}

	expect(t, admin.do(h, "DELETE", "/api/v1/tickets/"+inc.ID, ""), 204, "the incident")
	expect(t, admin.do(h, "DELETE", "/api/v1/tickets/"+prb.ID, ""), 204, "then the problem")

	list := decodeBody[struct {
		Items []struct {
			Reference     string         `json:"reference"`
			Type          string         `json:"type"`
			Title         string         `json:"title"`
			DeletedByName string         `json:"deleted_by_name"`
			Record        map[string]any `json:"record"`
		} `json:"items"`
	}](t, admin.do(h, "GET", "/api/v1/record-deletions", ""))
	if len(list.Items) != 3 || list.Items[0].Type != "problem" || list.Items[2].Reference != tk.Reference ||
		list.Items[2].Title != "Delete me" || list.Items[2].DeletedByName == "" || list.Items[2].Record["incident"] == nil {
		t.Errorf("the audit: %+v", list.Items)
	}
	if l := decodeBody[struct {
		Items []any `json:"items"`
	}](t, admin.do(h, "GET", "/api/v1/record-deletions?type=problem", "")); len(l.Items) != 1 {
		t.Errorf("by type: %d", len(l.Items))
	}
}
