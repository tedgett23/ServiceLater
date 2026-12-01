package api

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Every parameter in the OpenAPI document says what it is (paramDocs), and every entry of paramDocs and paramSchemas
// still names a parameter the API has, so the table cannot drift from the routes.
func TestEveryParameterIsDescribed(t *testing.T) {
	raw, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			Parameters  []struct {
				Name        string `json:"name"`
				In          string `json:"in"`
				Description string `json:"description"`
			} `json:"parameters"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	for path, ops := range doc.Paths {
		segment := strings.Split(strings.TrimPrefix(path, "/api/v1/"), "/")[0]
		for _, op := range ops {
			for _, p := range op.Parameters {
				if p.Description == "" {
					t.Errorf("%s %s: %s (%s) has no description: add it to paramDocs", op.OperationID, path, p.Name, p.In)
				}
				for _, k := range []string{op.OperationID + "." + p.Name, op.OperationID + ".+" + p.Name, segment + "/" + p.Name, p.Name} {
					used[k] = true
				}
			}
		}
	}
	for _, m := range []map[string]string{paramDocs, paramSchemas} {
		for k := range m {
			if !used[k] {
				t.Errorf("%s names no parameter the API has", k)
			}
		}
	}
}
