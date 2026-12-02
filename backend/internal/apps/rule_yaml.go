package apps

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"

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
	return marshalIndent2(m)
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

// RuleYAML writes a rule as its file in an app's rules/ folder, as the rule editor's form saves it: the keys in the
// order people write them, defaults left out, values as =expressions or literals, scripts as blocks. Reading it back
// gives the same rule (TestRuleYAMLRoundTrips).
func RuleYAML(r *Rule) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	addScalar(m, "kind", "rule")
	addScalar(m, "name", r.Name)
	addScalar(m, "record_type", r.RecordType)
	addScalar(m, "timing", r.Timing)
	m.Content = append(m.Content, scalar("on"), flowList(r.On))
	if r.Order != defaultOrder {
		m.Content = append(m.Content, scalar("order"), intNode(r.Order))
	}
	if r.When != "" {
		addScalar(m, "when", r.When)
	}
	if r.OnError != "" && r.OnError != OnErrorBlock {
		addScalar(m, "on_error", r.OnError)
	}
	if r.RunAs != "" {
		addScalar(m, "run_as", r.RunAs)
	}
	if len(r.Lookups) > 0 {
		lm, err := lookupsNode(r.Lookups)
		if err != nil {
			return nil, err
		}
		m.Content = append(m.Content, scalar("lookups"), lm)
	}
	run := &yaml.Node{Kind: yaml.SequenceNode}
	for i, a := range r.Run {
		n, err := actionNode(a)
		if err != nil {
			return nil, fmt.Errorf("run[%d]: %w", i, err)
		}
		run.Content = append(run.Content, n)
	}
	m.Content = append(m.Content, scalar("run"), run)
	return marshalIndent2(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{m}})
}

// marshalIndent2 writes YAML indented by two spaces, as apps' own files are.
func marshalIndent2(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func actionNode(a Action) (*yaml.Node, error) {
	n := &yaml.Node{Kind: yaml.MappingNode}
	addScalar(n, "action", a.Action)
	if a.When != "" {
		addScalar(n, "when", a.When)
	}
	if a.Field != "" {
		addScalar(n, "field", a.Field)
	}
	for _, v := range []struct {
		key string
		v   *Value
	}{{"value", a.Value}, {"message", a.Message}, {"body", a.Body}} {
		if v.v == nil {
			continue
		}
		node, err := valueNode(v.v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", v.key, err)
		}
		n.Content = append(n.Content, scalar(v.key), node)
	}
	if a.Internal {
		n.Content = append(n.Content, scalar("internal"), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
	}
	if a.Workflow != "" {
		addScalar(n, "workflow", a.Workflow)
	}
	if a.Template != "" {
		addScalar(n, "template", a.Template)
	}
	if len(a.To) > 0 {
		n.Content = append(n.Content, scalar("to"), flowList(a.To))
	}
	if a.Linked != "" {
		addScalar(n, "linked", a.Linked)
	}
	if a.Status != "" {
		addScalar(n, "status", a.Status)
	}
	if len(a.Set) > 0 {
		set := &yaml.Node{Kind: yaml.MappingNode}
		for _, field := range sortedKeys(a.Set) {
			v, err := valueNode(a.Set[field])
			if err != nil {
				return nil, fmt.Errorf("set: %s: %w", field, err)
			}
			set.Content = append(set.Content, scalar(field), v)
		}
		n.Content = append(n.Content, scalar("set"), set)
	}
	if a.Script != "" {
		n.Content = append(n.Content, scalar("script"), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.LiteralStyle,
			Value: strings.TrimRight(a.Script, "\n") + "\n"})
	}
	return n, nil
}

func flowList(items []string) *yaml.Node {
	l := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	for _, s := range items {
		l.Content = append(l.Content, scalar(s))
	}
	return l
}

// RuleAction is one kind of rule action, for the rule editor: its name, what people call it, and the timings it is
// allowed at (validateStructure says the same in its problems).
type RuleAction struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Timings []string `json:"timings"`
}

// RuleActions are the actions a rule may run, in the order the editor offers them.
var RuleActions = []RuleAction{
	{"set", "Set a field", []string{TimingBefore}},
	{"abort", "Refuse the save", []string{TimingBefore, TimingAfter}},
	{"comment.add", "Add a comment", []string{TimingAfter, TimingAsync}},
	{"notify", "Notify people", []string{TimingAfter, TimingAsync}},
	{"workflow.start", "Start a workflow", []string{TimingAfter, TimingAsync}},
	{"record.update", "Update the record", []string{TimingAsync}},
	{"linked.update", "Update linked records", []string{TimingAsync}},
	{"script", "Run a script", []string{TimingBefore, TimingAsync}},
}

// lookupsNode writes lookups (a rule's or a transition's) as their files say them, in name order.
func lookupsNode(ls Lookups) (*yaml.Node, error) {
	lm := &yaml.Node{Kind: yaml.MappingNode}
	for _, name := range sortedKeys(ls) {
		l := ls[name]
		one := &yaml.Node{Kind: yaml.MappingNode}
		addScalar(one, "count", l.Count)
		where := &yaml.Node{Kind: yaml.MappingNode}
		for _, field := range sortedKeys(l.Where) {
			ops := &yaml.Node{Kind: yaml.MappingNode}
			for _, op := range sortedKeys(l.Where[field]) {
				v, err := valueNode(l.Where[field][op])
				if err != nil {
					return nil, fmt.Errorf("lookups: %s: %s: %w", name, field, err)
				}
				ops.Content = append(ops.Content, scalar(op), v)
			}
			where.Content = append(where.Content, scalar(field), ops)
		}
		one.Content = append(one.Content, scalar("where"), where)
		lm.Content = append(lm.Content, scalar(name), one)
	}
	return lm, nil
}
