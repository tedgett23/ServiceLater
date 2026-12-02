package apps

import (
	"archive/zip"
	"bytes"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Making and packaging apps from ServiceLater itself (docs/apps-platform.md §4.8), as Splunk makes and packages apps
// from its UI: a new app is an app.yaml alone, its definitions are added in the editors (its studio layer), its
// manifest is edited here, and it downloads as the .zip `app pack` would write, with every layer folded into default/.

// NewAppVersion is the version a new app starts at.
const NewAppVersion = "0.1.0"

// NewApp is the bundle of a new, empty app.
func NewApp(m Manifest) (*Bundle, error) {
	m.APIVersion = FormatVersion
	if m.Version == "" {
		m.Version = NewAppVersion
	}
	data, err := ManifestYAML(&m)
	if err != nil {
		return nil, err
	}
	return &Bundle{Files: map[string][]byte{"app.yaml": data}}, nil
}

type manifestFile struct {
	APIVersion  int             `yaml:"apiVersion"`
	Name        string          `yaml:"name"`
	Version     string          `yaml:"version"`
	Author      string          `yaml:"author,omitempty"`
	Description string          `yaml:"description,omitempty"`
	MinVersion  string          `yaml:"ServiceLater_min_version,omitempty"`
	Deps        []Dependency    `yaml:"dependencies,omitempty"`
	Permissions []string        `yaml:"permissions,omitempty"`
	Config      []ConfigItem    `yaml:"config,omitempty"`
	Section     *navSectionFile `yaml:"section,omitempty"`
}

type navSectionFile struct {
	Label  string            `yaml:"label,omitempty"`
	Icon   string            `yaml:"icon,omitempty"`
	Order  int               `yaml:"order,omitempty"`
	Hidden bool              `yaml:"hidden,omitempty"`
	Links  []sectionLinkFile `yaml:"links,omitempty"`
	New    *sectionLinkFile  `yaml:"new,omitempty"`
}

type sectionLinkFile struct {
	Label      string `yaml:"label"`
	Href       string `yaml:"href"`
	Permission string `yaml:"permission,omitempty"`
}

// ManifestYAML is a manifest as app.yaml, with only what it sets (TestManifestYAMLRoundTrips).
func ManifestYAML(m *Manifest) ([]byte, error) {
	f := manifestFile{APIVersion: m.APIVersion, Name: m.Name, Version: m.Version, Author: strings.TrimSpace(m.Author),
		Description: strings.TrimSpace(m.Description), MinVersion: m.MinVersion, Deps: m.Deps, Permissions: m.Permissions, Config: m.Config}
	if s := m.Section; s != nil {
		sf := &navSectionFile{Label: s.Label, Icon: s.Icon, Order: s.Order, Hidden: s.Hidden}
		for _, l := range s.Links {
			sf.Links = append(sf.Links, sectionLinkFile(l))
		}
		if s.New != nil {
			n := sectionLinkFile(*s.New)
			sf.New = &n
		}
		f.Section = sf
	}
	return marshalIndent2(f)
}

// ParseManifestYAML reads and checks an app.yaml on its own.
func ParseManifestYAML(data []byte) (*Manifest, error) {
	var p Problems
	m := parseManifest(data, &p)
	if len(p) > 0 {
		return nil, p
	}
	return m, nil
}

// Packaged is the app as one shipped layer: its local and studio layers folded into default/, as packaging an app in
// Splunk merges local into default. What it downloads as, to install on another instance or to keep in a repository.
// The instance's own local folder (SL_APPS_LOCAL_DIR) stays out: it belongs to this instance.
func (b *Bundle) Packaged() (*Bundle, error) {
	out := &Bundle{Files: map[string][]byte{}}
	local := map[string][]byte{}
	for name, data := range b.Files {
		switch {
		case name == "app.yaml" || name == "README.md" || strings.HasPrefix(name, "default/"):
			out.Files[name] = data
		case strings.HasPrefix(name, "local/"):
			local[strings.TrimPrefix(name, "local/")] = data
		}
	}
	for _, layer := range []map[string][]byte{local, b.Studio} {
		rels := make([]string, 0, len(layer))
		for rel := range layer {
			rels = append(rels, rel)
		}
		sort.Strings(rels)
		for _, rel := range rels {
			data, key := layer[rel], "default/"+rel
			isYAML := strings.HasSuffix(rel, ".yaml") || strings.HasSuffix(rel, ".yml")
			if base, ok := out.Files[key]; ok && isYAML {
				merged, err := mergeYAML(base, data)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", rel, err)
				}
				out.Files[key] = merged
				continue
			}
			if isYAML {
				if plain, ok := withoutReplace(data); ok {
					data = plain
				}
			}
			out.Files[key] = data
		}
	}
	return out, nil
}

// zipBundle writes a bundle's files as a .zip, deterministically: sorted entries and fixed timestamps, so the same
// app gives identical bytes.
func zipBundle(b *Bundle) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(b.Files))
	for n := range b.Files {
		names = append(names, n)
	}
	sort.Strings(names)
	stamp := time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, n := range names {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Deflate, Modified: stamp})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(b.Files[n]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// PackBundle checks a bundle's shipped layer and writes it as <name>-<version>.zip.
func PackBundle(b *Bundle) (name string, archive []byte, err error) {
	shipped := b.Shipped()
	c, err := shipped.Compile()
	if err != nil {
		return "", nil, err
	}
	archive, err = zipBundle(shipped)
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("%s-%s.zip", c.Manifest.Name, c.Manifest.Version), archive, nil
}
