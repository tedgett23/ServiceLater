package api

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every MCP tool calls a route that exists, by the method and path the API serves (the OpenAPI document lists them),
// so a tool can never be offered that answers only 404 or 405.
func TestEveryMCPToolCallsARealRoute(t *testing.T) {
	raw, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	placeholder := regexp.MustCompile(`\{[^}]+\}`)
	served := map[string]bool{}
	for path, ops := range doc.Paths {
		p := placeholder.ReplaceAllString(strings.TrimPrefix(path, "/api/v1"), "{}")
		for method := range ops {
			served[strings.ToUpper(method)+" "+p] = true
		}
	}
	names := map[string]bool{}
	for _, tool := range mcpTools {
		if names[tool.Name] {
			t.Errorf("%s is listed twice", tool.Name)
		}
		names[tool.Name] = true
		key := tool.Method + " " + placeholder.ReplaceAllString(tool.Path, "{}")
		if !served[key] {
			t.Errorf("%s calls %s, which the API does not serve", tool.Name, key)
		}
		for _, m := range placeholder.FindAllString(tool.Path, -1) {
			if _, ok := tool.Args[m[1:len(m)-1]]; !ok {
				t.Errorf("%s: its path needs %s, which is not one of its arguments", tool.Name, m)
			}
		}
		for _, q := range tool.Query {
			if _, ok := tool.Args[q]; !ok {
				t.Errorf("%s: query %s is not one of its arguments", tool.Name, q)
			}
		}
		for _, r := range tool.Required {
			if _, ok := tool.Args[r]; !ok {
				t.Errorf("%s: required %s is not one of its arguments", tool.Name, r)
			}
		}
	}
}
