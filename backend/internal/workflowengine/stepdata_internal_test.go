package workflowengine

import (
	"encoding/json"
	"strings"
	"testing"
)

// A step's changes leave out what it was given untouched and mark what it removed.
func TestStepChangesKeepOnlyWhatChanged(t *testing.T) {
	list := []any{"a", "b"}
	before := map[string]any{"list": list, "n": float64(1), "gone": "x", "same": map[string]any{"k": "v"}}
	after := map[string]any{"list": list, "n": int64(2), "new": true, "same": map[string]any{"k": "v"}}
	got := stepChanges(before, after)
	if len(got) != 3 || got["n"] != int64(2) || got["new"] != true || got["gone"] != nil {
		t.Errorf("changes: %v", got)
	}
	if _, ok := got["gone"]; !ok {
		t.Error("a removed variable is kept as null")
	}
}

// Large values are cut to their first part, saying how large they were; past a step's budget only the note is kept.
func TestLargeValuesAreTrimmed(t *testing.T) {
	long := strings.Repeat("é", 20000)
	rows := make([]any, 5000)
	for i := range rows {
		rows[i] = map[string]any{"number": i}
	}
	body := map[string]any{"result": rows, "status": "ok"}
	var got map[string]map[string]any
	if err := json.Unmarshal(keepVars(map[string]any{"text": long, "rows": rows, "body": body}), &got); err != nil {
		t.Fatal(err)
	}
	text := got["text"]
	if n := got["text"][TrimmedKey].(map[string]any)["chars"]; n != float64(20000) || len([]rune(text["$value"].(string))) != textKeep {
		t.Errorf("text: %v", got["text"][TrimmedKey])
	}
	part := got["rows"]["$value"].([]any)
	if got["rows"][TrimmedKey].(map[string]any)["items"] != float64(5000) || len(part) == 0 || len(part) >= 5000 {
		t.Errorf("rows: %d kept", len(part))
	}
	inner := got["body"]["$value"].(map[string]any)
	if inner["status"] != "ok" || inner["result"].(map[string]any)[TrimmedKey] == nil {
		t.Errorf("a map keeps its small entries and trims its large ones: %v", inner)
	}
	raw := keepVars(map[string]any{"a": long, "b": long, "c": long})
	if len(raw) > stepBudget+valueBudget*4 {
		t.Errorf("kept %d bytes", len(raw))
	}

	// Past the step's budget, values are only noted.
	many := map[string]any{}
	for i := range 40 {
		many[string(rune('a'+i%26))+strings.Repeat("x", i)] = long
	}
	var all map[string]map[string]any
	_ = json.Unmarshal(keepVars(many), &all)
	bare := 0
	for _, v := range all {
		if _, ok := v["$value"]; !ok {
			bare++
		}
	}
	if bare == 0 || len(keepVars(many)) > stepBudget+40*1024 {
		t.Errorf("%d values only noted, %d bytes", bare, len(keepVars(many)))
	}
}
