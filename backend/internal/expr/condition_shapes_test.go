package expr

import (
	"encoding/json"
	"os"
	"testing"
)

// The web's condition builder writes CEL in fixed shapes (web/src/lib/conditions.ts). Its tests keep every shape in
// web/tests/condition-shapes.json; each must compile in the rule environment, with the extra fields the builder's
// tests use, so the builder never writes a condition the server refuses.
func TestTheConditionBuilderWritesCELTheServerCompiles(t *testing.T) {
	raw, err := os.ReadFile("../../../web/tests/condition-shapes.json")
	if err != nil {
		t.Fatal(err)
	}
	var shapes []string
	if err := json.Unmarshal(raw, &shapes); err != nil {
		t.Fatal(err)
	}
	env, err := RuleFor(FieldTypes{"category": FieldText, "vip": FieldBool, "cost": FieldNumber, "asset_tag": FieldText, "due": FieldTime})
	if err != nil {
		t.Fatal(err)
	}
	if len(shapes) < 70 {
		t.Fatalf("only %d shapes", len(shapes))
	}
	for _, src := range shapes {
		if _, err := env.Compile(src); err != nil {
			t.Errorf("%s: %v", src, err)
		}
	}
}
