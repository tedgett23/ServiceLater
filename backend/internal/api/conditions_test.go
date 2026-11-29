package api_test

import (
	"strings"
	"testing"
)

// The condition builder tries a condition and each of its parts on a record, as a save would work them out, for the
// people who write conditions; it changes nothing and says why a part cannot be worked out.
func TestConditionsAreTriedOnARecord(t *testing.T) {
	h, pool := setup(t)
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	created := decodeBody[ticket](t, admin.do(h, "POST", "/api/v1/tickets", `{"title":"Printer on fire","priority":2}`))
	ref := "INC" + itoa(created.Number)

	body := jsonString(t, map[string]any{"record": ref, "expressions": []string{
		`record.priority <= 2 && record.title.contains("fire")`,
		`record.priority <= 2`,
		`(has(record.assignee_id) && record.assignee_id == user.id)`,
		`record.requester_id == user.id`,
		`record.created_at > now - duration("24h")`,
		`record.priority != old.priority`,
		`record.no_such_field == 1`,
		`lookups.busy > 0`,
	}})
	w := admin.do(h, "POST", "/api/v1/conditions/test", body)
	expect(t, w, 200, "trying conditions")
	got := decodeBody[struct {
		Reference string `json:"reference"`
		Results   []struct {
			Value *bool  `json:"value"`
			Error string `json:"error"`
		} `json:"results"`
	}](t, w)
	if got.Reference != ref || len(got.Results) != 8 {
		t.Fatalf("the try: %+v", got)
	}
	want := []string{"true", "true", "false", "true", "true", "false", "error", "error"}
	for i, r := range got.Results {
		have := "error"
		if r.Value != nil {
			have = map[bool]string{true: "true", false: "false"}[*r.Value]
		}
		if have != want[i] {
			t.Errorf("expression %d: got %s (%s), want %s", i, have, r.Error, want[i])
		}
	}
	if !strings.Contains(got.Results[6].Error, "no_such_field") {
		t.Errorf("the reason: %q", got.Results[6].Error)
	}

	refusal(t, agent.do(h, "POST", "/api/v1/conditions/test", body), 403, "", "someone who writes no conditions")
	expect(t, admin.do(h, "POST", "/api/v1/conditions/test", jsonString(t, map[string]any{"record": "INC999999", "expressions": []string{"true"}})), 404, "a record that is not there")
	expect(t, admin.do(h, "POST", "/api/v1/conditions/test", jsonString(t, map[string]any{"record": ref, "expressions": []string{}})), 422, "nothing to try")
}
