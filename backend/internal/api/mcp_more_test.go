package api_test

import (
	"strings"
	"testing"
)

// The tools added for full coverage, called as an admin's key: start a workflow with no record (the backfill case),
// find records by a filter, correct a comment, delete a record, make and undo a role, and run a group.
func TestMCPStartsRunsQueriesAndManagesTheRest(t *testing.T) {
	h, _, admin, srv := setupMCP(t)
	expect(t, admin.do(h, "PUT", "/api/v1/settings/mcp", `{"enabled":true}`), 200, "turning it on")
	cs := mcpClient(t, srv, serviceKey(t, h, admin, "Operator", "admin"))
	call := func(name string, args map[string]any) string {
		t.Helper()
		text, isErr := callTool(t, cs, name, args)
		if isErr {
			t.Fatalf("%s: %s", name, text)
		}
		return text
	}

	// A workflow started by hand with no record, and variables, as a webhook would.
	run := call("start_workflow", map[string]any{"workflow": "change-management/cab-approval", "vars": map[string]any{"from": "2024-01-01"}})
	if !strings.Contains(run, `"status":"queued"`) {
		t.Errorf("started: %s", run)
	}

	call("create_record", map[string]any{"title": "Disk full on db1", "priority": 1})
	call("create_record", map[string]any{"title": "Mouse squeaks", "priority": 4})
	found := call("query_records", map[string]any{"where": map[string]any{"priority": map[string]any{"lte": 2}}})
	if !strings.Contains(found, "Disk full on db1") || strings.Contains(found, "Mouse squeaks") {
		t.Errorf("found: %s", found)
	}

	note := call("add_comment", map[string]any{"record": "INC1", "body": "Cleaning up /var"})
	var c struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(note, &c); err != nil {
		t.Fatal(err)
	}
	if edited := call("edit_comment", map[string]any{"record": "INC1", "comment": c.ID, "body": "Cleaning up /var/log"}); !strings.Contains(edited, `"edited_at"`) {
		t.Errorf("edited: %s", edited)
	}
	call("delete_record", map[string]any{"record": "INC2"})
	if gone := call("list_deleted_records", map[string]any{}); !strings.Contains(gone, "Mouse squeaks") {
		t.Errorf("deleted: %s", gone)
	}

	role := call("save_role", map[string]any{"name": "db-on-call", "app": "core-itsm", "label": "DB on call", "permissions": []any{"records:read:incident"}})
	if !strings.Contains(role, `"edited":true`) {
		t.Errorf("role: %s", role)
	}
	call("reset_role", map[string]any{"name": "db-on-call"})

	g := call("create_group", map[string]any{"name": "DBAs"})
	var group struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(g, &group); err != nil {
		t.Fatal(err)
	}
	var me struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(call("whoami", nil), &me); err != nil {
		t.Fatal(err)
	}
	call("add_group_member", map[string]any{"group": group.ID, "user": me.ID})
	if members := call("list_group_members", map[string]any{"group": group.ID}); !strings.Contains(members, me.ID) {
		t.Errorf("members: %s", members)
	}
}
