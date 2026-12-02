package api_test

import (
	"encoding/json"
	"strings"
	"testing"
)

type definitionOut struct {
	App        string          `json:"app"`
	Name       string          `json:"name"`
	Definition json.RawMessage `json:"definition"`
	YAML       string          `json:"yaml"`
	Override   string          `json:"override"`
	Edited     bool            `json:"edited"`
	Shipped    bool            `json:"shipped"`
}

// The definition editor changes a lifecycle as an app would ship it: in incident-management's studio layer, keeping
// only what differs, checked first, refused with every problem, readable by those who follow workflows and changeable
// only with workflows:edit, and undone back to the app's version.
func TestALifecycleIsEditedInItsAppsStudioLayer(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	lena := newActor(t, h, pool, "lena@x.test", "end_user")
	path := "/api/v1/definitions/lifecycle/incident-management/incident"

	list := admin.do(h, "GET", "/api/v1/definitions/lifecycle", "")
	expect(t, list, 200, "the list")
	if !strings.Contains(list.Body.String(), `"name":"incident"`) || !strings.Contains(list.Body.String(), `"apps":[`) {
		t.Errorf("list: %s", list.Body)
	}
	expect(t, admin.do(h, "GET", "/api/v1/definitions/spaceship", ""), 404, "an unknown kind")
	expect(t, lena.do(h, "GET", path, ""), 403, "an end user")
	w := agent.do(h, "GET", path, "")
	expect(t, w, 200, "an agent looks")
	got := decodeBody[definitionOut](t, w)
	if got.Edited || !got.Shipped || !strings.Contains(got.YAML, "kind: lifecycle") {
		t.Fatalf("shipped: %+v", got)
	}

	// A status and a move into it, sent as the form sends them.
	var lc map[string]any
	if err := json.Unmarshal(got.Definition, &lc); err != nil {
		t.Fatal(err)
	}
	lc["states"] = append(lc["states"].([]any), map[string]any{"id": "awaiting_user", "label": "Awaiting user", "category": "waiting"})
	lc["transitions"] = append(lc["transitions"].([]any), map[string]any{"from": "in_progress", "to": "awaiting_user", "verb": "Ask the user"})
	body, _ := json.Marshal(map[string]any{"definition": lc})
	expect(t, agent.do(h, "PUT", path, string(body)), 403, "an agent changing it")

	bad := strings.Replace(string(body), `"to":"awaiting_user"`, `"to":"nowhere"`, 1)
	w = admin.do(h, "POST", path+"/check", bad)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "nowhere") {
		t.Errorf("a move to a status that does not exist: %d %s", w.Code, w.Body)
	}
	expect(t, admin.do(h, "POST", path+"/check", string(body)), 200, "it checks")

	w = admin.do(h, "PUT", path, string(body))
	expect(t, w, 200, "saved")
	saved := decodeBody[definitionOut](t, w)
	if !saved.Edited || !strings.Contains(saved.Override, "awaiting_user") || strings.Contains(saved.Override, "initial:") {
		t.Errorf("only the change is kept: %+v", saved.Override)
	}
	labels := admin.do(h, "GET", "/api/v1/lifecycles/incident", "").Body.String()
	if !strings.Contains(labels, "Awaiting user") {
		t.Errorf("the installed lifecycle: %s", labels)
	}

	w = admin.do(h, "DELETE", path+"/edits", "")
	expect(t, w, 200, "undone")
	if back := decodeBody[definitionOut](t, w); back.Edited || strings.Contains(back.YAML, "awaiting_user") {
		t.Errorf("back to the app's: %+v", back)
	}
	expect(t, admin.do(h, "DELETE", path+"/edits", ""), 404, "nothing left to undo")
}

// Every kind the definition editor edits round-trips through its form: a shipped definition saved as it is keeps no
// edit, a changed label is kept as an override and installed, and undoing it goes back. A kind no app ships (record
// types, added fields) is made here and undoing removes it.
func TestEveryDefinitionKindSavesAndUndoes(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "admin@x.test", "admin")

	for kind, field := range map[string]string{"role": "label", "notification": "title", "relationship": "label", "class": "label", "sla": "label"} {
		t.Run(kind, func(t *testing.T) {
			list := decodeBody[struct {
				Items []struct{ App, Name string } `json:"items"`
			}](t, admin.do(h, "GET", "/api/v1/definitions/"+kind, ""))
			if len(list.Items) == 0 {
				t.Fatalf("no shipped %s", kind)
			}
			path := "/api/v1/definitions/" + kind + "/" + list.Items[0].App + "/" + list.Items[0].Name
			got := decodeBody[definitionOut](t, admin.do(h, "GET", path, ""))

			same, _ := json.Marshal(map[string]json.RawMessage{"definition": got.Definition})
			w := admin.do(h, "PUT", path, string(same))
			expect(t, w, 200, "saved as it is")
			if d := decodeBody[definitionOut](t, w); d.Edited {
				t.Errorf("saving it unchanged kept an edit:\n%s\nfile:\n%s", d.Override, d.YAML)
			}

			var def map[string]any
			if err := json.Unmarshal(got.Definition, &def); err != nil {
				t.Fatal(err)
			}
			def[field] = "Changed here"
			body, _ := json.Marshal(map[string]any{"definition": def})
			w = admin.do(h, "PUT", path, string(body))
			expect(t, w, 200, "changed")
			if saved := decodeBody[definitionOut](t, w); !saved.Edited || !strings.Contains(saved.Override, "Changed here") {
				t.Errorf("the change is kept as an override: %+v", saved)
			}
			w = admin.do(h, "DELETE", path+"/edits", "")
			expect(t, w, 200, "undone")
			if back := decodeBody[definitionOut](t, w); back.Edited || strings.Contains(back.YAML, "Changed here") {
				t.Errorf("back to the app's: %+v", back)
			}
		})
	}

	t.Run("record_type", func(t *testing.T) {
		path := "/api/v1/definitions/record_type/core-itsm/access_request"
		expect(t, admin.do(h, "GET", path, ""), 404, "not yet")
		w := admin.do(h, "PUT", path, `{"definition":{"prefix":"ACC","label":"Access request","plural":"","anyone_may_file":true}}`)
		expect(t, w, 200, "made here")
		if got := decodeBody[definitionOut](t, w); !got.Edited || got.Shipped || !strings.Contains(got.YAML, "prefix: ACC") {
			t.Errorf("made here: %+v", got)
		}
		expect(t, admin.do(h, "DELETE", path+"/edits", ""), 204, "removed")

		// Regressed: a type removed (so retired) broke making API keys afterwards.
		w = admin.do(h, "POST", "/api/v1/service-accounts", `{"name":"Monitoring","role":"agent"}`)
		expect(t, w, 201, "a service account")
		sa := decodeBody[struct{ ID string }](t, w)
		w = admin.do(h, "POST", "/api/v1/users/"+sa.ID+"/api-keys", `{"name":"Alertmanager"}`)
		expect(t, w, 201, "a key after a type was retired")
	})

	t.Run("fields", func(t *testing.T) {
		path := "/api/v1/definitions/fields/problem-management/incident"
		bad := `{"definition":{"section":"Vendor","fields":[{"name":"vendor_ticket","type":"text","label":"Vendor ticket"}]}}`
		if w := admin.do(h, "POST", path+"/check", bad); w.Code != 422 || !strings.Contains(w.Body.String(), "problem_management_") {
			t.Errorf("names must start with the app's: %d %s", w.Code, w.Body)
		}
		good := strings.Replace(bad, `"vendor_ticket"`, `"problem_management_vendor_ticket"`, 1)
		expect(t, admin.do(h, "PUT", path, good), 200, "added")
		expect(t, admin.do(h, "DELETE", path+"/edits", ""), 204, "removed")
	})
}
