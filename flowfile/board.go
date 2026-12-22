package flowfile

import (
	"bytes"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// BoardFile stores a project's spatial multi-artboard layout at the project
// root so screens, components and flows keep their positions and sections.
const BoardFile = ".scenra-board.yaml"

const (
	defaultBoardCols             = 4
	defaultBoardGapX             = 80.0
	defaultBoardGapY             = 100.0
	defaultBoardScreenW          = 390.0
	defaultBoardScreenH          = 844.0
	defaultBoardComponentW       = 320.0
	defaultBoardComponentH       = 180.0
	defaultBoardFlowW            = 640.0
	defaultBoardFlowH            = 420.0
	defaultBoardSectionPadX      = 48.0
	defaultBoardSectionPadTop    = 64.0
	defaultBoardSectionPadBottom = 48.0
)

// Board holds spatial coordinates and section frames for a Scenra project.
type Board struct {
	Version  int            `yaml:"version,omitempty" json:"version,omitempty"`
	Sections []BoardSection `yaml:"sections,omitempty" json:"sections,omitempty"`
	Items    []BoardItem    `yaml:"items,omitempty" json:"items,omitempty"`
}

// BoardItem places a project file (screen, component or flow) on the spatial
// board.
type BoardItem struct {
	Path    string  `yaml:"path" json:"path"`
	X       float64 `yaml:"x" json:"x"`
	Y       float64 `yaml:"y" json:"y"`
	W       float64 `yaml:"w,omitempty" json:"w,omitempty"`
	H       float64 `yaml:"h,omitempty" json:"h,omitempty"`
	Section string  `yaml:"section,omitempty" json:"section,omitempty"`
	Hidden  bool    `yaml:"hidden,omitempty" json:"hidden,omitempty"`
	Locked  bool    `yaml:"locked,omitempty" json:"locked,omitempty"`
}

// BoardSection draws a named backdrop frame around a group of board items.
type BoardSection struct {
	Name  string  `yaml:"name" json:"name"`
	X     float64 `yaml:"x" json:"x"`
	Y     float64 `yaml:"y" json:"y"`
	W     float64 `yaml:"w" json:"w"`
	H     float64 `yaml:"h" json:"h"`
	Color string  `yaml:"color,omitempty" json:"color,omitempty"`
}

// ParseBoard strictly decodes and validates a .scenra-board.yaml file.
func ParseBoard(data []byte) (*Board, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	b := &Board{}
	if len(doc.Content) == 0 {
		return b, nil
	}
	if doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("board file must be a YAML mapping")
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(b); err != nil {
		return nil, err
	}
	if err := b.Validate(); err != nil {
		return nil, err
	}
	return b, nil
}

// Format encodes b as canonical YAML with 2-space indentation.
func (b *Board) Format() ([]byte, error) {
	if b == nil {
		b = &Board{}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(b); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Validate checks version, section uniqueness and bounds, item uniqueness and
// bounds, and section references when Sections are declared.
func (b *Board) Validate() error {
	if b == nil {
		return nil
	}
	if b.Version < 0 {
		return fmt.Errorf("version %d must not be negative", b.Version)
	}
	sectionSet := make(map[string]bool, len(b.Sections))
	for i, s := range b.Sections {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			return fmt.Errorf("section %d: name must not be empty", i)
		}
		if sectionSet[s.Name] {
			return fmt.Errorf("duplicate section %q", s.Name)
		}
		sectionSet[s.Name] = true
		if err := validateBoardRect(fmt.Sprintf("section %q", s.Name), s.X, s.Y, s.W, s.H); err != nil {
			return err
		}
		if s.Color != "" && !validBoardColor(s.Color) {
			return fmt.Errorf("section %q: invalid color %q", s.Name, s.Color)
		}
	}

	itemSet := make(map[string]bool, len(b.Items))
	for i, item := range b.Items {
		if strings.TrimSpace(item.Path) == "" {
			return fmt.Errorf("item %d: path must not be empty", i)
		}
		clean := normalizeBoardPath(item.Path)
		if itemSet[clean] {
			return fmt.Errorf("duplicate item path %q", clean)
		}
		itemSet[clean] = true
		if err := validateBoardRect(fmt.Sprintf("item %q", item.Path), item.X, item.Y, item.W, item.H); err != nil {
			return err
		}
		if item.Section != "" && len(b.Sections) > 0 && !sectionSet[item.Section] {
			return fmt.Errorf("item %q: unknown section %q", item.Path, item.Section)
		}
	}
	return nil
}

// AutoLayoutBoard places items into clean, non-overlapping rows grouped by
// Section (preserving first-seen section and item order). When cols <= 0 it
// defaults to 4; when gapX or gapY <= 0 they default to 80 and 100.
func AutoLayoutBoard(items []BoardItem, cols int, gapX, gapY float64) *Board {
	if cols <= 0 {
		cols = defaultBoardCols
	}
	if gapX <= 0 {
		gapX = defaultBoardGapX
	}
	if gapY <= 0 {
		gapY = defaultBoardGapY
	}
	b := &Board{Version: 1}
	if len(items) == 0 {
		return b
	}

	type group struct {
		name  string
		items []BoardItem
	}
	var order []string
	bySection := map[string][]BoardItem{}
	hasNamedSection := false
	for _, raw := range items {
		item := raw
		item.Path = normalizeBoardPath(item.Path)
		if item.W <= 0 || item.H <= 0 {
			dw, dh := defaultBoardItemSize(item.Path)
			if item.W <= 0 {
				item.W = dw
			}
			if item.H <= 0 {
				item.H = dh
			}
		}
		if item.Section != "" {
			hasNamedSection = true
		}
		if _, exists := bySection[item.Section]; !exists {
			order = append(order, item.Section)
		}
		bySection[item.Section] = append(bySection[item.Section], item)
	}

	var groups []group
	for _, name := range order {
		if name == "" {
			continue
		}
		groups = append(groups, group{name: name, items: bySection[name]})
	}
	if ungrouped, ok := bySection[""]; ok {
		groups = append(groups, group{name: "", items: ungrouped})
	}

	cursorY := 0.0
	for _, g := range groups {
		named := hasNamedSection && g.name != ""
		originX := 0.0
		originY := cursorY
		if named {
			originX = defaultBoardSectionPadX
			originY = cursorY + defaultBoardSectionPadTop
		}

		curX, curY := originX, originY
		rowH := 0.0
		maxX := originX
		maxY := originY
		for i, item := range g.items {
			if i > 0 && i%cols == 0 {
				curX = originX
				curY += rowH + gapY
				rowH = 0
			}
			item.X = curX
			item.Y = curY
			b.Items = append(b.Items, item)

			if right := item.X + item.W; right > maxX {
				maxX = right
			}
			if bottom := item.Y + item.H; bottom > maxY {
				maxY = bottom
			}
			if item.H > rowH {
				rowH = item.H
			}
			curX += item.W + gapX
		}

		contentW := maxX - originX
		contentH := maxY - originY
		if named {
			sec := BoardSection{
				Name: g.name,
				X:    0,
				Y:    cursorY,
				W:    contentW + defaultBoardSectionPadX*2,
				H:    contentH + defaultBoardSectionPadTop + defaultBoardSectionPadBottom,
			}
			b.Sections = append(b.Sections, sec)
			cursorY = sec.Y + sec.H + gapY
		} else {
			cursorY = originY + contentH + gapY
		}
	}
	return b
}

// UpsertItem replaces the existing item matching item.Path in place, or appends
// item when absent.
func (b *Board) UpsertItem(item BoardItem) {
	if b == nil {
		return
	}
	item.Path = normalizeBoardPath(item.Path)
	for i := range b.Items {
		if normalizeBoardPath(b.Items[i].Path) == item.Path {
			b.Items[i] = item
			return
		}
	}
	b.Items = append(b.Items, item)
}

// MoveItem updates the position of the item matching path. Callers enforce
// Item.Locked for interactive drags.
func (b *Board) MoveItem(itemPath string, x, y float64) {
	if b == nil {
		return
	}
	clean := normalizeBoardPath(itemPath)
	for i := range b.Items {
		if normalizeBoardPath(b.Items[i].Path) == clean {
			b.Items[i].X = x
			b.Items[i].Y = y
			return
		}
	}
}

// RemoveItem deletes the item matching path while preserving the order of
// remaining items.
func (b *Board) RemoveItem(itemPath string) {
	if b == nil {
		return
	}
	clean := normalizeBoardPath(itemPath)
	b.Items = slices.DeleteFunc(b.Items, func(item BoardItem) bool {
		return normalizeBoardPath(item.Path) == clean
	})
}

func validateBoardRect(label string, x, y, w, h float64) error {
	for axis, v := range map[string]float64{"x": x, "y": y, "w": w, "h": h} {
		if !isFinite(v) {
			return fmt.Errorf("%s: %s must be finite", label, axis)
		}
	}
	if w < 0 {
		return fmt.Errorf("%s: w %g must not be negative", label, w)
	}
	if h < 0 {
		return fmt.Errorf("%s: h %g must not be negative", label, h)
	}
	return nil
}

func validBoardColor(s string) bool {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "#") {
		_, ok := hexColor(s[1:])
		return ok
	}
	_, ok := namedColor(s)
	return ok
}

func normalizeBoardPath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if p == "" {
		return ""
	}
	return path.Clean(strings.TrimPrefix(p, "./"))
}

func defaultBoardItemSize(p string) (float64, float64) {
	switch {
	case strings.HasPrefix(p, "components/"):
		return defaultBoardComponentW, defaultBoardComponentH
	case strings.HasPrefix(p, "flows/"):
		return defaultBoardFlowW, defaultBoardFlowH
	default:
		return defaultBoardScreenW, defaultBoardScreenH
	}
}
