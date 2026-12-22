package flowfile

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// DesignPatchOp describes a single edit applied to a design or component screen.
type DesignPatchOp struct {
	Op      string `json:"op"`
	Path    string `json:"path,omitempty"`
	Attr    string `json:"attr,omitempty"`
	Value   string `json:"value,omitempty"`
	Content string `json:"content,omitempty"`
	Key     string `json:"key,omitempty"`
	Index   *int   `json:"index,omitempty"`
}

// FlowPatchOp describes a single edit applied to a flow chart.
type FlowPatchOp struct {
	Op        string `json:"op"`
	ID        string `json:"id,omitempty"`
	Label     string `json:"label,omitempty"`
	Note      string `json:"note,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Status    string `json:"status,omitempty"`
	Rename    string `json:"rename,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	Dashed    *bool  `json:"dashed,omitempty"`
	Direction string `json:"direction,omitempty"`
}

// ApplyDesignPatch clones f and applies ops atomically to the selected screen.
// On any error, the original f is returned unchanged.
func ApplyDesignPatch(f File, screenID string, ops []DesignPatchOp) (File, error) {
	if f.Kind == Chart {
		return f, errors.New("cannot apply design patch to a flow file")
	}
	if len(f.Screens) == 0 {
		return f, errors.New("file has no screens")
	}
	var idx int
	if screenID == "" {
		if len(f.Screens) > 1 {
			return f, fmt.Errorf("file has %d screens; specify screenID", len(f.Screens))
		}
		idx = 0
	} else {
		var ok bool
		idx, ok = f.Screen(screenID)
		if !ok {
			return f, fmt.Errorf("no screen %q", screenID)
		}
	}
	next := f.Clone()
	screen := &next.Screens[idx]
	for i, op := range ops {
		if err := applyDesignOp(next.Kind, screen, op); err != nil {
			return f, fmt.Errorf("op %d (%s): %w", i, op.Op, err)
		}
	}
	return next, nil
}

func applyDesignOp(kind Kind, s *Screen, op DesignPatchOp) error {
	switch op.Op {
	case "set_attr":
		key := patchAttrKey(op)
		if key == "" {
			return errors.New("attr is required")
		}
		el, ok := ElementAt(s.UI, op.Path)
		if !ok {
			return fmt.Errorf("no element at %s", op.Path)
		}
		value, err := validateElementAttr(el, key, op.Value)
		if err != nil {
			return err
		}
		ui, err := SetAttr(s.UI, op.Path, key, value)
		if err != nil {
			return err
		}
		s.UI = ui
		return nil
	case "delete_attr":
		key := patchAttrKey(op)
		if key == "" {
			return errors.New("attr is required")
		}
		ui, err := SetAttr(s.UI, op.Path, key, "")
		if err != nil {
			return err
		}
		s.UI = ui
		return nil
	case "set_text":
		el, ok := ElementAt(s.UI, op.Path)
		if !ok {
			return fmt.Errorf("no element at %s", op.Path)
		}
		el.Text = op.Value
		if msg := checkElement(el); msg != "" {
			return errors.New(msg)
		}
		if el.Kind == "icon" {
			el.Text = normalizeIconAttr(el.Text)
		}
		ui, err := ReplaceElement(s.UI, op.Path, []Element{el})
		if err != nil {
			return err
		}
		s.UI = ui
		return nil
	case "set_note":
		ui, err := SetNote(s.UI, op.Path, op.Value)
		if err != nil {
			return err
		}
		s.UI = ui
		return nil
	case "replace_element":
		at, err := ParsePath(op.Path)
		if err != nil {
			return err
		}
		if _, ok := ElementAt(s.UI, op.Path); !ok {
			return fmt.Errorf("no element at %s", op.Path)
		}
		parentKind := parentKindAt(s.UI, at)
		els, err := parsePatchElements(kind, parentKind, op.Content)
		if err != nil {
			return err
		}
		if err := checkPlacement(s.UI, at, els, true); err != nil {
			return err
		}
		ui, err := ReplaceElement(s.UI, op.Path, els)
		if err != nil {
			return err
		}
		s.UI = ui
		return nil
	case "insert_child":
		if op.Path == "" {
			els, err := parsePatchElements(kind, "", op.Content)
			if err != nil {
				return err
			}
			if err := checkChildren(nil, s.UI, els); err != nil {
				return err
			}
			ui, err := insertAt(s.UI, els, op.Index)
			if err != nil {
				return err
			}
			s.UI = ui
			return nil
		}
		parent, ok := ElementAt(s.UI, op.Path)
		if !ok {
			return fmt.Errorf("no element at %s", op.Path)
		}
		spec, _ := Spec(parent.Kind)
		if !spec.Holds && parent.Kind != "use" {
			return fmt.Errorf("%s cannot hold children", parent.Kind)
		}
		els, err := parsePatchElements(kind, parent.Kind, op.Content)
		if err != nil {
			return err
		}
		if err := checkChildren(&parent, parent.Children, els); err != nil {
			return err
		}
		children, err := insertAt(parent.Children, els, op.Index)
		if err != nil {
			return err
		}
		parent.Children = children
		ui, err := ReplaceElement(s.UI, op.Path, []Element{parent})
		if err != nil {
			return err
		}
		s.UI = ui
		return nil
	case "insert_before", "insert_after":
		at, err := ParsePath(op.Path)
		if err != nil {
			return err
		}
		target, ok := ElementAt(s.UI, op.Path)
		if !ok {
			return fmt.Errorf("no element at %s", op.Path)
		}
		parentKind := parentKindAt(s.UI, at)
		els, err := parsePatchElements(kind, parentKind, op.Content)
		if err != nil {
			return err
		}
		if err := checkPlacement(s.UI, at, els, false); err != nil {
			return err
		}
		var combined []Element
		if op.Op == "insert_before" {
			combined = slices.Concat(els, []Element{target})
		} else {
			combined = slices.Concat([]Element{target}, els)
		}
		ui, err := ReplaceElement(s.UI, op.Path, combined)
		if err != nil {
			return err
		}
		s.UI = ui
		return nil
	case "delete_element":
		ui, err := ReplaceElement(s.UI, op.Path, nil)
		if err != nil {
			return err
		}
		s.UI = ui
		return nil
	case "set_screen_attr":
		key := patchAttrKey(op)
		if key == "" {
			return errors.New("attr is required")
		}
		return setScreenAttr(kind, s, key, op.Value)
	default:
		return fmt.Errorf("unknown op %q", op.Op)
	}
}

func patchAttrKey(op DesignPatchOp) string {
	if op.Attr != "" {
		return op.Attr
	}
	return op.Key
}

func parentKindAt(root []Element, at []int) string {
	if len(at) <= 1 {
		return ""
	}
	p, ok := ElementAt(root, FormatPath(at[:len(at)-1]))
	if !ok {
		return ""
	}
	return p.Kind
}

func parsePatchElements(kind Kind, parentKind, content string) ([]Element, error) {
	header := string(Design)
	if kind == Component {
		header = string(Component)
	}
	if parentKind == "use" {
		parsed, err := Parse(header + "\nuse _\n" + content + "\nend")
		if err != nil {
			return nil, err
		}
		if len(parsed.Screens) != 1 || len(parsed.Screens[0].Variants) > 0 || len(parsed.Screens[0].UI) != 1 || parsed.Screens[0].UI[0].Kind != "use" {
			return nil, errors.New("content must contain only fill lines")
		}
		fills := parsed.Screens[0].UI[0].Children
		if len(fills) == 0 {
			return nil, errors.New("content has no elements")
		}
		return fills, nil
	}
	if parentKind == "rich" {
		parsed, err := Parse(header + "\nrich\n" + content + "\nend")
		if err != nil {
			return nil, err
		}
		if len(parsed.Screens) != 1 || len(parsed.Screens[0].Variants) > 0 || len(parsed.Screens[0].UI) != 1 || parsed.Screens[0].UI[0].Kind != "rich" {
			return nil, errors.New("content must contain only span lines")
		}
		spans := parsed.Screens[0].UI[0].Children
		if len(spans) == 0 {
			return nil, errors.New("content has no elements")
		}
		return spans, nil
	}
	parsed, err := Parse(header + "\n" + content)
	if err != nil {
		return nil, err
	}
	if len(parsed.Screens) != 1 || len(parsed.Screens[0].Variants) > 0 {
		return nil, errors.New("content must contain only element lines")
	}
	if len(parsed.Screens[0].UI) == 0 {
		return nil, errors.New("content has no elements")
	}
	return parsed.Screens[0].UI, nil
}

func validateElementAttr(el Element, key, value string) (string, error) {
	spec, _ := Spec(el.Kind)
	switch {
	case el.Kind == "fill" && !slices.Contains(fillAttrs, key):
		return "", fmt.Errorf("fill takes no attribute %q; use %s, and shape what it holds", key, strings.Join(fillAttrs, ", "))
	case el.Kind == "use" && slices.Contains(useAttrs, key):
		if value != "" {
			if msg := checkUseAttr(key, value); msg != "" {
				return "", errors.New(msg)
			}
		}
	case el.Kind == "use" && !slices.Contains(commonAttrs, key):
		if value != "" {
			o, msg := parseOverride(key, value)
			if msg != "" {
				return "", errors.New(msg)
			}
			value = o.Value
		}
	case !slices.Contains(commonAttrs, key) && !slices.Contains(spec.Attrs, key):
		return "", fmt.Errorf("%s takes no attribute %q; use %s", el.Kind, key, strings.Join(slices.Concat(spec.Attrs, commonAttrs), ", "))
	}
	if value == "" {
		return "", nil
	}
	updated := el
	updated.Attrs = map[string]string{}
	for k, v := range el.Attrs {
		updated.Attrs[k] = v
	}
	updated.Attrs[key] = value
	if msg := checkElement(updated); msg != "" {
		return "", errors.New(msg)
	}
	if key == "mask" {
		if m, err := ParseMask(value); err == nil {
			value = m.String()
		}
	}
	if el.Kind == "model" && slices.Contains(modelAttrs, key) {
		value = canonicalModelAttr(key, value)
	}
	return value, nil
}

func checkPlacement(root []Element, at []int, els []Element, replacing bool) error {
	var parent *Element
	siblings := root
	if len(at) > 1 {
		p, ok := ElementAt(root, FormatPath(at[:len(at)-1]))
		if !ok {
			return fmt.Errorf("no element at %s", FormatPath(at[:len(at)-1]))
		}
		parent = &p
		siblings = p.Children
	}
	if replacing {
		idx := at[len(at)-1]
		siblings = slices.Concat(siblings[:idx], siblings[idx+1:])
	}
	return checkChildren(parent, siblings, els)
}

func checkChildren(parent *Element, existing, adding []Element) error {
	if parent != nil && parent.Kind == "use" {
		seen := make(map[string]bool, len(existing)+len(adding))
		for _, child := range existing {
			if child.Kind == "fill" {
				seen[child.Text] = true
			}
		}
		for _, el := range adding {
			if el.Kind != "fill" {
				return fmt.Errorf("a use holds only fill lines; got %s", el.Kind)
			}
			if seen[el.Text] {
				return fmt.Errorf("the use fills %s twice; put what it holds in one fill", slotName(el.Text))
			}
			seen[el.Text] = true
		}
		return nil
	}
	if parent != nil && parent.Kind == "rich" {
		for _, el := range adding {
			if el.Kind != "span" {
				return fmt.Errorf("a rich block holds only span lines; got %s", el.Kind)
			}
		}
		return nil
	}
	for _, el := range adding {
		if el.Kind == "fill" {
			return errors.New("fill is only allowed directly inside a use")
		}
		if el.Kind == "span" {
			return errors.New("span is only allowed directly inside a rich block")
		}
	}
	return nil
}

func insertAt(dst, els []Element, index *int) ([]Element, error) {
	if index == nil {
		return slices.Concat(dst, els), nil
	}
	idx := *index
	if idx < 0 || idx > len(dst) {
		return nil, fmt.Errorf("index %d out of range [0, %d]", idx, len(dst))
	}
	return slices.Concat(dst[:idx], els, dst[idx:]), nil
}

func setScreenAttr(kind Kind, s *Screen, key, value string) error {
	switch key {
	case "name":
		s.Name = strings.TrimSpace(value)
	case "key":
		if value != "" && !ValidKey(value) {
			return errors.New(keyHelp(value))
		}
		s.Key = value
	case "device":
		if value != "" && !slices.Contains(Devices, value) {
			return fmt.Errorf("unknown device %q; use one of %s", value, strings.Join(Devices, ", "))
		}
		s.Device = value
	case "width":
		switch {
		case value == "":
			s.Width = 0
			s.Fill = false
			s.Preview = 0
		case kind == Component && value == "fill":
			s.Fill = true
			s.Width = 0
		default:
			n, msg := parseScreenSize(kind, "width", value)
			if msg != "" {
				return errors.New(msg)
			}
			s.Width = n
			s.Fill = false
			s.Preview = 0
		}
	case "height":
		if value == "" {
			s.Height = 0
			return nil
		}
		n, msg := parseScreenSize(kind, "height", value)
		if msg != "" {
			return errors.New(msg)
		}
		s.Height = n
	case "class":
		if kind == Component {
			return errors.New("a component takes no class attribute")
		}
		s.Class = strings.TrimSpace(value)
	case "in":
		if kind == Component {
			return errors.New("a component takes no in attribute")
		}
		if value != "" {
			if _, err := ParseHost(value); err != nil {
				return err
			}
		}
		s.In = value
	case "mode":
		if value != "" {
			if msg := checkMode(value); msg != "" {
				return errors.New(msg)
			}
		}
		s.Mode = strings.Join(strings.Fields(value), " ")
	case "preview":
		if kind != Component {
			return errors.New("only a component takes preview")
		}
		if value == "" {
			s.Preview = 0
			return nil
		}
		if !s.Fill {
			return errors.New("preview= requires width=fill")
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > MaxSize {
			return fmt.Errorf("preview=%q is not a width; use whole points from 1 to %d", value, MaxSize)
		}
		s.Preview = n
	case "backdrop":
		if kind != Component {
			return errors.New("only a component takes backdrop")
		}
		s.Backdrop = strings.TrimSpace(value)
	default:
		return fmt.Errorf("unknown screen attribute %q; use name, key, device, width, height, class, in, mode, preview or backdrop", key)
	}
	return nil
}

// ApplyFlowPatch clones f and applies ops atomically to the selected flow.
// On any error, the original f is returned unchanged.
func ApplyFlowPatch(f File, flowID string, ops []FlowPatchOp) (File, error) {
	if f.Kind != Chart {
		return f, errors.New("cannot apply flow patch to a non-flow file")
	}
	if len(f.Flows) == 0 {
		return f, errors.New("file has no flows")
	}
	var idx int
	if flowID == "" {
		if len(f.Flows) > 1 {
			return f, fmt.Errorf("file has %d flows; specify flowID", len(f.Flows))
		}
		idx = 0
	} else {
		idx = slices.IndexFunc(f.Flows, func(fl Flow) bool { return fl.ID == flowID })
		if idx < 0 {
			return f, fmt.Errorf("no flow %q", flowID)
		}
	}
	next := f.Clone()
	fl := &next.Flows[idx]
	for i, op := range ops {
		if err := applyFlowOp(fl, op); err != nil {
			return f, fmt.Errorf("op %d (%s): %w", i, op.Op, err)
		}
	}
	return next, nil
}

func applyFlowOp(fl *Flow, op FlowPatchOp) error {
	switch op.Op {
	case "add_node":
		return fl.AddNode(Node{
			ID:     op.ID,
			Label:  op.Label,
			Note:   op.Note,
			Kind:   op.Kind,
			Status: op.Status,
		})
	case "update_node":
		var p NodePatch
		if op.Label != "" {
			label := op.Label
			p.Label = &label
		}
		if op.Note != "" {
			note := op.Note
			p.Note = &note
		}
		if op.Kind != "" {
			kind := op.Kind
			p.Kind = &kind
		}
		if op.Status != "" {
			status := op.Status
			p.Status = &status
		}
		p.Rename = op.Rename
		return fl.UpdateNode(op.ID, p)
	case "remove_node":
		return fl.RemoveNode(op.ID)
	case "add_edge":
		dashed := false
		if op.Dashed != nil {
			dashed = *op.Dashed
		}
		return fl.AddEdge(Edge{
			From:   op.From,
			To:     op.To,
			Label:  op.Label,
			Dashed: dashed,
		})
	case "remove_edge":
		return fl.RemoveEdge(op.From, op.To)
	case "set_direction":
		switch dir := Direction(op.Direction); dir {
		case Down, Right:
			fl.Direction = dir
			return nil
		default:
			return fmt.Errorf("unknown direction %q; use down or right", op.Direction)
		}
	default:
		return fmt.Errorf("unknown op %q", op.Op)
	}
}
