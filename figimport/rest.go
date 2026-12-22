package figimport

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

type restFilePayload struct {
	Name          string                      `json:"name"`
	Document      *restNode                   `json:"document"`
	Components    map[string]restComponentRef `json:"components"`
	ComponentSets map[string]restComponentRef `json:"componentSets"`
	Styles        map[string]restStyleRef     `json:"styles"`
}

type restComponentRef struct {
	Key            string `json:"key"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	ComponentSetID string `json:"componentSetId"`
}

type restStyleRef struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	StyleType string `json:"styleType"`
}

type restNode struct {
	ID                    string                   `json:"id"`
	Name                  string                   `json:"name"`
	Type                  string                   `json:"type"`
	Visible               *bool                    `json:"visible"`
	AbsoluteBoundingBox   *restRect                `json:"absoluteBoundingBox"`
	RelativeTransform     [][]float64              `json:"relativeTransform"`
	Rotation              *float64                 `json:"rotation"`
	Opacity               *float64                 `json:"opacity"`
	BlendMode             string                   `json:"blendMode"`
	ClipsContent          bool                     `json:"clipsContent"`
	LayoutMode            string                   `json:"layoutMode"`
	LayoutWrap            string                   `json:"layoutWrap"`
	ItemSpacing           float64                  `json:"itemSpacing"`
	CounterAxisSpacing    float64                  `json:"counterAxisSpacing"`
	PaddingTop            float64                  `json:"paddingTop"`
	PaddingRight          float64                  `json:"paddingRight"`
	PaddingBottom         float64                  `json:"paddingBottom"`
	PaddingLeft           float64                  `json:"paddingLeft"`
	PrimaryAxisAlignItems string                   `json:"primaryAxisAlignItems"`
	CounterAxisAlignItems string                   `json:"counterAxisAlignItems"`
	PrimaryAxisSizingMode string                   `json:"primaryAxisSizingMode"`
	CounterAxisSizingMode string                   `json:"counterAxisSizingMode"`
	LayoutSizingH         string                   `json:"layoutSizingHorizontal"`
	LayoutSizingV         string                   `json:"layoutSizingVertical"`
	LayoutAlign           string                   `json:"layoutAlign"`
	LayoutGrow            float64                  `json:"layoutGrow"`
	LayoutPositioning     string                   `json:"layoutPositioning"`
	CornerRadius          float64                  `json:"cornerRadius"`
	RectangleCornerRadii  []float64                `json:"rectangleCornerRadii"`
	Fills                 []restPaint              `json:"fills"`
	Strokes               []restPaint              `json:"strokes"`
	StrokeWeight          float64                  `json:"strokeWeight"`
	StrokeAlign           string                   `json:"strokeAlign"`
	StrokeDashes          []float64                `json:"strokeDashes"`
	Effects               []restEffect             `json:"effects"`
	Characters            string                   `json:"characters"`
	Style                 *restTypeStyle           `json:"style"`
	CharStyleOverrides    []int                    `json:"characterStyleOverrides"`
	StyleOverrideTable    map[string]restTypeStyle `json:"styleOverrideTable"`
	FillGeometry          []restPath               `json:"fillGeometry"`
	StrokeGeometry        []restPath               `json:"strokeGeometry"`
	ComponentID           string                   `json:"componentId"`
	ComponentProperties   map[string]restCompProp  `json:"componentProperties"`
	TransitionNodeID      string                   `json:"transitionNodeID"`
	TransitionDuration    *float64                 `json:"transitionDuration"`
	TransitionEasing      string                   `json:"transitionEasing"`
	Interactions          []restInteraction        `json:"interactions"`
	Children              []*restNode              `json:"children"`
}

type restRect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type restColor struct {
	R float64 `json:"r"`
	G float64 `json:"g"`
	B float64 `json:"b"`
	A *float64
}

func (c *restColor) UnmarshalJSON(data []byte) error {
	var raw struct {
		R float64  `json:"r"`
		G float64  `json:"g"`
		B float64  `json:"b"`
		A *float64 `json:"a"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	c.R, c.G, c.B, c.A = raw.R, raw.G, raw.B, raw.A
	return nil
}

func (c restColor) toIR() Color {
	a := 1.0
	if c.A != nil {
		a = *c.A
	}
	return Color{R: c.R, G: c.G, B: c.B, A: a}
}

type restPaint struct {
	Type                    string             `json:"type"`
	Visible                 *bool              `json:"visible"`
	Opacity                 *float64           `json:"opacity"`
	Color                   *restColor         `json:"color"`
	GradientHandlePositions []Point            `json:"gradientHandlePositions"`
	GradientStops           []restGradientStop `json:"gradientStops"`
	ImageRef                string             `json:"imageRef"`
	ScaleMode               string             `json:"scaleMode"`
	BlendMode               string             `json:"blendMode"`
}

type restGradientStop struct {
	Position float64   `json:"position"`
	Color    restColor `json:"color"`
}

type restEffect struct {
	Type    string     `json:"type"`
	Visible *bool      `json:"visible"`
	Color   *restColor `json:"color"`
	Offset  *Point     `json:"offset"`
	Radius  float64    `json:"radius"`
	Spread  float64    `json:"spread"`
}

type restTypeStyle struct {
	FontFamily          string      `json:"fontFamily"`
	FontStyle           string      `json:"fontStyle"`
	FontSize            float64     `json:"fontSize"`
	FontWeight          int         `json:"fontWeight"`
	LineHeightPx        float64     `json:"lineHeightPx"`
	LineHeightUnit      string      `json:"lineHeightUnit"`
	LetterSpacing       float64     `json:"letterSpacing"`
	TextAlignHorizontal string      `json:"textAlignHorizontal"`
	TextAlignVertical   string      `json:"textAlignVertical"`
	TextDecoration      string      `json:"textDecoration"`
	TextCase            string      `json:"textCase"`
	TextAutoResize      string      `json:"textAutoResize"`
	TextTruncation      string      `json:"textTruncation"`
	MaxLines            int         `json:"maxLines"`
	Fills               []restPaint `json:"fills"`
}

type restPath struct {
	Path        string `json:"path"`
	WindingRule string `json:"windingRule"`
}

type restCompProp struct {
	Type  string `json:"type"`
	Value any    `json:"value"`
}

type restInteraction struct {
	Trigger *restTrigger `json:"trigger"`
	Actions []restAction `json:"actions"`
}

type restTrigger struct {
	Type string `json:"type"`
}

type restAction struct {
	Type          string          `json:"type"`
	Navigation    string          `json:"navigation"`
	DestinationID string          `json:"destinationId"`
	Transition    *restTransition `json:"transition"`
}

type restTransition struct {
	Type     string      `json:"type"`
	Duration float64     `json:"duration"`
	Easing   *restEasing `json:"easing"`
}

type restEasing struct {
	Type                      string               `json:"type"`
	EasingFunctionCubicBezier *restCubicBezier     `json:"easingFunctionCubicBezier"`
	EasingFunctionSpring      *restSpringFunctions `json:"easingFunctionSpring"`
}

type restCubicBezier struct {
	X1 float64 `json:"x1"`
	Y1 float64 `json:"y1"`
	X2 float64 `json:"x2"`
	Y2 float64 `json:"y2"`
}

type restSpringFunctions struct {
	Mass      float64 `json:"mass"`
	Stiffness float64 `json:"stiffness"`
	Damping   float64 `json:"damping"`
}

type restVariablesPayload struct {
	Meta struct {
		VariableCollections map[string]restVarCollection `json:"variableCollections"`
		Variables           map[string]restVariable      `json:"variables"`
	} `json:"meta"`
	VariableCollections map[string]restVarCollection `json:"variableCollections"`
	Variables           map[string]restVariable      `json:"variables"`
}

type restVarCollection struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Modes         []restVarMode `json:"modes"`
	DefaultModeID string        `json:"defaultModeId"`
	VariableIDs   []string      `json:"variableIds"`
	Remote        bool          `json:"remote"`
	Hidden        bool          `json:"hiddenFromPublishing"`
}

type restVarMode struct {
	ModeID string `json:"modeId"`
	Name   string `json:"name"`
}

type restVariable struct {
	ID                   string                     `json:"id"`
	Name                 string                     `json:"name"`
	ResolvedType         string                     `json:"resolvedType"`
	VariableCollectionID string                     `json:"variableCollectionId"`
	ValuesByMode         map[string]json.RawMessage `json:"valuesByMode"`
	Description          string                     `json:"description"`
}

// ParseRESTJSON parses a Figma REST /v1/files/:key JSON document into a Document IR.
func ParseRESTJSON(data []byte) (*Document, error) {
	return ParseRESTJSONWithImages(data, nil)
}

// ParseRESTJSONWithImages parses a Figma REST /v1/files/:key JSON document and
// attaches an optional map of image assets keyed by imageRef.
func ParseRESTJSONWithImages(data []byte, images map[string]ImageAsset) (*Document, error) {
	var payload restFilePayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("parse figma REST JSON: %w", err)
	}
	if payload.Document == nil {
		return nil, fmt.Errorf("figma REST JSON missing document field")
	}
	doc := &Document{
		Name:          payload.Name,
		Format:        "rest",
		Components:    map[string]*Node{},
		ComponentSets: map[string]*Node{},
		Styles:        map[string]Style{},
		Images:        map[string]ImageAsset{},
	}
	for k, v := range images {
		doc.Images[k] = v
	}
	for id, st := range payload.Styles {
		doc.Styles[id] = Style{ID: id, Name: st.Name}
	}
	for _, child := range payload.Document.Children {
		page := convertRESTNode(child, nil, "", doc, payload.Components, payload.ComponentSets)
		doc.Pages = append(doc.Pages, page)
	}
	return doc, nil
}

// AttachVariablesJSON parses a Figma REST /v1/files/:key/variables/local JSON
// response (or an equivalent {variableCollections, variables} object) onto doc.
func AttachVariablesJSON(doc *Document, data []byte) error {
	if doc == nil {
		return fmt.Errorf("document is nil")
	}
	var payload restVariablesPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("parse figma variables JSON: %w", err)
	}
	cols := payload.Meta.VariableCollections
	vars := payload.Meta.Variables
	if len(cols) == 0 {
		cols = payload.VariableCollections
	}
	if len(vars) == 0 {
		vars = payload.Variables
	}
	for id, rc := range cols {
		colID := rc.ID
		if colID == "" {
			colID = id
		}
		col := VariableCollection{
			ID:            colID,
			Name:          rc.Name,
			DefaultModeID: rc.DefaultModeID,
		}
		for _, m := range rc.Modes {
			col.Modes = append(col.Modes, VariableMode{ID: m.ModeID, Name: m.Name})
		}
		if col.DefaultModeID == "" && len(col.Modes) > 0 {
			col.DefaultModeID = col.Modes[0].ID
		}
		seenVar := map[string]bool{}
		addVar := func(vid string, rv restVariable) {
			if seenVar[vid] {
				return
			}
			seenVar[vid] = true
			v := Variable{
				ID:           vid,
				Name:         rv.Name,
				Type:         strings.ToUpper(rv.ResolvedType),
				Description:  rv.Description,
				ValuesByMode: map[string]VariableValue{},
			}
			for modeID, raw := range rv.ValuesByMode {
				v.ValuesByMode[modeID] = decodeRESTVarValue(v.Type, raw)
			}
			col.Variables = append(col.Variables, v)
		}
		for _, vid := range rc.VariableIDs {
			if rv, ok := vars[vid]; ok {
				addVar(vid, rv)
			}
		}
		for vid, rv := range vars {
			if rv.VariableCollectionID == colID {
				addVar(vid, rv)
			}
		}
		doc.VariableCollections = append(doc.VariableCollections, col)
	}
	return nil
}

func decodeRESTVarValue(varType string, raw json.RawMessage) VariableValue {
	var alias struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	if json.Unmarshal(raw, &alias) == nil && strings.ToUpper(alias.Type) == "VARIABLE_ALIAS" && alias.ID != "" {
		return VariableValue{AliasID: alias.ID}
	}
	switch varType {
	case "COLOR":
		var c restColor
		if json.Unmarshal(raw, &c) == nil {
			ir := c.toIR()
			return VariableValue{Color: &ir}
		}
	case "FLOAT":
		var f float64
		if json.Unmarshal(raw, &f) == nil {
			return VariableValue{Number: &f}
		}
	case "STRING":
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return VariableValue{String: &s}
		}
	case "BOOLEAN":
		var b bool
		if json.Unmarshal(raw, &b) == nil {
			return VariableValue{Bool: &b}
		}
	}
	return VariableValue{}
}

func convertRESTNode(
	rn *restNode,
	parentBox *restRect,
	parentID string,
	doc *Document,
	compRefs map[string]restComponentRef,
	setRefs map[string]restComponentRef,
) *Node {
	visible := true
	if rn.Visible != nil {
		visible = *rn.Visible
	}
	opacity := 1.0
	if rn.Opacity != nil {
		opacity = *rn.Opacity
	}
	n := &Node{
		ID:                rn.ID,
		Name:              rn.Name,
		Type:              strings.ToUpper(rn.Type),
		Visible:           visible,
		ParentID:          parentID,
		Opacity:           opacity,
		BlendMode:         strings.ToUpper(rn.BlendMode),
		ClipsContent:      rn.ClipsContent,
		LayoutMode:        strings.ToUpper(rn.LayoutMode),
		LayoutWrap:        strings.ToUpper(rn.LayoutWrap),
		ItemSpacing:       rn.ItemSpacing,
		CounterSpacing:    rn.CounterAxisSpacing,
		PaddingTop:        rn.PaddingTop,
		PaddingRight:      rn.PaddingRight,
		PaddingBottom:     rn.PaddingBottom,
		PaddingLeft:       rn.PaddingLeft,
		PrimaryAxisAlign:  strings.ToUpper(rn.PrimaryAxisAlignItems),
		CounterAxisAlign:  strings.ToUpper(rn.CounterAxisAlignItems),
		SizingHorizontal:  strings.ToUpper(rn.LayoutSizingH),
		SizingVertical:    strings.ToUpper(rn.LayoutSizingV),
		LayoutPositioning: strings.ToUpper(rn.LayoutPositioning),
		CornerRadius:      rn.CornerRadius,
		StrokeWeight:      rn.StrokeWeight,
		StrokeAlign:       strings.ToUpper(rn.StrokeAlign),
		StrokeDashes:      append([]float64(nil), rn.StrokeDashes...),
		ComponentID:       rn.ComponentID,
	}
	if n.LayoutMode == "" {
		n.LayoutMode = "NONE"
	}
	if n.LayoutWrap == "" {
		n.LayoutWrap = "NO_WRAP"
	}
	if n.LayoutPositioning == "" {
		n.LayoutPositioning = "AUTO"
	}
	if n.SizingHorizontal == "" && rn.LayoutMode != "" {
		if n.LayoutMode == "HORIZONTAL" && rn.PrimaryAxisSizingMode == "AUTO" {
			n.SizingHorizontal = "HUG"
		} else if n.LayoutMode == "VERTICAL" && rn.CounterAxisSizingMode == "AUTO" {
			n.SizingHorizontal = "HUG"
		}
	}
	if n.SizingVertical == "" && rn.LayoutMode != "" {
		if n.LayoutMode == "VERTICAL" && rn.PrimaryAxisSizingMode == "AUTO" {
			n.SizingVertical = "HUG"
		} else if n.LayoutMode == "HORIZONTAL" && rn.CounterAxisSizingMode == "AUTO" {
			n.SizingVertical = "HUG"
		}
	}
	if rn.LayoutGrow > 0 {
		if n.SizingHorizontal == "" {
			n.SizingHorizontal = "FILL_MAIN"
		}
	}
	if strings.ToUpper(rn.LayoutAlign) == "STRETCH" {
		if n.SizingVertical == "" {
			n.SizingVertical = "FILL_CROSS"
		}
	}
	if rn.AbsoluteBoundingBox != nil {
		n.Width = rn.AbsoluteBoundingBox.Width
		n.Height = rn.AbsoluteBoundingBox.Height
		if parentBox != nil {
			n.X = rn.AbsoluteBoundingBox.X - parentBox.X
			n.Y = rn.AbsoluteBoundingBox.Y - parentBox.Y
		} else {
			n.X = rn.AbsoluteBoundingBox.X
			n.Y = rn.AbsoluteBoundingBox.Y
		}
	}
	if len(rn.RelativeTransform) >= 2 && len(rn.RelativeTransform[0]) >= 1 && len(rn.RelativeTransform[1]) >= 1 {
		m00 := rn.RelativeTransform[0][0]
		m10 := rn.RelativeTransform[1][0]
		if m00 != 0 || m10 != 0 {
			n.Rotation = math.Atan2(-m10, m00) * 180 / math.Pi
		}
	} else if rn.Rotation != nil {
		n.Rotation = *rn.Rotation * 180 / math.Pi
	}
	if len(rn.RectangleCornerRadii) == 4 {
		n.CornerRadii = [4]float64{
			rn.RectangleCornerRadii[0],
			rn.RectangleCornerRadii[1],
			rn.RectangleCornerRadii[2],
			rn.RectangleCornerRadii[3],
		}
		if n.CornerRadii[0] != n.CornerRadii[1] || n.CornerRadii[1] != n.CornerRadii[2] || n.CornerRadii[2] != n.CornerRadii[3] {
			n.HasMixedCorners = true
		}
	}
	for _, p := range rn.Fills {
		n.Fills = append(n.Fills, restPaintToIR(p))
	}
	for _, p := range rn.Strokes {
		n.Strokes = append(n.Strokes, Stroke{
			Fill:   restPaintToIR(p),
			Weight: n.StrokeWeight,
			Align:  n.StrokeAlign,
			Dashes: n.StrokeDashes,
		})
	}
	for _, ef := range rn.Effects {
		n.Effects = append(n.Effects, restEffectToIR(ef))
	}
	if n.Type == "TEXT" {
		n.Text = rn.Characters
		if rn.Style != nil {
			n.TextStyle = restStyleToIR(*rn.Style)
			n.TextAutoResize = strings.ToUpper(rn.Style.TextAutoResize)
			n.TextTruncation = strings.ToUpper(rn.Style.TextTruncation)
			n.MaxLines = rn.Style.MaxLines
		}
		if len(n.Fills) > 0 && n.Fills[0].Visible && n.Fills[0].Type == "SOLID" {
			c := n.Fills[0].Color
			c.A = n.Fills[0].EffectiveAlpha()
			n.TextStyle.FillColor = &c
		}
		n.TextRuns = decodeRESTTextRuns(rn.Characters, rn.CharStyleOverrides, rn.StyleOverrideTable)
	}
	for _, g := range rn.FillGeometry {
		if g.Path == "" {
			continue
		}
		var fill *Fill
		if len(n.Fills) > 0 {
			f := n.Fills[0]
			fill = &f
		}
		n.SVGPaths = append(n.SVGPaths, SVGPath{
			D:           g.Path,
			WindingRule: strings.ToUpper(g.WindingRule),
			Fill:        fill,
		})
	}
	for _, g := range rn.StrokeGeometry {
		if g.Path == "" {
			continue
		}
		var fill *Fill
		if len(n.Strokes) > 0 {
			f := n.Strokes[0].Fill
			fill = &f
		}
		n.SVGPaths = append(n.SVGPaths, SVGPath{
			D:           g.Path,
			WindingRule: strings.ToUpper(g.WindingRule),
			Fill:        fill,
		})
	}

	if ref, ok := compRefs[n.ID]; ok {
		n.Key = ref.Key
		n.ComponentSetID = ref.ComponentSetID
	} else if ref, ok := setRefs[n.ID]; ok {
		n.Key = ref.Key
	}
	if len(rn.ComponentProperties) > 0 {
		n.VariantProps = map[string]string{}
		for k, prop := range rn.ComponentProperties {
			if prop.Value != nil {
				n.VariantProps[k] = fmt.Sprint(prop.Value)
			}
		}
	}

	if len(rn.Interactions) > 0 {
		for _, ix := range rn.Interactions {
			trigger := ""
			if ix.Trigger != nil {
				trigger = strings.ToUpper(ix.Trigger.Type)
			}
			for _, a := range ix.Actions {
				rx := Reaction{
					Trigger:       trigger,
					Action:        strings.ToUpper(a.Navigation),
					DestinationID: a.DestinationID,
				}
				if rx.Action == "" {
					rx.Action = strings.ToUpper(a.Type)
				}
				if a.Transition != nil {
					tr := &Transition{
						Type:     strings.ToUpper(a.Transition.Type),
						Duration: a.Transition.Duration,
					}
					if a.Transition.Easing != nil {
						tr.Easing = strings.ToUpper(a.Transition.Easing.Type)
						if cb := a.Transition.Easing.EasingFunctionCubicBezier; cb != nil {
							tr.Bezier = &[4]float64{cb.X1, cb.Y1, cb.X2, cb.Y2}
						}
						if sp := a.Transition.Easing.EasingFunctionSpring; sp != nil {
							tr.Spring = &SpringParams{
								Mass:      sp.Mass,
								Stiffness: sp.Stiffness,
								Damping:   sp.Damping,
							}
						}
					}
					rx.Transition = tr
				}
				n.Reactions = append(n.Reactions, rx)
			}
		}
	} else if rn.TransitionNodeID != "" {
		var tr *Transition
		if rn.TransitionDuration != nil || rn.TransitionEasing != "" {
			dur := 0.0
			if rn.TransitionDuration != nil {
				dur = *rn.TransitionDuration
			}
			tr = &Transition{Duration: dur, Easing: strings.ToUpper(rn.TransitionEasing)}
		}
		n.Reactions = append(n.Reactions, Reaction{
			Trigger:       "ON_CLICK",
			Action:        "NAVIGATE",
			DestinationID: rn.TransitionNodeID,
			Transition:    tr,
		})
	}

	if n.Type == "COMPONENT" {
		doc.Components[n.ID] = n
		if n.Key != "" {
			doc.Components[n.Key] = n
		}
	} else if n.Type == "COMPONENT_SET" {
		doc.ComponentSets[n.ID] = n
		if n.Key != "" {
			doc.ComponentSets[n.Key] = n
		}
	}

	for _, child := range rn.Children {
		cn := convertRESTNode(child, rn.AbsoluteBoundingBox, n.ID, doc, compRefs, setRefs)
		if n.Type == "COMPONENT_SET" && cn.Type == "COMPONENT" && cn.ComponentSetID == "" {
			cn.ComponentSetID = n.ID
		}
		n.Children = append(n.Children, cn)
	}
	return n
}

func restPaintToIR(p restPaint) Fill {
	visible := true
	if p.Visible != nil {
		visible = *p.Visible
	}
	opacity := 1.0
	if p.Opacity != nil {
		opacity = *p.Opacity
	}
	f := Fill{
		Type:            strings.ToUpper(p.Type),
		Visible:         visible,
		Opacity:         opacity,
		GradientHandles: append([]Point(nil), p.GradientHandlePositions...),
		ImageRef:        p.ImageRef,
		ScaleMode:       strings.ToUpper(p.ScaleMode),
		BlendMode:       strings.ToUpper(p.BlendMode),
	}
	if p.Color != nil {
		f.Color = p.Color.toIR()
	} else {
		f.Color = Color{A: 1}
	}
	for _, st := range p.GradientStops {
		f.GradientStops = append(f.GradientStops, GradientStop{
			Position: st.Position,
			Color:    st.Color.toIR(),
		})
	}
	return f
}

func restEffectToIR(ef restEffect) Effect {
	visible := true
	if ef.Visible != nil {
		visible = *ef.Visible
	}
	out := Effect{
		Type:    strings.ToUpper(ef.Type),
		Visible: visible,
		Radius:  ef.Radius,
		Spread:  ef.Spread,
	}
	if ef.Color != nil {
		out.Color = ef.Color.toIR()
	}
	if ef.Offset != nil {
		out.Offset = *ef.Offset
	}
	return out
}

func restStyleToIR(rs restTypeStyle) Style {
	st := Style{
		FontFamily:     rs.FontFamily,
		FontStyle:      rs.FontStyle,
		FontSize:       rs.FontSize,
		FontWeight:     rs.FontWeight,
		LineHeightPx:   rs.LineHeightPx,
		LineHeightUnit: strings.ToUpper(rs.LineHeightUnit),
		LetterSpacing:  rs.LetterSpacing,
		TextAlignH:     strings.ToUpper(rs.TextAlignHorizontal),
		TextAlignV:     strings.ToUpper(rs.TextAlignVertical),
		TextDecoration: strings.ToUpper(rs.TextDecoration),
		TextCase:       strings.ToUpper(rs.TextCase),
	}
	if st.FontWeight == 0 && st.FontStyle != "" {
		st.FontWeight = inferFontWeight(st.FontStyle)
	}
	for _, p := range rs.Fills {
		fp := restPaintToIR(p)
		if fp.Visible && fp.Type == "SOLID" {
			c := fp.Color
			c.A = fp.EffectiveAlpha()
			st.FillColor = &c
			break
		}
	}
	return st
}

func decodeRESTTextRuns(chars string, overrides []int, table map[string]restTypeStyle) []TextRun {
	if chars == "" || len(overrides) == 0 || len(table) == 0 {
		return nil
	}
	runes := []rune(chars)
	limit := min(len(runes), len(overrides))
	var runs []TextRun
	start := 0
	cur := overrides[0]
	for i := 1; i <= len(runes); i++ {
		next := 0
		if i < limit {
			next = overrides[i]
		}
		if i == len(runes) || next != cur {
			key := fmt.Sprintf("%d", cur)
			rs, has := table[key]
			runs = append(runs, TextRun{
				Text:     string(runes[start:i]),
				Style:    restStyleToIR(rs),
				HasStyle: cur != 0 && has,
			})
			start = i
			cur = next
		}
	}
	if len(runs) <= 1 && (len(runs) == 0 || !runs[0].HasStyle) {
		return nil
	}
	return runs
}
