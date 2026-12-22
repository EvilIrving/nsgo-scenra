package flowfile

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// MotionFile is a project's motion specification, at its top: springs,
// decays, rubber bands, timings, gesture rules and state machines shared
// across designs and exported to NSGo, SwiftUI, Compose and CSS.
const MotionFile = "motion.yaml"

const (
	defaultDecayDeceleration     = 0.998
	defaultRubberBandCoefficient = 0.55
	defaultRubberBandRange       = 200.0
	defaultRubberBandVelocity    = 0.2
)

// SpringSpec defines a damped harmonic spring.
type SpringSpec struct {
	Stiffness float64 `yaml:"stiffness,omitempty" json:"stiffness,omitempty"`
	Damping   float64 `yaml:"damping,omitempty" json:"damping,omitempty"`
	Mass      float64 `yaml:"mass,omitempty" json:"mass,omitempty"`
	Ratio     float64 `yaml:"ratio,omitempty" json:"ratio,omitempty"`
	Response  float64 `yaml:"response,omitempty" json:"response,omitempty"`
}

// Resolved returns stiffness, damping, mass and damping ratio with derived
// defaults filled in. Mass defaults to 1 when 0.
func (s SpringSpec) Resolved() (stiffness, damping, mass, ratio float64) {
	stiffness = s.Stiffness
	damping = s.Damping
	mass = s.Mass
	ratio = s.Ratio
	if mass == 0 {
		mass = 1
	}
	if stiffness == 0 && s.Response > 0 && mass > 0 {
		omega := 2 * math.Pi / s.Response
		stiffness = mass * omega * omega
	}
	if stiffness > 0 && mass > 0 {
		critical := 2 * math.Sqrt(stiffness*mass)
		if damping == 0 && ratio > 0 {
			damping = ratio * critical
		} else if ratio == 0 && damping > 0 {
			ratio = damping / critical
		}
	}
	return stiffness, damping, mass, ratio
}

// SwiftUI converts s into SwiftUI's (response, dampingFraction) parameters.
func (s SpringSpec) SwiftUI() (response, dampingFraction float64) {
	stiffness, _, mass, ratio := s.Resolved()
	if stiffness > 0 && mass > 0 {
		response = 2 * math.Pi * math.Sqrt(mass/stiffness)
	} else {
		response = s.Response
	}
	return response, ratio
}

// Compose converts s into Jetpack Compose's (dampingRatio, stiffness) parameters.
func (s SpringSpec) Compose() (dampingRatio, stiffness float64) {
	stiffness, _, _, ratio := s.Resolved()
	return ratio, stiffness
}

// DecaySpec defines exponential deceleration physics for scrolling and flings.
type DecaySpec struct {
	Deceleration float64  `yaml:"deceleration,omitempty" json:"deceleration,omitempty"`
	Clamp        bool     `yaml:"clamp,omitempty" json:"clamp,omitempty"`
	Min          *float64 `yaml:"min,omitempty" json:"min,omitempty"`
	Max          *float64 `yaml:"max,omitempty" json:"max,omitempty"`
	Bounce       float64  `yaml:"bounce,omitempty" json:"bounce,omitempty"`
}

// Resolved returns the effective deceleration rate, defaulting to 0.998 when 0.
func (d DecaySpec) Resolved() float64 {
	if d.Deceleration == 0 {
		return defaultDecayDeceleration
	}
	return d.Deceleration
}

// RubberBandSpec defines overscroll resistance parameters.
type RubberBandSpec struct {
	Coefficient   float64 `yaml:"coefficient,omitempty" json:"coefficient,omitempty"`
	Range         float64 `yaml:"range,omitempty" json:"range,omitempty"`
	VelocityScale float64 `yaml:"velocityScale,omitempty" json:"velocityScale,omitempty"`
}

// Resolved returns coefficient, range and velocityScale with defaults applied
// when unset (0).
func (r RubberBandSpec) Resolved() (coefficient, rangeVal, velocityScale float64) {
	coefficient = r.Coefficient
	if coefficient == 0 {
		coefficient = defaultRubberBandCoefficient
	}
	rangeVal = r.Range
	if rangeVal == 0 {
		rangeVal = defaultRubberBandRange
	}
	velocityScale = r.VelocityScale
	if velocityScale == 0 {
		velocityScale = defaultRubberBandVelocity
	}
	return coefficient, rangeVal, velocityScale
}

// TimingSpec defines duration-based easing parameters.
type TimingSpec struct {
	DurationMs float64    `yaml:"durationMs,omitempty" json:"durationMs,omitempty"`
	DelayMs    float64    `yaml:"delayMs,omitempty" json:"delayMs,omitempty"`
	Bezier     [4]float64 `yaml:"bezier,omitempty" json:"bezier,omitempty"`
	StaggerMs  float64    `yaml:"staggerMs,omitempty" json:"staggerMs,omitempty"`
}

// GestureSpec defines recognizer thresholds, axis locking and arbitration rules.
type GestureSpec struct {
	TouchSlop          float64            `yaml:"touchSlop,omitempty" json:"touchSlop,omitempty"`
	VelocityWindowMs   float64            `yaml:"velocityWindowMs,omitempty" json:"velocityWindowMs,omitempty"`
	FlingMinVelocity   float64            `yaml:"flingMinVelocity,omitempty" json:"flingMinVelocity,omitempty"`
	FlingVelocityClamp float64            `yaml:"flingVelocityClamp,omitempty" json:"flingVelocityClamp,omitempty"`
	SwipeVelocity      float64            `yaml:"swipeVelocity,omitempty" json:"swipeVelocity,omitempty"`
	SwipeThreshold     float64            `yaml:"swipeThreshold,omitempty" json:"swipeThreshold,omitempty"`
	HoldMs             float64            `yaml:"holdMs,omitempty" json:"holdMs,omitempty"`
	DoubleTouchMs      float64            `yaml:"doubleTouchMs,omitempty" json:"doubleTouchMs,omitempty"`
	AxisLock           string             `yaml:"axisLock,omitempty" json:"axisLock,omitempty"`
	CancelSpan         string             `yaml:"cancelSpan,omitempty" json:"cancelSpan,omitempty"`
	LockSpan           string             `yaml:"lockSpan,omitempty" json:"lockSpan,omitempty"`
	Arbitration        string             `yaml:"arbitration,omitempty" json:"arbitration,omitempty"`
	Thresholds         map[string]float64 `yaml:"thresholds,omitempty" json:"thresholds,omitempty"`
}

// TransitionSpec defines one edge of an interaction state machine.
type TransitionSpec struct {
	From          string `yaml:"from" json:"from"`
	Event         string `yaml:"event" json:"event"`
	To            string `yaml:"to" json:"to"`
	Physics       string `yaml:"physics,omitempty" json:"physics,omitempty"`
	ReducedMotion string `yaml:"reducedMotion,omitempty" json:"reducedMotion,omitempty"`
}

// StateMachineSpec defines states and transitions for an interactive element.
type StateMachineSpec struct {
	Initial     string           `yaml:"initial,omitempty" json:"initial,omitempty"`
	States      []string         `yaml:"states,omitempty" json:"states,omitempty"`
	Transitions []TransitionSpec `yaml:"transitions,omitempty" json:"transitions,omitempty"`
}

// Motion holds a project's motion tokens, physics presets, gesture rules and
// interaction state machines.
type Motion struct {
	Version       int                         `yaml:"version,omitempty" json:"version,omitempty"`
	ReducedMotion string                      `yaml:"reducedMotion,omitempty" json:"reducedMotion,omitempty"`
	Springs       map[string]SpringSpec       `yaml:"springs,omitempty" json:"springs,omitempty"`
	Decays        map[string]DecaySpec        `yaml:"decays,omitempty" json:"decays,omitempty"`
	RubberBands   map[string]RubberBandSpec   `yaml:"rubberBands,omitempty" json:"rubberBands,omitempty"`
	Timings       map[string]TimingSpec       `yaml:"timings,omitempty" json:"timings,omitempty"`
	Gestures      map[string]GestureSpec      `yaml:"gestures,omitempty" json:"gestures,omitempty"`
	Machines      map[string]StateMachineSpec `yaml:"machines,omitempty" json:"machines,omitempty"`
}

// DefaultMotionPresets returns the GestureGuide physics presets.
func DefaultMotionPresets() *Motion {
	return &Motion{
		Version:       1,
		ReducedMotion: "crossfade",
		Springs: map[string]SpringSpec{
			"snap":    {Stiffness: 200, Mass: 1, Ratio: 1},
			"reveal":  {Stiffness: 110, Mass: 1, Ratio: 1},
			"bounce":  {Stiffness: 80, Damping: 18, Mass: 1},
			"elastic": {Stiffness: 320, Damping: 16, Mass: 1},
		},
		Decays: map[string]DecaySpec{
			"default": {Deceleration: defaultDecayDeceleration},
		},
		RubberBands: map[string]RubberBandSpec{
			"default": {
				Coefficient:   defaultRubberBandCoefficient,
				Range:         defaultRubberBandRange,
				VelocityScale: defaultRubberBandVelocity,
			},
		},
		Timings:  map[string]TimingSpec{},
		Gestures: map[string]GestureSpec{},
		Machines: map[string]StateMachineSpec{},
	}
}

// ParseMotion strictly parses and validates a motion.yaml document.
func ParseMotion(data []byte) (*Motion, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	m := &Motion{}
	if len(doc.Content) == 0 {
		return m, nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("motion file must be a YAML mapping")
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(m); err != nil {
		return nil, err
	}
	if err := validateMotion(m, root); err != nil {
		return nil, err
	}
	return m, nil
}

func validateMotion(m *Motion, root *yaml.Node) error {
	if m.Version < 0 {
		return fmt.Errorf("version %d must not be negative", m.Version)
	}
	springsNode := mappingValue(root, "springs")
	for name, s := range m.Springs {
		entry := mappingValue(springsNode, name)
		if err := validateSpring(name, s, hasMappingKey(entry, "mass")); err != nil {
			return err
		}
	}
	decaysNode := mappingValue(root, "decays")
	for name, d := range m.Decays {
		entry := mappingValue(decaysNode, name)
		if !hasMappingKey(entry, "deceleration") && d.Deceleration == 0 {
			d.Deceleration = defaultDecayDeceleration
			m.Decays[name] = d
		}
		if err := validateDecay(name, d); err != nil {
			return err
		}
	}
	rubberNode := mappingValue(root, "rubberBands")
	for name, r := range m.RubberBands {
		entry := mappingValue(rubberNode, name)
		if !hasMappingKey(entry, "coefficient") && r.Coefficient == 0 {
			r.Coefficient = defaultRubberBandCoefficient
		}
		if !hasMappingKey(entry, "range") && r.Range == 0 {
			r.Range = defaultRubberBandRange
		}
		if !hasMappingKey(entry, "velocityScale") && r.VelocityScale == 0 {
			r.VelocityScale = defaultRubberBandVelocity
		}
		m.RubberBands[name] = r
		if err := validateRubberBand(name, r); err != nil {
			return err
		}
	}
	timingsNode := mappingValue(root, "timings")
	for name, t := range m.Timings {
		entry := mappingValue(timingsNode, name)
		if err := validateTiming(name, t, mappingValue(entry, "bezier")); err != nil {
			return err
		}
	}
	for name, g := range m.Gestures {
		if err := validateGesture(name, g); err != nil {
			return err
		}
	}
	for name, sm := range m.Machines {
		if err := validateStateMachine(name, sm); err != nil {
			return err
		}
	}
	return nil
}

func validateSpring(name string, s SpringSpec, explicitMass bool) error {
	for label, v := range map[string]float64{
		"stiffness": s.Stiffness,
		"damping":   s.Damping,
		"mass":      s.Mass,
		"ratio":     s.Ratio,
		"response":  s.Response,
	} {
		if !isFinite(v) {
			return fmt.Errorf("spring %q: %s must be finite", name, label)
		}
	}
	if s.Mass < 0 || (explicitMass && s.Mass == 0) {
		return fmt.Errorf("spring %q: mass must be positive", name)
	}
	if s.Stiffness < 0 {
		return fmt.Errorf("spring %q: stiffness must be positive", name)
	}
	if s.Response < 0 {
		return fmt.Errorf("spring %q: response must be positive", name)
	}
	if s.Stiffness == 0 && s.Response == 0 {
		return fmt.Errorf("spring %q: stiffness must be positive", name)
	}
	if s.Damping < 0 {
		return fmt.Errorf("spring %q: damping must not be negative", name)
	}
	if s.Ratio < 0 {
		return fmt.Errorf("spring %q: ratio must not be negative", name)
	}
	return nil
}

func validateDecay(name string, d DecaySpec) error {
	if !isFinite(d.Deceleration) || d.Deceleration <= 0 || d.Deceleration >= 1 {
		return fmt.Errorf("decay %q: deceleration %g must be in (0, 1)", name, d.Deceleration)
	}
	if !isFinite(d.Bounce) || d.Bounce < 0 {
		return fmt.Errorf("decay %q: bounce %g must not be negative", name, d.Bounce)
	}
	if d.Min != nil && !isFinite(*d.Min) {
		return fmt.Errorf("decay %q: min must be finite", name)
	}
	if d.Max != nil && !isFinite(*d.Max) {
		return fmt.Errorf("decay %q: max must be finite", name)
	}
	if d.Min != nil && d.Max != nil && *d.Min > *d.Max {
		return fmt.Errorf("decay %q: min %g exceeds max %g", name, *d.Min, *d.Max)
	}
	return nil
}

func validateRubberBand(name string, r RubberBandSpec) error {
	if !isFinite(r.Coefficient) || r.Coefficient <= 0 {
		return fmt.Errorf("rubberBand %q: coefficient %g must be positive", name, r.Coefficient)
	}
	if !isFinite(r.Range) || r.Range <= 0 {
		return fmt.Errorf("rubberBand %q: range %g must be positive", name, r.Range)
	}
	if !isFinite(r.VelocityScale) || r.VelocityScale < 0 {
		return fmt.Errorf("rubberBand %q: velocityScale %g must not be negative", name, r.VelocityScale)
	}
	return nil
}

func validateTiming(name string, t TimingSpec, bezierNode *yaml.Node) error {
	if !isFinite(t.DurationMs) || t.DurationMs < 0 {
		return fmt.Errorf("timing %q: durationMs %g must not be negative", name, t.DurationMs)
	}
	if !isFinite(t.DelayMs) || t.DelayMs < 0 {
		return fmt.Errorf("timing %q: delayMs %g must not be negative", name, t.DelayMs)
	}
	if !isFinite(t.StaggerMs) || t.StaggerMs < 0 {
		return fmt.Errorf("timing %q: staggerMs %g must not be negative", name, t.StaggerMs)
	}
	if bezierNode != nil {
		if bezierNode.Kind != yaml.SequenceNode || len(bezierNode.Content) != 4 {
			return fmt.Errorf("timing %q: bezier must contain 4 numbers", name)
		}
		for i, v := range t.Bezier {
			if !isFinite(v) {
				return fmt.Errorf("timing %q: bezier[%d] must be finite", name, i)
			}
		}
		if t.Bezier[0] < 0 || t.Bezier[0] > 1 || t.Bezier[2] < 0 || t.Bezier[2] > 1 {
			return fmt.Errorf("timing %q: bezier x control points must be in [0, 1]", name)
		}
	}
	return nil
}

func validateGesture(name string, g GestureSpec) error {
	switch g.AxisLock {
	case "", "single", "radial", "x", "y":
	default:
		return fmt.Errorf("gesture %q: invalid axisLock %q", name, g.AxisLock)
	}
	switch g.Arbitration {
	case "", "exclusive", "simultaneous", "require-failure":
	default:
		return fmt.Errorf("gesture %q: invalid arbitration %q", name, g.Arbitration)
	}
	for label, v := range map[string]float64{
		"touchSlop":          g.TouchSlop,
		"velocityWindowMs":   g.VelocityWindowMs,
		"flingMinVelocity":   g.FlingMinVelocity,
		"flingVelocityClamp": g.FlingVelocityClamp,
		"swipeVelocity":      g.SwipeVelocity,
		"swipeThreshold":     g.SwipeThreshold,
		"holdMs":             g.HoldMs,
		"doubleTouchMs":      g.DoubleTouchMs,
	} {
		if !isFinite(v) || v < 0 {
			return fmt.Errorf("gesture %q: %s %g must not be negative", name, label, v)
		}
	}
	if g.FlingVelocityClamp > 0 && g.FlingMinVelocity > g.FlingVelocityClamp {
		return fmt.Errorf("gesture %q: flingMinVelocity %g exceeds flingVelocityClamp %g", name, g.FlingMinVelocity, g.FlingVelocityClamp)
	}
	for k, v := range g.Thresholds {
		if !isFinite(v) {
			return fmt.Errorf("gesture %q: threshold %q must be finite", name, k)
		}
	}
	return nil
}

func validateStateMachine(name string, sm StateMachineSpec) error {
	if len(sm.States) == 0 {
		return nil
	}
	stateSet := make(map[string]bool, len(sm.States))
	for _, st := range sm.States {
		if st == "" {
			return fmt.Errorf("machine %q: state name must not be empty", name)
		}
		if stateSet[st] {
			return fmt.Errorf("machine %q: duplicate state %q", name, st)
		}
		stateSet[st] = true
	}
	if sm.Initial != "" && !stateSet[sm.Initial] {
		return fmt.Errorf("machine %q: initial state %q not in states", name, sm.Initial)
	}
	for i, tr := range sm.Transitions {
		if !stateSet[tr.From] {
			return fmt.Errorf("machine %q: transition %d from state %q not in states", name, i, tr.From)
		}
		if !stateSet[tr.To] {
			return fmt.Errorf("machine %q: transition %d to state %q not in states", name, i, tr.To)
		}
	}
	return nil
}

// Format encodes m as canonical YAML with 2-space indentation.
func (m *Motion) Format() ([]byte, error) {
	if m == nil {
		m = &Motion{}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExportTargets returns structured platform representations under "nsgo",
// "swiftui", "compose" and "css", including resolved parameters, formulas and
// code snippets.
func (m *Motion) ExportTargets() map[string]any {
	if m == nil {
		m = &Motion{}
	}
	return map[string]any{
		"nsgo":    m.exportNSGo(),
		"swiftui": m.exportSwiftUI(),
		"compose": m.exportCompose(),
		"css":     m.exportCSS(),
	}
}

func (m *Motion) exportNSGo() map[string]any {
	springs := make(map[string]any, len(m.Springs))
	for name, s := range m.Springs {
		k, b, mass, ratio := s.Resolved()
		springs[name] = map[string]any{
			"stiffness": k,
			"damping":   b,
			"mass":      mass,
			"ratio":     ratio,
			"formula":   "a = (-stiffness * x - damping * v) / mass",
			"snippet":   fmt.Sprintf("Spring(stiffness: %g, damping: %g, mass: %g)", roundFloat(k, 4), roundFloat(b, 4), roundFloat(mass, 4)),
		}
	}
	decays := make(map[string]any, len(m.Decays))
	for name, d := range m.Decays {
		decel := d.Resolved()
		entry := map[string]any{
			"deceleration": decel,
			"clamp":        d.Clamp,
			"bounce":       d.Bounce,
			"formula":      "v(t) = v0 * pow(deceleration, tMs)",
			"snippet":      fmt.Sprintf("Decay(deceleration: %g)", decel),
		}
		setDecayBounds(entry, d)
		decays[name] = entry
	}
	rubberBands := make(map[string]any, len(m.RubberBands))
	for name, r := range m.RubberBands {
		c, rng, vs := r.Resolved()
		rubberBands[name] = map[string]any{
			"coefficient":   c,
			"range":         rng,
			"velocityScale": vs,
			"formula":       "range * (1 - 1 / (x * coefficient / range + 1))",
			"snippet":       fmt.Sprintf("RubberBand(coefficient: %g, range: %g, velocityScale: %g)", c, rng, vs),
		}
	}
	timings := make(map[string]any, len(m.Timings))
	for name, t := range m.Timings {
		timings[name] = map[string]any{
			"durationMs": t.DurationMs,
			"delayMs":    t.DelayMs,
			"bezier":     t.Bezier,
			"staggerMs":  t.StaggerMs,
			"snippet":    fmt.Sprintf("Timing(durationMs: %g, delayMs: %g, bezier: [%g, %g, %g, %g])", t.DurationMs, t.DelayMs, t.Bezier[0], t.Bezier[1], t.Bezier[2], t.Bezier[3]),
		}
	}
	out := map[string]any{
		"springs":     springs,
		"decays":      decays,
		"rubberBands": rubberBands,
		"timings":     timings,
		"gestures":    cloneGestures(m.Gestures),
	}
	if m.ReducedMotion != "" {
		out["reducedMotion"] = m.ReducedMotion
	}
	return out
}

func (m *Motion) exportSwiftUI() map[string]any {
	springs := make(map[string]any, len(m.Springs))
	for name, s := range m.Springs {
		_, _, mass, _ := s.Resolved()
		response, dampingFraction := s.SwiftUI()
		springs[name] = map[string]any{
			"response":        response,
			"dampingFraction": dampingFraction,
			"mass":            mass,
			"formula":         "response = 2*pi*sqrt(mass/stiffness); dampingFraction = damping/(2*sqrt(stiffness*mass))",
			"snippet":         fmt.Sprintf(".spring(response: %s, dampingFraction: %s)", formatFixed(response, 4), formatFixed(dampingFraction, 4)),
		}
	}
	decays := make(map[string]any, len(m.Decays))
	for name, d := range m.Decays {
		decel := d.Resolved()
		entry := map[string]any{
			"decelerationRate": decel,
			"clamp":            d.Clamp,
			"bounce":           d.Bounce,
			"formula":          "v(t) = v0 * pow(decelerationRate, tMs)",
			"snippet":          fmt.Sprintf("UIScrollView.DecelerationRate(rawValue: %g)", decel),
		}
		setDecayBounds(entry, d)
		decays[name] = entry
	}
	rubberBands := make(map[string]any, len(m.RubberBands))
	for name, r := range m.RubberBands {
		c, rng, vs := r.Resolved()
		rubberBands[name] = map[string]any{
			"coefficient":   c,
			"range":         rng,
			"velocityScale": vs,
			"formula":       "(1.0 - (1.0 / ((x * c / d) + 1.0))) * d",
			"snippet":       fmt.Sprintf("(1.0 - (1.0 / ((x * %g / %g) + 1.0))) * %g", c, rng, rng),
		}
	}
	timings := make(map[string]any, len(m.Timings))
	for name, t := range m.Timings {
		dur := t.DurationMs / 1000
		delay := t.DelayMs / 1000
		snippet := fmt.Sprintf(".timingCurve(%g, %g, %g, %g, duration: %g)", t.Bezier[0], t.Bezier[1], t.Bezier[2], t.Bezier[3], dur)
		if delay > 0 {
			snippet += fmt.Sprintf(".delay(%g)", delay)
		}
		timings[name] = map[string]any{
			"duration": dur,
			"delay":    delay,
			"bezier":   t.Bezier,
			"stagger":  t.StaggerMs / 1000,
			"snippet":  snippet,
		}
	}
	out := map[string]any{
		"springs":     springs,
		"decays":      decays,
		"rubberBands": rubberBands,
		"timings":     timings,
		"gestures":    cloneGestures(m.Gestures),
	}
	if m.ReducedMotion != "" {
		out["reducedMotion"] = m.ReducedMotion
	}
	return out
}

func (m *Motion) exportCompose() map[string]any {
	springs := make(map[string]any, len(m.Springs))
	for name, s := range m.Springs {
		_, _, mass, _ := s.Resolved()
		dampingRatio, stiffness := s.Compose()
		springs[name] = map[string]any{
			"dampingRatio": dampingRatio,
			"stiffness":    stiffness,
			"mass":         mass,
			"formula":      "dampingRatio = damping/(2*sqrt(stiffness*mass)); stiffness = k",
			"snippet":      fmt.Sprintf("spring(dampingRatio = %sf, stiffness = %sf)", formatFixed(dampingRatio, 4), formatFixed(stiffness, 4)),
		}
	}
	decays := make(map[string]any, len(m.Decays))
	for name, d := range m.Decays {
		decel := d.Resolved()
		friction := -1000 * math.Log(decel)
		entry := map[string]any{
			"deceleration":    decel,
			"decayRatePerSec": friction,
			"clamp":           d.Clamp,
			"bounce":          d.Bounce,
			"formula":         "v(t) = v0 * exp(-decayRatePerSec * tSec); decayRatePerSec = -1000 * ln(deceleration)",
			"snippet":         fmt.Sprintf("exponentialDecay(frictionMultiplier = %sf)", formatFixed(friction, 4)),
		}
		setDecayBounds(entry, d)
		decays[name] = entry
	}
	rubberBands := make(map[string]any, len(m.RubberBands))
	for name, r := range m.RubberBands {
		c, rng, vs := r.Resolved()
		rubberBands[name] = map[string]any{
			"coefficient":   c,
			"range":         rng,
			"velocityScale": vs,
			"formula":       "range * (1f - 1f / (x * coefficient / range + 1f))",
			"snippet":       fmt.Sprintf("%sf * (1f - 1f / (x * %sf / %sf + 1f))", formatFixed(rng, 4), formatFixed(c, 4), formatFixed(rng, 4)),
		}
	}
	timings := make(map[string]any, len(m.Timings))
	for name, t := range m.Timings {
		dur := int(math.Round(t.DurationMs))
		delay := int(math.Round(t.DelayMs))
		timings[name] = map[string]any{
			"durationMillis": dur,
			"delayMillis":    delay,
			"bezier":         t.Bezier,
			"staggerMillis":  int(math.Round(t.StaggerMs)),
			"snippet":        fmt.Sprintf("tween(durationMillis = %d, delayMillis = %d, easing = CubicBezierEasing(%sf, %sf, %sf, %sf))", dur, delay, formatFixed(t.Bezier[0], 4), formatFixed(t.Bezier[1], 4), formatFixed(t.Bezier[2], 4), formatFixed(t.Bezier[3], 4)),
		}
	}
	out := map[string]any{
		"springs":     springs,
		"decays":      decays,
		"rubberBands": rubberBands,
		"timings":     timings,
		"gestures":    cloneGestures(m.Gestures),
	}
	if m.ReducedMotion != "" {
		out["reducedMotion"] = m.ReducedMotion
	}
	return out
}

func (m *Motion) exportCSS() map[string]any {
	springs := make(map[string]any, len(m.Springs))
	for name, s := range m.Springs {
		k, b, mass, ratio := s.Resolved()
		durMs, easing := cssSpringLinear(k, mass, ratio)
		springs[name] = map[string]any{
			"stiffness":  k,
			"damping":    b,
			"mass":       mass,
			"ratio":      ratio,
			"durationMs": durMs,
			"easing":     easing,
			"formula":    "m*x'' + b*x' + k*(x - 1) = 0",
			"snippet":    fmt.Sprintf("transition: transform %dms %s;", durMs, easing),
		}
	}
	decays := make(map[string]any, len(m.Decays))
	for name, d := range m.Decays {
		decel := d.Resolved()
		entry := map[string]any{
			"deceleration": decel,
			"clamp":        d.Clamp,
			"bounce":       d.Bounce,
			"formula":      "v(t) = v0 * Math.pow(deceleration, tMs)",
			"snippet":      fmt.Sprintf("v = v0 * Math.pow(%g, tMs);", decel),
		}
		setDecayBounds(entry, d)
		decays[name] = entry
	}
	rubberBands := make(map[string]any, len(m.RubberBands))
	for name, r := range m.RubberBands {
		c, rng, vs := r.Resolved()
		rubberBands[name] = map[string]any{
			"coefficient":   c,
			"range":         rng,
			"velocityScale": vs,
			"formula":       "range * (1 - 1 / (x * coefficient / range + 1))",
			"snippet":       fmt.Sprintf("%g * (1 - 1 / (x * %g / %g + 1))", rng, c, rng),
		}
	}
	timings := make(map[string]any, len(m.Timings))
	for name, t := range m.Timings {
		easing := fmt.Sprintf("cubic-bezier(%g, %g, %g, %g)", t.Bezier[0], t.Bezier[1], t.Bezier[2], t.Bezier[3])
		snippet := fmt.Sprintf("transition: transform %gms %s", t.DurationMs, easing)
		if t.DelayMs > 0 {
			snippet += fmt.Sprintf(" %gms", t.DelayMs)
		}
		snippet += ";"
		timings[name] = map[string]any{
			"durationMs": t.DurationMs,
			"delayMs":    t.DelayMs,
			"bezier":     t.Bezier,
			"staggerMs":  t.StaggerMs,
			"easing":     easing,
			"snippet":    snippet,
		}
	}
	out := map[string]any{
		"springs":     springs,
		"decays":      decays,
		"rubberBands": rubberBands,
		"timings":     timings,
		"gestures":    cloneGestures(m.Gestures),
	}
	if m.ReducedMotion != "" {
		out["reducedMotion"] = m.ReducedMotion
	}
	return out
}

func setDecayBounds(entry map[string]any, d DecaySpec) {
	if d.Min != nil {
		entry["min"] = *d.Min
	}
	if d.Max != nil {
		entry["max"] = *d.Max
	}
}

func cloneGestures(src map[string]GestureSpec) map[string]GestureSpec {
	out := make(map[string]GestureSpec, len(src))
	for name, g := range src {
		if g.Thresholds != nil {
			th := make(map[string]float64, len(g.Thresholds))
			for k, v := range g.Thresholds {
				th[k] = v
			}
			g.Thresholds = th
		}
		out[name] = g
	}
	return out
}

func springResponse(t, omega0, zeta float64) float64 {
	switch {
	case math.Abs(zeta-1) < 1e-4:
		e := math.Exp(-omega0 * t)
		return 1 - e*(1+omega0*t)
	case zeta < 1:
		s := math.Sqrt(1 - zeta*zeta)
		omegaD := omega0 * s
		e := math.Exp(-zeta * omega0 * t)
		return 1 - e*(math.Cos(omegaD*t)+(zeta/s)*math.Sin(omegaD*t))
	default:
		alpha := omega0 * math.Sqrt(zeta*zeta-1)
		r1 := -omega0*zeta + alpha
		r2 := -omega0*zeta - alpha
		return 1 - (r2*math.Exp(r1*t)-r1*math.Exp(r2*t))/(r2-r1)
	}
}

func cssSpringLinear(stiffness, mass, zeta float64) (int, string) {
	if stiffness <= 0 || mass <= 0 {
		return 0, "linear"
	}
	omega0 := math.Sqrt(stiffness / mass)
	response := 2 * math.Pi / omega0
	maxT := math.Min(10.0, math.Max(5.0, 2*response))
	var duration float64
	if zeta == 0 {
		duration = math.Min(1.0, response)
	} else {
		const dt = 0.005
		steps := int(maxT / dt)
		duration = maxT
		for i := steps; i >= 1; i-- {
			t := float64(i) * dt
			if math.Abs(springResponse(t, omega0, zeta)-1) > 0.001 {
				duration = math.Min(maxT, t+dt)
				break
			}
		}
	}
	const samples = 20
	var b strings.Builder
	b.WriteString("linear(")
	for i := 0; i <= samples; i++ {
		if i > 0 {
			b.WriteString(", ")
		}
		switch i {
		case 0:
			b.WriteByte('0')
		case samples:
			if zeta == 0 {
				b.WriteString(formatFixed(springResponse(duration, omega0, zeta), 4))
			} else {
				b.WriteByte('1')
			}
		default:
			t := duration * float64(i) / float64(samples)
			b.WriteString(formatFixed(springResponse(t, omega0, zeta), 4))
		}
	}
	b.WriteByte(')')
	return int(math.Round(duration * 1000)), b.String()
}

func mappingValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func hasMappingKey(m *yaml.Node, key string) bool {
	return mappingValue(m, key) != nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func roundFloat(v float64, places int) float64 {
	pow := math.Pow(10, float64(places))
	return math.Round(v*pow) / pow
}

func formatFixed(v float64, places int) string {
	s := strconv.FormatFloat(v, 'f', places, 64)
	if strings.ContainsRune(s, '.') {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
}
