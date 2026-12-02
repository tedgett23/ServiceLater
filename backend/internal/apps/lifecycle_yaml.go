package apps

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// LifecycleYAML writes a lifecycle as an app's lifecycles/<type>.yaml says it: states in their order as a map of id
// to label and category, then the moves. It reads back to the same lifecycle (TestLifecycleYAMLRoundTrips).
func LifecycleYAML(l *Lifecycle) ([]byte, error) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	addScalar(m, "kind", "lifecycle")
	addScalar(m, "record_type", l.RecordType)
	addScalar(m, "initial", l.Initial)
	states := &yaml.Node{Kind: yaml.MappingNode}
	for _, st := range l.States {
		one := &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle}
		addScalar(one, "label", st.Label)
		addScalar(one, "category", string(st.Category))
		if st.RenamedFrom != "" {
			addScalar(one, "renamed_from", st.RenamedFrom)
		}
		states.Content = append(states.Content, scalar(st.ID), one)
	}
	m.Content = append(m.Content, scalar("states"), states)
	moves := &yaml.Node{Kind: yaml.SequenceNode}
	for i, t := range l.Transitions {
		one := &yaml.Node{Kind: yaml.MappingNode}
		addScalar(one, "from", t.From)
		addScalar(one, "to", t.To)
		addScalar(one, "verb", t.Verb)
		if t.Primary {
			one.Content = append(one.Content, scalar("primary"), boolNode(true))
		}
		if t.Automatic {
			one.Content = append(one.Content, scalar("automatic"), boolNode(true))
		}
		if t.When != "" {
			addScalar(one, "when", t.When)
			addScalar(one, "error", t.Error)
		}
		if len(t.Guards) > 0 {
			gs := &yaml.Node{Kind: yaml.SequenceNode}
			for _, g := range t.Guards {
				gn := &yaml.Node{Kind: yaml.MappingNode}
				addScalar(gn, "when", g.When)
				addScalar(gn, "error", g.Error)
				gs.Content = append(gs.Content, gn)
			}
			one.Content = append(one.Content, scalar("guards"), gs)
		}
		if len(t.Lookups) > 0 {
			ln, err := lookupsNode(t.Lookups)
			if err != nil {
				return nil, fmt.Errorf("transitions[%d]: %w", i, err)
			}
			one.Content = append(one.Content, scalar("lookups"), ln)
		}
		moves.Content = append(moves.Content, one)
	}
	m.Content = append(m.Content, scalar("transitions"), moves)
	return marshalIndent2(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{m}})
}

func boolNode(b bool) *yaml.Node {
	v := "false"
	if b {
		v = "true"
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: v}
}
