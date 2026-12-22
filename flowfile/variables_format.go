package flowfile

import (
	"bytes"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// FormatYAML serializes v as canonical variables.yaml bytes that round-trip
// cleanly through ParseVariables.
func (v *Variables) FormatYAML() ([]byte, error) {
	if v == nil || (len(v.Axes) == 0 && len(v.Names) == 0) {
		return []byte("variables: {}\n"), nil
	}

	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}

	if len(v.Axes) > 0 {
		modesNode := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, ax := range v.Axes {
			if !ValidName(ax.Name) || ax.Name == Appearance {
				return nil, fmt.Errorf("invalid mode axis name %q", ax.Name)
			}
			if len(ax.Modes) == 0 {
				return nil, fmt.Errorf("mode axis %q has no modes", ax.Name)
			}
			seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
			for _, m := range ax.Modes {
				if !ValidName(m) {
					return nil, fmt.Errorf("invalid mode name %q on axis %q", m, ax.Name)
				}
				seq.Content = append(seq.Content, strNode(m))
			}
			modesNode.Content = append(modesNode.Content, strNode(ax.Name), seq)
		}
		root.Content = append(root.Content, strNode("modes"), modesNode)
	}

	if len(v.Names) > 0 {
		membersByGroup := map[string][]string{}
		for _, name := range v.Names {
			if g := v.groups[name]; g != "" {
				membersByGroup[g] = append(membersByGroup[g], name)
			}
		}
		canNest := map[string]bool{}
		for g, members := range membersByGroup {
			canNest[g] = v.canNestGroup(g, members)
		}

		varsNode := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		emittedGroup := map[string]bool{}
		for _, name := range v.Names {
			if !validVarName(name) {
				return nil, fmt.Errorf("invalid variable name %q", name)
			}
			if g := v.groups[name]; g != "" && canNest[g] {
				if emittedGroup[g] {
					continue
				}
				emittedGroup[g] = true
				groupMap := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
				for _, m := range membersByGroup[g] {
					node := v.defs[m]
					if node == nil {
						return nil, fmt.Errorf("variable %q has no definition", m)
					}
					valNode, err := varNodeToYAML(node)
					if err != nil {
						return nil, fmt.Errorf("variable %q: %w", m, err)
					}
					leaf := strings.TrimPrefix(m, g+"-")
					groupMap.Content = append(groupMap.Content, strNode(leaf), valNode)
				}
				varsNode.Content = append(varsNode.Content, strNode(g), groupMap)
				continue
			}

			node := v.defs[name]
			if node == nil {
				return nil, fmt.Errorf("variable %q has no definition", name)
			}
			valNode, err := varNodeToYAML(node)
			if err != nil {
				return nil, fmt.Errorf("variable %q: %w", name, err)
			}
			varsNode.Content = append(varsNode.Content, strNode(name), valNode)
		}
		root.Content = append(root.Content, strNode("variables"), varsNode)
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}); err != nil {
		_ = enc.Close()
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (v *Variables) canNestGroup(group string, members []string) bool {
	if !validVarName(group) || v.Has(group) || v.isModeKey(group) || len(members) == 0 {
		return false
	}
	prefix := group + "-"
	for _, m := range members {
		leaf, ok := strings.CutPrefix(m, prefix)
		if !ok || leaf == "" || !validVarName(m) || v.isModeKey(leaf) {
			return false
		}
	}
	return true
}

func varNodeToYAML(n *varNode) (*yaml.Node, error) {
	if n == nil {
		return nil, fmt.Errorf("nil variable node")
	}
	if n.cases == nil {
		if strings.TrimSpace(n.expr) == "" {
			return nil, fmt.Errorf("empty variable expression")
		}
		return strNode(n.expr), nil
	}
	if len(n.cases) == 0 {
		return nil, fmt.Errorf("variable has no mode cases")
	}
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, c := range n.cases {
		key := "default"
		if len(c.modes) > 0 {
			key = strings.Join(c.modes, " ")
		}
		val, err := varNodeToYAML(c.node)
		if err != nil {
			return nil, err
		}
		m.Content = append(m.Content, strNode(key), val)
	}
	return m, nil
}

func strNode(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
}
