package figimport

import (
	"fmt"
	"math"
	"strings"
)

// Document is the normalized intermediate representation produced by both the
// offline .fig Kiwi decoder and the Figma REST JSON reader.
type Document struct {
	Name                string
	Format              string // "fig" or "rest"
	Prelude             string // e.g. "fig-kiwi", "fig-jam.", "fig-deck"
	Version             uint32
	Pages               []*Node
	Components          map[string]*Node
	ComponentSets       map[string]*Node
	Styles              map[string]Style
	VariableCollections []VariableCollection
	Images              map[string]ImageAsset
	Warnings            []Warning
	ZstdUsed            bool
}

// Node represents one Figma scene node in document coordinates relative to its parent.
type Node struct {
	ID                string
	Key               string
	Name              string
	Type              string
	Visible           bool
	ParentID          string
	X                 float64
	Y                 float64
	Width             float64
	Height            float64
	Rotation          float64 // degrees
	Opacity           float64
	BlendMode         string
	ClipsContent      bool
	LayoutMode        string // "NONE", "HORIZONTAL", "VERTICAL"
	LayoutWrap        string // "NO_WRAP", "WRAP"
	ItemSpacing       float64
	CounterSpacing    float64
	PaddingTop        float64
	PaddingRight      float64
	PaddingBottom     float64
	PaddingLeft       float64
	PrimaryAxisAlign  string // "MIN", "CENTER", "MAX", "SPACE_BETWEEN"
	CounterAxisAlign  string // "MIN", "CENTER", "MAX", "BASELINE"
	SizingHorizontal  string // "FIXED", "HUG", "FILL"
	SizingVertical    string // "FIXED", "HUG", "FILL"
	LayoutPositioning string // "AUTO", "ABSOLUTE"
	CornerRadius      float64
	CornerRadii       [4]float64 // top-left, top-right, bottom-right, bottom-left
	HasMixedCorners   bool
	Fills             []Fill
	Strokes           []Stroke
	StrokeWeight      float64
	StrokeAlign       string
	StrokeDashes      []float64
	Effects           []Effect
	Text              string
	TextStyle         Style
	TextRuns          []TextRun
	TextAutoResize    string
	TextTruncation    string
	MaxLines          int
	SVGPaths          []SVGPath
	ComponentID       string
	ComponentKey      string
	ComponentSetID    string
	VariantProps      map[string]string
	Overrides         []NodeOverride
	Reactions         []Reaction
	Children          []*Node
	BoundVars         map[string]string
}

// Color stores straight RGBA channels in [0, 1].
type Color struct {
	R, G, B, A float64
}

// Hex returns #rrggbb when A >= 0.999 or #rrggbbaa otherwise.
func (c Color) Hex() string {
	r := clampByte(c.R)
	g := clampByte(c.G)
	b := clampByte(c.B)
	a := clampByte(c.A)
	if a >= 255 {
		return fmt.Sprintf("#%02x%02x%02x", r, g, b)
	}
	return fmt.Sprintf("#%02x%02x%02x%02x", r, g, b, a)
}

// HexRGB returns #rrggbb ignoring alpha.
func (c Color) HexRGB() string {
	return fmt.Sprintf("#%02x%02x%02x", clampByte(c.R), clampByte(c.G), clampByte(c.B))
}

// RGBACSS returns a space-free rgba(r,g,b,a) string suitable for Tailwind arbitrary values.
func (c Color) RGBACSS() string {
	r := clampByte(c.R)
	g := clampByte(c.G)
	b := clampByte(c.B)
	a := clamp01(c.A)
	return fmt.Sprintf("rgba(%d,%d,%d,%s)", r, g, b, trimFloat(a, 3))
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampByte(v float64) int {
	return int(math.Round(clamp01(v) * 255))
}

func trimFloat(v float64, decimals int) string {
	scale := math.Pow10(decimals)
	rounded := math.Round(v*scale) / scale
	s := fmt.Sprintf("%.*f", decimals, rounded)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

// Point represents a 2D coordinate.
type Point struct {
	X, Y float64
}

// GradientStop defines one color stop along a gradient.
type GradientStop struct {
	Position float64
	Color    Color
}

// Fill describes one Figma paint layer.
type Fill struct {
	Type            string // "SOLID", "GRADIENT_LINEAR", "GRADIENT_RADIAL", "GRADIENT_ANGULAR", "GRADIENT_DIAMOND", "IMAGE", "VIDEO", ...
	Visible         bool
	Opacity         float64
	Color           Color
	GradientStops   []GradientStop
	GradientHandles []Point
	ImageRef        string
	ScaleMode       string
	BlendMode       string
}

// EffectiveAlpha multiplies paint opacity by the solid color alpha.
func (f Fill) EffectiveAlpha() float64 {
	op := f.Opacity
	if op <= 0 {
		return 0
	}
	return clamp01(f.Color.A * op)
}

// Stroke describes one Figma stroke paint and geometry parameters.
type Stroke struct {
	Fill
	Weight float64
	Align  string
	Dashes []float64
}

// Effect describes a Figma shadow or blur effect.
type Effect struct {
	Type    string // "DROP_SHADOW", "INNER_SHADOW", "LAYER_BLUR", "BACKGROUND_BLUR", ...
	Visible bool
	Color   Color
	Offset  Point
	Radius  float64
	Spread  float64
}

// Style stores typography and optional fill overrides shared by styles and text runs.
type Style struct {
	ID             string
	Name           string
	FontFamily     string
	FontStyle      string
	FontSize       float64
	FontWeight     int
	LineHeightPx   float64
	LineHeightUnit string
	LetterSpacing  float64
	TextAlignH     string // "LEFT", "CENTER", "RIGHT", "JUSTIFIED"
	TextAlignV     string // "TOP", "CENTER", "BOTTOM"
	TextDecoration string // "NONE", "UNDERLINE", "STRIKETHROUGH"
	TextCase       string // "ORIGINAL", "UPPER", "LOWER", "TITLE"
	FillColor      *Color
}

// TextRun is a contiguous slice of a text node with a uniform style override.
type TextRun struct {
	Text     string
	Style    Style
	HasStyle bool
}

// SVGPath stores one decoded vector path with optional local fill/stroke.
type SVGPath struct {
	D           string
	WindingRule string // "NONZERO" or "EVENODD"
	Fill        *Fill
	Stroke      *Stroke
}

// NodeOverride stores instance override payloads discovered on a Figma instance.
type NodeOverride struct {
	ID      string
	Text    string
	HasText bool
	Visible *bool
	Fill    *Fill
}

// VariableCollection represents a Figma variable collection and its modes.
type VariableCollection struct {
	ID            string
	Name          string
	Modes         []VariableMode
	DefaultModeID string
	Variables     []Variable
}

// VariableMode represents one mode within a variable collection.
type VariableMode struct {
	ID   string
	Name string
}

// Variable represents one Figma design variable.
type Variable struct {
	ID           string
	Name         string
	Type         string // "COLOR", "FLOAT", "STRING", "BOOLEAN"
	ValuesByMode map[string]VariableValue
	Description  string
}

// VariableValue holds a resolved value or variable alias for a single mode.
type VariableValue struct {
	Color   *Color
	Number  *float64
	String  *string
	Bool    *bool
	AliasID string
}

// Reaction maps a Figma prototype trigger to an action and optional transition.
type Reaction struct {
	Trigger       string // "ON_CLICK", "ON_HOVER", ...
	Action        string // "NAVIGATE", "BACK", "CLOSE", "OVERLAY", "SWAP", "URL", "CHANGE_TO"
	DestinationID string
	Transition    *Transition
}

// Transition stores timing or spring physics attached to a prototype reaction.
type Transition struct {
	Type     string
	Duration float64 // seconds
	Easing   string
	Bezier   *[4]float64
	Spring   *SpringParams
}

// SpringParams stores Figma spring physics parameters.
type SpringParams struct {
	Mass      float64
	Stiffness float64
	Damping   float64
}

// ImageAsset stores raw embedded image bytes keyed by image reference or hash.
type ImageAsset struct {
	Ref  string
	Ext  string // ".png", ".jpg", ".gif", ".webp", ".svg"
	Data []byte
}

// Warning reports an unsupported feature, fallback, or non-fatal import issue.
type Warning struct {
	Code     string
	NodeID   string
	NodeName string
	Message  string
}

func (w Warning) String() string {
	if w.NodeName != "" {
		return fmt.Sprintf("[%s] %s (%s): %s", w.Code, w.NodeName, w.NodeID, w.Message)
	}
	return fmt.Sprintf("[%s] %s", w.Code, w.Message)
}

// ImportOptions configures offline .fig decoding and Scenra conversion.
type ImportOptions struct {
	// ZstdDecompress decompresses Zstd-framed message chunks when non-nil.
	// If nil, DefaultZstdDecompress is checked, then the zstd CLI if installed.
	ZstdDecompress func(src []byte) ([]byte, error)
	// ExtractVectorAssets writes vector nodes as assets/icons/*.svg and emits
	// image elements referencing them instead of inline svg elements.
	ExtractVectorAssets bool
	// DefaultDevice overrides automatic device inference ("phone", "tablet", "desktop").
	DefaultDevice string
}

// ImportReport summarizes what was imported and any warnings emitted.
type ImportReport struct {
	Pages               int
	Screens             int
	Components          int
	Instances           int
	TextNodes           int
	RichTextNodes       int
	VectorNodes         int
	Images              int
	Variables           int
	VariableCollections int
	Interactions        int
	MotionPresets       int
	SkippedNodes        int
	ZstdUsed            bool
	Warnings            []Warning
}

// OutputProject holds generated project files keyed by slash-separated relative path.
type OutputProject struct {
	Files map[string][]byte
}
