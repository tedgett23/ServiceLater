package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// bearer adds an API key to every request an MCP client makes.
type bearer struct {
	key  string
	next http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return b.next.RoundTrip(r)
}

// mcpClient connects to the server's /mcp with a key, as Claude Code or any MCP client would.
func mcpClient(t *testing.T, srv *httptest.Server, key string) *mcp.ClientSession {
	t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp",
		HTTPClient: &http.Client{Transport: bearer{key, http.DefaultTransport}}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatalf("connecting: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tool := range res.Tools {
		out = append(out, tool.Name)
	}
	return out
}

// call runs a tool and gives its text; isError says whether the server refused it.
func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	return text.String(), res.IsError
}

// serviceKey makes a service account with a base role and a key for it, optionally narrowed to scopes.
func serviceKey(t *testing.T, h http.Handler, admin actor, name, role string, scopes ...string) string {
	t.Helper()
	w := admin.do(h, "POST", "/api/v1/service-accounts", `{"name":"`+name+`","role":"`+role+`"}`)
	expect(t, w, 201, "making "+name)
	sa := decodeBody[struct {
		ID string `json:"id"`
	}](t, w)
	body := `{"name":"mcp"}`
	if len(scopes) > 0 {
		body = `{"name":"mcp","scopes":["` + strings.Join(scopes, `","`) + `"]}`
	}
	w = admin.do(h, "POST", "/api/v1/users/"+sa.ID+"/api-keys", body)
	expect(t, w, 201, "a key for "+name)
	return decodeBody[keyBody](t, w).Key
}

func setupMCP(t *testing.T) (http.Handler, *pgxpool.Pool, actor, *httptest.Server) {
	t.Helper()
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return h, pool, admin, srv
}

// The MCP server is off until an admin turns it on, takes only API keys (never the session cookie), and refuses a
// page from another site.
func TestMCPIsOffUntilTurnedOnAndTakesOnlyKeys(t *testing.T) {
	h, _, admin, _ := setupMCP(t)
	key := serviceKey(t, h, admin, "Agent", "agent")
	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	hdr := []string{"Content-Type", "application/json", "Accept", "application/json, text/event-stream"}

	expect(t, do(h, "POST", "/mcp", initialize, nil, append(hdr, "Authorization", "Bearer "+key)...), 404, "while it is off")
	refusal(t, admin.do(h, "GET", "/api/v1/settings/mcp", ""), 200, `"enabled":false`, "the settings, off by default")
	expect(t, admin.do(h, "PUT", "/api/v1/settings/mcp", `{"enabled":true}`), 200, "turning it on")

	expect(t, do(h, "POST", "/mcp", initialize, admin.cookies, hdr...), 401, "with the session cookie and no key")
	expect(t, do(h, "POST", "/mcp", initialize, nil, append(hdr, "Authorization", "Bearer slk_nope")...), 401, "with a key that does not exist")
	expect(t, do(h, "POST", "/mcp", initialize, nil, append(hdr, "Authorization", "Bearer "+key, "Origin", "https://evil.test")...), 403, "from another site's page")
	expect(t, do(h, "POST", "/mcp", initialize, nil, append(hdr, "Authorization", "Bearer "+key)...), 200, "with a key")
	expect(t, do(h, "GET", "/mcp", "", nil, "Authorization", "Bearer "+key), 405, "the stream it does not keep")
}

// An agent is offered the tools its key may use, and nothing that changes anything while MCP is read-only.
func TestMCPOffersTheToolsTheKeyMayUse(t *testing.T) {
	h, _, admin, srv := setupMCP(t)
	expect(t, admin.do(h, "PUT", "/api/v1/settings/mcp", `{"enabled":true}`), 200, "turning it on")
	has := func(names []string, want ...string) bool {
		for _, w := range want {
			if !slices.Contains(names, w) {
				return false
			}
		}
		return true
	}

	agentTools := toolNames(t, mcpClient(t, srv, serviceKey(t, h, admin, "Triage", "agent")))
	if !has(agentTools, "search", "get_record", "create_record", "update_record", "move_record", "add_comment", "list_workflows", "get_rule") ||
		slices.Contains(agentTools, "save_workflow") || slices.Contains(agentTools, "save_rule") || slices.Contains(agentTools, "run_query") {
		t.Errorf("an agent's tools: %v", agentTools)
	}
	endUserTools := toolNames(t, mcpClient(t, srv, serviceKey(t, h, admin, "Portal bot", "end_user")))
	if !has(endUserTools, "search", "get_record", "create_record", "add_comment") || slices.Contains(endUserTools, "update_record") ||
		slices.Contains(endUserTools, "list_workflows") || slices.Contains(endUserTools, "find_people") {
		t.Errorf("an end user's tools: %v", endUserTools)
	}
	readerTools := toolNames(t, mcpClient(t, srv, serviceKey(t, h, admin, "Reader", "agent", "records:read:*")))
	if slices.Contains(readerTools, "update_record") || slices.Contains(readerTools, "list_workflows") {
		t.Errorf("a key narrowed to reading: %v", readerTools)
	}
	builder := serviceKey(t, h, admin, "Builder", "admin")
	if names := toolNames(t, mcpClient(t, srv, builder)); !has(names, "save_workflow", "save_rule", "check_rule", "save_script_file", "test_script", "run_query") {
		t.Errorf("an automation builder's tools: %v", names)
	}

	expect(t, admin.do(h, "PUT", "/api/v1/settings/mcp", `{"enabled":true,"read_only":true}`), 200, "read-only")
	names := toolNames(t, mcpClient(t, srv, builder))
	if !has(names, "get_record", "get_rule", "check_rule") || slices.Contains(names, "create_record") || slices.Contains(names, "save_rule") ||
		slices.Contains(names, "reset_workflow") {
		t.Errorf("read-only tools: %v", names)
	}
	if _, err := mcpClient(t, srv, builder).CallTool(context.Background(), &mcp.CallToolParams{Name: "create_record", Arguments: map[string]any{"title": "x"}}); err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Errorf("a write while read-only: %v", err)
	}
}

// An agent works a record over MCP as its account: what it files and changes goes through the API's checks and row
// security, its comments are internal notes unless an admin allows public ones, and refusals say why.
func TestAnAgentWorksARecordOverMCP(t *testing.T) {
	h, _, admin, srv := setupMCP(t)
	expect(t, admin.do(h, "PUT", "/api/v1/settings/mcp", `{"enabled":true}`), 200, "turning it on")
	agent := mcpClient(t, srv, serviceKey(t, h, admin, "Triage", "agent"))
	stranger := mcpClient(t, srv, serviceKey(t, h, admin, "Portal bot", "end_user"))

	text, isErr := callTool(t, agent, "create_record", map[string]any{"title": "Printer on fire", "priority": 2})
	if isErr || !strings.Contains(text, `"reference":"INC`) {
		t.Fatalf("filing: %s", text)
	}
	var created ticket
	if err := decodeJSON(text, &created); err != nil {
		t.Fatal(err)
	}
	ref := "INC" + itoa(created.Number)
	if text, isErr = callTool(t, agent, "get_record", map[string]any{"record": ref}); isErr || !strings.Contains(text, `"moves"`) {
		t.Fatalf("reading it: %s", text)
	}
	if text, isErr = callTool(t, stranger, "get_record", map[string]any{"record": ref}); !isErr || !strings.Contains(text, "404") {
		t.Errorf("someone else's record, for an end user's key: %v %s", isErr, text)
	}
	if text, isErr = callTool(t, agent, "update_record", map[string]any{"record": ref, "priority": 1}); isErr || !strings.Contains(text, `"priority":1`) {
		t.Errorf("updating it: %s", text)
	}
	// Listing takes several priorities as text, or one as a number, and the queue's sorts.
	for _, args := range []map[string]any{{"priority": "1,2", "sort": "priority", "dir": "desc"}, {"priority": 1, "category": "open,waiting"}} {
		if text, isErr = callTool(t, agent, "list_records", args); isErr || !strings.Contains(text, ref) {
			t.Errorf("listing with %v: %s", args, text)
		}
	}
	if text, isErr = callTool(t, agent, "move_record", map[string]any{"record": ref, "to": "no-such-status"}); !isErr || !strings.HasPrefix(text, "4") {
		t.Errorf("a move the lifecycle does not have: %v %s", isErr, text)
	}
	if text, isErr = callTool(t, agent, "update_record", map[string]any{"record": ref, "colour": "red"}); !isErr || !strings.Contains(text, "colour") {
		t.Errorf("an argument the tool does not have: %v %s", isErr, text)
	}

	if text, isErr = callTool(t, agent, "add_comment", map[string]any{"record": ref, "body": "Looking into it"}); isErr {
		t.Fatalf("commenting: %s", text)
	}
	if text, isErr = callTool(t, agent, "add_comment", map[string]any{"record": ref, "body": "Dear requester", "internal": false}); !isErr || !strings.Contains(text, "Admin → MCP") {
		t.Errorf("a public comment while they are not allowed: %v %s", isErr, text)
	}
	comments := admin.do(h, "GET", "/api/v1/tickets/"+ref+"/comments", "").Body.String()
	if !strings.Contains(comments, `"internal":true`) || strings.Contains(comments, "Dear requester") {
		t.Errorf("the comments: %s", comments)
	}
	expect(t, admin.do(h, "PUT", "/api/v1/settings/mcp", `{"enabled":true,"public_comments":true}`), 200, "allowing public comments")
	if text, isErr = callTool(t, agent, "add_comment", map[string]any{"record": ref, "body": "Dear requester", "internal": false}); isErr {
		t.Errorf("a public comment once allowed: %s", text)
	}

	expect(t, admin.do(h, "PUT", "/api/v1/settings/mcp", `{"enabled":false}`), 200, "turning it off")
	if _, err := agent.CallTool(context.Background(), &mcp.CallToolParams{Name: "whoami"}); err == nil {
		t.Error("a call after it was turned off")
	}
}

// An automation builder's key edits workflows and rules over MCP, into the studio layer, sees problems instead of a
// broken install, and undoes its edits.
func TestAnAgentEditsAutomationOverMCP(t *testing.T) {
	h, _, admin, srv := setupMCP(t)
	expect(t, admin.do(h, "PUT", "/api/v1/settings/mcp", `{"enabled":true}`), 200, "turning it on")
	builder := mcpClient(t, srv, serviceKey(t, h, admin, "Builder", "admin"))

	steps := []any{
		map[string]any{"id": "note", "type": "comment.add", "body": map[string]any{"expr": `"We are on it, " + record.requester_name`}, "next": "done"},
		map[string]any{"id": "done", "type": "end"}}
	text, isErr := callTool(t, builder, "save_workflow", map[string]any{"app": "core-itsm", "name": "tell-the-requester", "record_type": "incident",
		"start": "nowhere", "steps": steps})
	if !isErr || !strings.Contains(text, "422") || !strings.Contains(text, "problems") {
		t.Fatalf("a workflow that starts nowhere: %v %s", isErr, text)
	}
	text, isErr = callTool(t, builder, "save_workflow", map[string]any{"app": "core-itsm", "name": "tell-the-requester", "record_type": "incident",
		"start": "note", "steps": steps})
	if isErr || !strings.Contains(text, `"edited":true`) {
		t.Fatalf("saving a workflow: %s", text)
	}
	if text, isErr = callTool(t, builder, "get_workflow", map[string]any{"app": "core-itsm", "name": "tell-the-requester"}); isErr || !strings.Contains(text, "We are on it") {
		t.Errorf("reading it back: %s", text)
	}
	if text, isErr = callTool(t, builder, "reset_workflow", map[string]any{"app": "core-itsm", "name": "tell-the-requester"}); isErr {
		t.Errorf("removing it: %s", text)
	}

	text, isErr = callTool(t, builder, "get_rule", map[string]any{"app": "core-itsm", "name": "notify-group"})
	if isErr {
		t.Fatal(text)
	}
	var rule ruleDefBody
	if err := decodeJSON(text, &rule); err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(rule.YAML, "on_error: skip", "on_error: block", 1)
	if text, isErr = callTool(t, builder, "check_rule", map[string]any{"app": "core-itsm", "name": "notify-group", "yaml": edited}); isErr || !strings.Contains(text, `"ok":true`) {
		t.Fatalf("checking a rule: %s", text)
	}
	if text, isErr = callTool(t, builder, "save_rule", map[string]any{"app": "core-itsm", "name": "notify-group", "yaml": edited}); isErr || !strings.Contains(text, `"edited":true`) {
		t.Fatalf("saving a rule: %s", text)
	}
	if got := decodeBody[ruleDefBody](t, admin.do(h, "GET", notifyGroupPath, "")); strings.TrimSpace(got.Override) != "on_error: block" {
		t.Errorf("the studio layer keeps only the change: %q", got.Override)
	}
	if text, isErr = callTool(t, builder, "reset_rule", map[string]any{"app": "core-itsm", "name": "notify-group"}); isErr || !strings.Contains(text, `"edited":false`) {
		t.Errorf("resetting the rule: %s", text)
	}
}

func decodeJSON(text string, v any) error { return json.Unmarshal([]byte(text), v) }

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Agents get reference material as resources (read as the key, like tools) and ready-made tasks as prompts, each
// offered only to keys that may use it.
func TestMCPResourcesAndPrompts(t *testing.T) {
	h, _, admin, srv := setupMCP(t)
	expect(t, admin.do(h, "PUT", "/api/v1/settings/mcp", `{"enabled":true}`), 200, "turning it on")
	ctx := context.Background()
	agent := mcpClient(t, srv, serviceKey(t, h, admin, "Triage", "agent"))
	builder := mcpClient(t, srv, serviceKey(t, h, admin, "Builder", "admin"))

	res, err := agent.ListResources(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var uris []string
	for _, r := range res.Resources {
		uris = append(uris, r.URI)
	}
	if !slices.Contains(uris, "servicelater://guides/automation") || slices.Contains(uris, "servicelater://query/schema") {
		t.Errorf("an agent's resources: %v", uris)
	}
	guide, err := agent.ReadResource(ctx, &mcp.ReadResourceParams{URI: "servicelater://guides/automation"})
	if err != nil || !strings.Contains(guide.Contents[0].Text, "linked.update") {
		t.Fatalf("the guide: %v %+v", err, guide)
	}
	life, err := agent.ReadResource(ctx, &mcp.ReadResourceParams{URI: "servicelater://lifecycles/incident"})
	if err != nil || !strings.Contains(life.Contents[0].Text, `"states"`) {
		t.Fatalf("a lifecycle by template: %v %+v", err, life)
	}
	if _, err := agent.ReadResource(ctx, &mcp.ReadResourceParams{URI: "servicelater://forms/no-such-type"}); err == nil {
		t.Error("a form for a type that does not exist")
	}
	if _, err := builder.ReadResource(ctx, &mcp.ReadResourceParams{URI: "servicelater://query/schema"}); err != nil {
		t.Errorf("the query schema for a key that may query: %v", err)
	}

	prompts, err := agent.ListPrompts(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range prompts.Prompts {
		names = append(names, p.Name)
	}
	if !slices.Contains(names, "triage_queue") || !slices.Contains(names, "summarize_record") || slices.Contains(names, "draft_rule") {
		t.Errorf("an agent's prompts: %v", names)
	}
	got, err := builder.GetPrompt(ctx, &mcp.GetPromptParams{Name: "draft_rule", Arguments: map[string]string{"app": "incident-management", "goal": "page the on-call for P1s"}})
	if err != nil {
		t.Fatal(err)
	}
	if text := got.Messages[0].Content.(*mcp.TextContent).Text; !strings.Contains(text, "page the on-call for P1s") || !strings.Contains(text, "get_rule_options for incident-management") {
		t.Errorf("the prompt: %s", text)
	}
	if _, err := builder.GetPrompt(ctx, &mcp.GetPromptParams{Name: "draft_rule", Arguments: map[string]string{"app": "x"}}); err == nil {
		t.Error("a prompt without a required argument")
	}
}

// Forms, catalog items and SLA hours are edited over MCP through their editors' APIs.
func TestMCPEditsFormsCatalogAndSLAHours(t *testing.T) {
	h, _, admin, srv := setupMCP(t)
	expect(t, admin.do(h, "PUT", "/api/v1/settings/mcp", `{"enabled":true}`), 200, "turning it on")
	builder := mcpClient(t, srv, serviceKey(t, h, admin, "Builder", "admin"))
	if names := toolNames(t, mcpClient(t, srv, serviceKey(t, h, admin, "Triage", "agent"))); slices.Contains(names, "save_form") || slices.Contains(names, "set_sla_hours") {
		t.Errorf("an agent may not edit forms or SLAs: %v", names)
	}

	text, isErr := callTool(t, builder, "get_form_definition", map[string]any{"type": "incident"})
	if isErr {
		t.Fatal(text)
	}
	var def struct {
		Form map[string]any `json:"form"`
	}
	if err := decodeJSON(text, &def); err != nil {
		t.Fatal(err)
	}
	if text, isErr = callTool(t, builder, "check_form", map[string]any{"type": "incident", "form": def.Form}); isErr || !strings.Contains(text, `"problems":[]`) {
		t.Errorf("checking the form as it is: %s", text)
	}
	if text, isErr = callTool(t, builder, "list_catalog_items", nil); isErr || !strings.Contains(text, `"name"`) {
		t.Errorf("the catalog: %s", text)
	}

	text, isErr = callTool(t, builder, "list_slas", nil)
	if isErr || !strings.Contains(text, `"name":"respond"`) {
		t.Fatalf("the SLAs: %s", text)
	}
	text, isErr = callTool(t, builder, "set_sla_hours", map[string]any{"app": "incident-management", "name": "respond",
		"calendar": []any{map[string]any{"when": "record.priority == 1", "use": "24x7"}, map[string]any{"use": "business-hours"}}})
	if isErr || !strings.Contains(text, "24x7") {
		t.Fatalf("setting the hours: %s", text)
	}
	if text, isErr = callTool(t, builder, "reset_sla_hours", map[string]any{"app": "incident-management", "name": "respond"}); isErr {
		t.Errorf("undoing it: %s", text)
	}
}
