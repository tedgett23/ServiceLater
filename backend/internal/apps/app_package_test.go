package apps

import (
	"strings"
	"testing"
)

// Every shipped manifest written by ManifestYAML reads back the same, so editing one in the UI changes only what
// was changed.
func TestManifestYAMLRoundTrips(t *testing.T) {
	names, err := BundledNames()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		b, err := LoadBundled(name)
		if err != nil {
			t.Fatal(err)
		}
		want, err := ParseManifestYAML(b.Files["app.yaml"])
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		data, err := ManifestYAML(want)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ParseManifestYAML(data)
		if err != nil {
			t.Fatalf("%s does not read back: %v\n%s", name, err, data)
		}
		// Written again, it is the same file (an empty list and none are the same to an app).
		again, _ := ManifestYAML(got)
		if string(again) != string(data) || got.Name != want.Name || got.Version != want.Version || len(got.Permissions) != len(want.Permissions) {
			t.Errorf("%s changed:\n%s\n%s", name, data, again)
		}
	}
}

// A new app is an app.yaml alone, and compiles.
func TestANewAppCompiles(t *testing.T) {
	b, err := NewApp(Manifest{Name: "my-team", Description: "Things my team does", Deps: []Dependency{{Name: "core-itsm", Constraint: ">=0.1.0"}}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.Compile()
	if err != nil {
		t.Fatalf("%v\n%s", err, b.Files["app.yaml"])
	}
	if c.Manifest.Version != NewAppVersion || len(c.Definitions) != 0 {
		t.Errorf("new app: %+v", c.Manifest)
	}
}

// Packaging folds local and studio into default/: a studio file over a shipped one is merged, a new one is added
// (without override: replace), and the result compiles as one layer.
func TestPackagingFoldsTheLayersIntoDefault(t *testing.T) {
	b := &Bundle{
		Files: map[string][]byte{
			"app.yaml":                      []byte("apiVersion: 1\nname: folded\nversion: 1.0.0\ndescription: Folded\n"),
			"default/notifications/hi.yaml": []byte("kind: notification\nname: hi\ntitle: Hello\nchannels: [in_app]\n"),
			"local/notifications/hi.yaml":   []byte("body: From local\n"),
		},
		Studio: map[string][]byte{
			"notifications/hi.yaml":  []byte("title: Hello from the studio\n"),
			"notifications/bye.yaml": []byte("override: replace\nkind: notification\nname: bye\ntitle: Bye\nchannels: [in_app]\n"),
			// Regressed: a definition made here (no override key) was packed empty.
			"notifications/new.yaml": []byte("kind: notification\nname: new\ntitle: New\nchannels: [in_app]\n"),
		},
	}
	p, err := b.Packaged()
	if err != nil {
		t.Fatal(err)
	}
	for name := range p.Files {
		if !strings.HasPrefix(name, "default/") && name != "app.yaml" {
			t.Errorf("left outside default/: %s", name)
		}
	}
	hi := string(p.Files["default/notifications/hi.yaml"])
	if !strings.Contains(hi, "Hello from the studio") || !strings.Contains(hi, "From local") {
		t.Errorf("hi: %s", hi)
	}
	if bye := string(p.Files["default/notifications/bye.yaml"]); strings.Contains(bye, "override") {
		t.Errorf("bye keeps its override key: %s", bye)
	}
	if n := string(p.Files["default/notifications/new.yaml"]); !strings.Contains(n, "kind: notification") {
		t.Errorf("new: %s", n)
	}
	if _, data, err := PackBundle(p); err != nil || len(data) == 0 {
		t.Fatalf("it packs: %v", err)
	}
}
