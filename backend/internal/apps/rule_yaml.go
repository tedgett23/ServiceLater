package apps

import (
	"errors"
	"fmt"
	"reflect"

	"gopkg.in/yaml.v3"
)

// Effective is a definition file as every layer makes it, the studio layer included: what is installed. ok is false
// when no layer has the file.
func (b *Bundle) Effective(rel string) (content []byte, ok bool, err error) {
	content, ok, err = b.Below(rel)
	if err != nil {
		return nil, false, err
	}
	over, has := b.Studio[rel]
	switch {
	case !has:
		return content, ok, nil
	case !ok:
		if plain, replaced := withoutReplace(over); replaced {
			return plain, true, nil
		}
		return over, true, nil
	}
	content, err = mergeYAML(content, over)
	return content, err == nil, err
}

// RuleFileFor checks a rule file written by hand (the rule editor, MCP) and makes it name the rule: name must be
// absent or the same, kind absent or rule. It does not compile it: installing does.
func RuleFileFor(name string, data []byte) ([]byte, error) {
	var n yaml.Node
	if err := yaml.Unmarshal(data, &n); err != nil {
		return nil, fmt.Errorf("the rule is not valid YAML: %w", err)
	}
	m := documentMap(&n)
	if m == nil {
		return nil, errors.New("a rule must be a YAML map, as in an app's rules/ folder")
	}
	set := func(key, value string) error {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == key {
				if v := m.Content[i+1]; v.Kind != yaml.ScalarNode || v.Value != value {
					return fmt.Errorf("%s must be %q here, got %q", key, value, v.Value)
				}
				return nil
			}
		}
		m.Content = append([]*yaml.Node{{Kind: yaml.ScalarNode, Value: key}, {Kind: yaml.ScalarNode, Value: value}}, m.Content...)
		return nil
	}
	if err := set("name", name); err != nil {
		return nil, err
	}
	if err := set("kind", "rule"); err != nil {
		return nil, err
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == OverrideKey {
			return nil, errors.New("write the whole rule: the editor works out the override")
		}
	}
	return yaml.Marshal(m)
}

// RuleOverride is what the studio layer keeps for a rule edited over base (what the layers below make it): the
// smallest override that gives want, or want whole with override: replace when merging cannot reproduce it (a list
// item removed from a map inside a list). It is nil when want is base.
func RuleOverride(base, want []byte) ([]byte, error) {
	diff, err := OverrideFor(base, want)
	if err != nil || diff == nil {
		return diff, err
	}
	if merged, err := mergeYAML(base, diff); err == nil && sameYAML(merged, want) {
		return diff, nil
	}
	return append([]byte(OverrideKey+": "+OverrideReplace+"\n"), want...), nil
}

// sameYAML reports whether two YAML documents hold the same values, whatever their layout and comments.
func sameYAML(a, b []byte) bool {
	var x, y any
	if yaml.Unmarshal(a, &x) != nil || yaml.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}
