package api

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/servicelater/servicelater/backend/internal/apps"
)

// The definition editor knows every kind apps can write and read back, and nothing else; the API document's enum for
// {kind} says the same.
func TestTheDefinitionEditorCoversEveryEditableKind(t *testing.T) {
	kinds := slices.Sorted(maps.Keys(defKinds))
	want := slices.Sorted(slices.Values(apps.EditableKinds))
	if !slices.Equal(kinds, want) {
		t.Fatalf("defKinds has %v, apps.EditableKinds %v", kinds, want)
	}
	enum := strings.Split(strings.TrimPrefix(paramSchemas["definitions/kind"], "enum:"), "|")
	if slices.Sort(enum); !slices.Equal(enum, want) {
		t.Fatalf("the {kind} enum is %v, want %v", enum, want)
	}
	for _, k := range defKinds {
		if k.Folder == "" || k.Edit == "" || k.Label == nil {
			t.Errorf("a kind is missing its folder, permission or label: %+v", k)
		}
	}
}
