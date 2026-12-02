package apps

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// FormatVersion is the version of the app format this build understands (apiVersion in app.yaml).
const FormatVersion = 1

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)

type Manifest struct {
	APIVersion  int          `yaml:"apiVersion" json:"apiVersion"`
	Name        string       `yaml:"name" json:"name"`
	Version     string       `yaml:"version" json:"version"`
	Author      string       `yaml:"author" json:"author"`
	Description string       `yaml:"description" json:"description"`
	MinVersion  string       `yaml:"ServiceLater_min_version" json:"ServiceLater_min_version"`
	Deps        []Dependency `yaml:"dependencies" json:"dependencies"`
	Permissions []string     `yaml:"permissions" json:"permissions"`
	Config      []ConfigItem `yaml:"config" json:"config"`
	// Section is how the app appears in the navigation; absent, it gets one by its record types.
	Section *NavSection `yaml:"section" json:"section,omitempty"`
}

// Dependency is written in YAML as a one-entry map: `- core-itsm: ">=0.1.0"`.
type Dependency struct {
	Name       string `json:"name"`
	Constraint string `json:"constraint"`
}

func (d *Dependency) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode || len(n.Content) != 2 {
		return fmt.Errorf("line %d: a dependency is one entry like `core-itsm: \">=0.1.0\"`", n.Line)
	}
	d.Name = n.Content[0].Value
	d.Constraint = n.Content[1].Value
	return nil
}

func (d Dependency) MarshalYAML() (any, error) { return map[string]string{d.Name: d.Constraint}, nil }

type ConfigItem struct {
	Key   string `yaml:"key" json:"key"`
	Label string `yaml:"label" json:"label"`
	Type  string `yaml:"type" json:"type"` // string, secret, bool or int
	// Default is a setting's value until an admin sets one (not for secrets).
	Default any `yaml:"default,omitempty" json:"default,omitempty"`
}

// decodeStrict parses YAML and rejects unknown fields, so a typo like `discription:` is an error, not silence.
func decodeStrict(data []byte, into any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(into); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func parseManifest(data []byte, p *Problems) *Manifest {
	const file = "app.yaml"
	var m Manifest
	if err := decodeStrict(data, &m); err != nil {
		p.add(file, "%v", err)
		return nil
	}
	if m.APIVersion != FormatVersion {
		p.add(file, "apiVersion must be %d (this build understands only that format), got %d", FormatVersion, m.APIVersion)
	}
	if !nameRE.MatchString(m.Name) {
		p.add(file, "name %q must be 2-63 characters: lowercase letters, digits and hyphens, starting with a letter", m.Name)
	}
	if _, err := ParseVersion(m.Version); err != nil {
		p.add(file, "version: %v", err)
	}
	if m.Description == "" {
		p.add(file, "description is required")
	}
	if m.MinVersion != "" {
		if _, err := ParseVersion(m.MinVersion); err != nil {
			p.add(file, "ServiceLater_min_version: %v", err)
		}
	}
	seen := map[string]bool{}
	for _, d := range m.Deps {
		switch {
		case !nameRE.MatchString(d.Name):
			p.add(file, "dependency name %q is not a valid app name", d.Name)
		case d.Name == m.Name:
			p.add(file, "an app cannot depend on itself")
		case seen[d.Name]:
			p.add(file, "dependency %q is listed twice", d.Name)
		}
		seen[d.Name] = true
		if _, err := ParseConstraint(d.Constraint); err != nil {
			p.add(file, "dependency %s: %v", d.Name, err)
		}
	}
	seenPerm := map[string]bool{}
	for _, perm := range m.Permissions {
		switch {
		case seenPerm[perm]:
			p.add(file, "permission %q is listed twice", perm)
		case strings.HasPrefix(perm, "http:"):
			// A host the app's http.request steps may call: http:api.example.com, or http:*.example.com.
			if !hostPermRE.MatchString(strings.TrimPrefix(perm, "http:")) {
				p.add(file, "permissions: %q is not a host to allow (such as http:api.example.com or http:*.example.com)", perm)
			}
		case strings.HasPrefix(perm, "notify:"):
			// A capability for a step that is not built yet; declared now, checked then.
		default:
			if msg := checkPermission(perm); msg != "" {
				p.add(file, "permissions: %s", msg)
			}
		}
		seenPerm[perm] = true
	}
	if m.Section != nil {
		m.Section.check(p)
	}
	keys := map[string]bool{}
	for _, c := range m.Config {
		switch {
		case c.Key == "" || c.Label == "":
			p.add(file, "every config item needs a key and a label")
		case keys[c.Key]:
			p.add(file, "config key %q is listed twice", c.Key)
		case !configKeyRE.MatchString(c.Key):
			p.add(file, "config key %q must be lowercase letters, digits and underscores, starting with a letter (it is read as config.%s)", c.Key, c.Key)
		case c.Type != "string" && c.Type != "secret" && c.Type != "bool" && c.Type != "int":
			p.add(file, "config %q: type must be string, secret, bool or int", c.Key)
		case c.Default != nil && c.Type == "secret":
			p.add(file, "config %q: a secret has no default", c.Key)
		case c.Default != nil:
			if _, err := c.Check(c.Default); err != nil {
				p.add(file, "config %q: default: %v", c.Key, err)
			}
		}
		keys[c.Key] = true
	}
	return &m
}

// ValidName reports whether s may name an app or a definition: lower case letters, digits and dashes, starting with
// a letter, 2 to 63 characters.
func ValidName(s string) bool { return nameRE.MatchString(s) }
