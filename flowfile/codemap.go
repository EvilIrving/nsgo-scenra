package flowfile

import (
	"bytes"
	"errors"
	"maps"

	"go.yaml.in/yaml/v3"
)

// CodeMapFile maps Scenra components, variables and screens to their concrete
// symbols in each target codebase.
const CodeMapFile = ".scenra-map.yaml"

// SymbolMap binds a Scenra component or screen to an implementation symbol for
// one target platform.
type SymbolMap struct {
	Symbol   string            `yaml:"symbol,omitempty" json:"symbol,omitempty"`
	File     string            `yaml:"file,omitempty" json:"file,omitempty"`
	Import   string            `yaml:"import,omitempty" json:"import,omitempty"`
	Props    map[string]string `yaml:"props,omitempty" json:"props,omitempty"`
	Variants map[string]string `yaml:"variants,omitempty" json:"variants,omitempty"`
	Notes    string            `yaml:"notes,omitempty" json:"notes,omitempty"`
}

// CodeMap maps Scenra names (outer key) and target platforms such as nsgo,
// swiftui, compose or web (inner key) to code symbols or variable references.
type CodeMap struct {
	Components map[string]map[string]SymbolMap `yaml:"components,omitempty" json:"components,omitempty"`
	Variables  map[string]map[string]string    `yaml:"variables,omitempty" json:"variables,omitempty"`
	Screens    map[string]map[string]SymbolMap `yaml:"screens,omitempty" json:"screens,omitempty"`
}

// ParseCodeMap strictly decodes a .scenra-map.yaml file.
func ParseCodeMap(data []byte) (*CodeMap, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	c := &CodeMap{}
	if len(doc.Content) == 0 {
		return c, nil
	}
	if doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("code map file must be a YAML mapping")
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(c); err != nil {
		return nil, err
	}
	return c, nil
}

// ForComponent returns a copy of the target symbol mappings for component name,
// or nil if c is nil or name is absent.
func (c *CodeMap) ForComponent(name string) map[string]SymbolMap {
	if c == nil {
		return nil
	}
	return cloneSymbolMaps(c.Components[name])
}

// ForVariable returns a copy of the target mappings for variable name, or nil
// if c is nil or name is absent.
func (c *CodeMap) ForVariable(name string) map[string]string {
	if c == nil {
		return nil
	}
	return maps.Clone(c.Variables[name])
}

// ForScreen returns a copy of the target symbol mappings for screen name, or
// nil if c is nil or name is absent.
func (c *CodeMap) ForScreen(name string) map[string]SymbolMap {
	if c == nil {
		return nil
	}
	return cloneSymbolMaps(c.Screens[name])
}

func cloneSymbolMaps(src map[string]SymbolMap) map[string]SymbolMap {
	if src == nil {
		return nil
	}
	out := make(map[string]SymbolMap, len(src))
	for target, sym := range src {
		sym.Props = maps.Clone(sym.Props)
		sym.Variants = maps.Clone(sym.Variants)
		out[target] = sym
	}
	return out
}
