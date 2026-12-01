package api_test

import (
	"testing"
)

type commentOut struct {
	ID       string  `json:"id"`
	Body     string  `json:"body"`
	Internal bool    `json:"internal"`
	EditedAt *string `json:"edited_at"`
}

// A comment's author corrects its text, which marks it edited; nobody else may. Removing one needs comments:delete
// (admins); a comment of another record is not found through this one.
func TestCommentsAreEditedByTheirAuthorAndDeletedByAdmins(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	other := newActor(t, h, pool, "other@x.test", "agent")
	tk := decodeBody[ticket](t, agent.do(h, "POST", "/api/v1/tickets", `{"title":"Comments"}`))
	elsewhere := decodeBody[ticket](t, agent.do(h, "POST", "/api/v1/tickets", `{"title":"Elsewhere"}`))
	w := agent.do(h, "POST", "/api/v1/tickets/"+tk.ID+"/comments", `{"body":"the printr","internal":true}`)
	expect(t, w, 201, "a note")
	c := decodeBody[commentOut](t, w)
	if c.EditedAt != nil {
		t.Errorf("new and already edited: %+v", c)
	}
	path := "/api/v1/tickets/" + tk.ID + "/comments/" + c.ID

	expect(t, other.do(h, "PATCH", path, `{"body":"mine now"}`), 403, "someone else's comment")
	expect(t, agent.do(h, "PATCH", path, `{"body":"  "}`), 422, "an empty text")
	expect(t, agent.do(h, "PATCH", "/api/v1/tickets/"+elsewhere.ID+"/comments/"+c.ID, `{"body":"x"}`), 404, "through another record")
	expect(t, agent.do(h, "PATCH", path, `{"body":"the printer","internal":false}`), 400, "only the text can change")
	w = agent.do(h, "PATCH", path, `{"body":"the printer"}`)
	expect(t, w, 200, "its author")
	if got := decodeBody[commentOut](t, w); got.Body != "the printer" || got.EditedAt == nil || !got.Internal {
		t.Errorf("edited: %+v", got)
	}
	list := decodeBody[struct {
		Items []commentOut `json:"items"`
	}](t, other.do(h, "GET", "/api/v1/tickets/"+tk.ID+"/comments", ""))
	if len(list.Items) != 1 || list.Items[0].EditedAt == nil {
		t.Errorf("listed: %+v", list.Items)
	}

	expect(t, agent.do(h, "DELETE", path, ""), 403, "an agent removing it")
	expect(t, admin.do(h, "DELETE", path, ""), 204, "an admin")
	expect(t, admin.do(h, "DELETE", path, ""), 404, "again")
}
