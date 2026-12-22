package figimport

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"go.yaml.in/yaml/v3"
)

type boardFile struct {
	Items []boardItem `yaml:"items"`
}

type boardItem struct {
	Path    string  `yaml:"path"`
	X       float64 `yaml:"x"`
	Y       float64 `yaml:"y"`
	W       float64 `yaml:"w"`
	H       float64 `yaml:"h"`
	Section string  `yaml:"section,omitempty"`
}

type componentTarget struct {
	name       string
	variantID  string
	textNames  map[string]string // child node ID -> Scenra element name=
	isVariant  bool
	sourceNode *Node
}

type converter struct {
	doc            *Document
	opts           ImportOptions
	report         *ImportReport
	files          map[string][]byte
	screenNames    map[string]string // node ID -> design file stem (no .scenra)
	usedDesignSlug map[string]bool
	usedCompSlug   map[string]bool
	usedIconSlug   map[string]bool
	compByID       map[string]componentTarget
	compByKey      map[string]componentTarget
	motion         *flowfile.Motion
	motionByKey    map[string]string
	emittedImages  map[string]string // imageRef -> assets/<file>
	warnedFonts    map[string]bool
	board          boardFile
	varNameByID    map[string]string
}

var systemSafeFonts = map[string]bool{
	"sf pro":            true,
	"sf pro display":    true,
	"sf pro text":       true,
	"sf mono":           true,
	"inter":             true,
	"roboto":            true,
	"helvetica":         true,
	"helvetica neue":    true,
	"arial":             true,
	"georgia":           true,
	"times new roman":   true,
	"courier new":       true,
	"menlo":             true,
	"monaco":            true,
	"pingfang sc":       true,
	"noto sans":         true,
	"noto sans sc":      true,
	"system-ui":         true,
	"sans-serif":        true,
	"serif":             true,
	"monospace":         true,
	"apple color emoji": true,
}

// Convert transforms a normalized Figma Document into Scenra project files
// (.scenra screens, components/*.scenra, variables.yaml, motion.yaml,
// .scenra-board.yaml, and embedded assets) along with an honest ImportReport.
func Convert(doc *Document, opts ImportOptions) (*OutputProject, *ImportReport, error) {
	if doc == nil {
		return nil, nil, fmt.Errorf("document is nil")
	}
	c := &converter{
		doc:            doc,
		opts:           opts,
		report:         &ImportReport{ZstdUsed: doc.ZstdUsed, Warnings: slices.Clone(doc.Warnings)},
		files:          map[string][]byte{},
		screenNames:    map[string]string{},
		usedDesignSlug: map[string]bool{},
		usedCompSlug:   map[string]bool{},
		usedIconSlug:   map[string]bool{},
		compByID:       map[string]componentTarget{},
		compByKey:      map[string]componentTarget{},
		motion: &flowfile.Motion{
			Version:       1,
			ReducedMotion: "crossfade",
			Springs:       map[string]flowfile.SpringSpec{},
			Timings:       map[string]flowfile.TimingSpec{},
		},
		motionByKey:   map[string]string{},
		emittedImages: map[string]string{},
		warnedFonts:   map[string]bool{},
		varNameByID:   map[string]string{},
	}

	c.report.Pages = len(doc.Pages)
	c.emitAssets()
	c.emitVariables()
	c.collectAndIndexScreens()
	c.emitComponents()
	c.emitScreens()

	if len(c.motion.Springs) > 0 || len(c.motion.Timings) > 0 {
		data, err := c.motion.Format()
		if err != nil {
			return nil, nil, fmt.Errorf("format motion.yaml: %w", err)
		}
		c.files[flowfile.MotionFile] = data
		c.report.MotionPresets = len(c.motion.Springs) + len(c.motion.Timings)
	}

	if len(c.board.Items) > 0 {
		data, err := yaml.Marshal(c.board)
		if err != nil {
			return nil, nil, fmt.Errorf("format .scenra-board.yaml: %w", err)
		}
		c.files[".scenra-board.yaml"] = data
	}

	return &OutputProject{Files: c.files}, c.report, nil
}

// WriteProject writes all files in out to destDir safely and atomically,
// rejecting any relative path that escapes destDir.
func WriteProject(out *OutputProject, destDir string) error {
	if out == nil {
		return fmt.Errorf("output project is nil")
	}
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(out.Files))
	for k := range out.Files {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, rel := range keys {
		clean := path.Clean(strings.ReplaceAll(rel, "\\", "/"))
		if clean == "." || clean == "" || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") || clean == ".." {
			return fmt.Errorf("refusing to write unsafe path %q", rel)
		}
		target := filepath.Join(absDest, filepath.FromSlash(clean))
		relCheck, err := filepath.Rel(absDest, target)
		if err != nil || strings.HasPrefix(relCheck, "..") {
			return fmt.Errorf("path %q escapes destination %q", rel, destDir)
		}
		dir := filepath.Dir(target)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := writeFileAtomic(target, out.Files[rel]); err != nil {
			return err
		}
	}
	return nil
}

func writeFileAtomic(target string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".scenra-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func (c *converter) warn(code string, n *Node, msg string) {
	w := Warning{Code: code, Message: msg}
	if n != nil {
		w.NodeID = n.ID
		w.NodeName = n.Name
	}
	c.report.Warnings = append(c.report.Warnings, w)
}

func (c *converter) emitAssets() {
	keys := make([]string, 0, len(c.doc.Images))
	for k := range c.doc.Images {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		asset := c.doc.Images[k]
		if len(asset.Data) == 0 {
			continue
		}
		ext := asset.Ext
		if ext == "" {
			ext = detectImageExt(asset.Data)
		}
		stem := sanitizeAssetStem(k)
		rel := flowfile.AssetsDir + "/" + stem + ext
		c.files[rel] = asset.Data
		c.emittedImages[k] = rel
		c.report.Images++
	}
}

func (c *converter) collectAndIndexScreens() {
	for _, page := range c.doc.Pages {
		for _, node := range c.topLevelFrames(page) {
			if !node.Visible {
				c.report.SkippedNodes++
				continue
			}
			slug := c.uniqueSlug(node.Name, "screen", c.usedDesignSlug)
			c.screenNames[node.ID] = slug
		}
	}
}

func (c *converter) topLevelFrames(page *Node) []*Node {
	var out []*Node
	var walk func(nodes []*Node)
	walk = func(nodes []*Node) {
		for _, n := range nodes {
			switch n.Type {
			case "COMPONENT", "COMPONENT_SET":
				continue
			case "SECTION":
				walk(n.Children)
			case "FRAME", "GROUP", "RECTANGLE", "ROUNDED_RECTANGLE":
				out = append(out, n)
			default:
				c.report.SkippedNodes++
			}
		}
	}
	walk(page.Children)
	return out
}

func (c *converter) emitComponents() {
	seenNode := map[string]bool{}
	var compSets []*Node
	var standalone []*Node

	for _, n := range c.doc.ComponentSets {
		if n != nil && !seenNode[n.ID] {
			seenNode[n.ID] = true
			compSets = append(compSets, n)
		}
	}
	slices.SortFunc(compSets, func(a, b *Node) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })

	for _, set := range compSets {
		compSlug := c.uniqueSlug(set.Name, "component", c.usedCompSlug)
		var variants []*Node
		for _, ch := range set.Children {
			if ch.Type == "COMPONENT" {
				variants = append(variants, ch)
				seenNode[ch.ID] = true
			}
		}
		if len(variants) == 0 {
			continue
		}
		base := variants[0]
		baseTextNames := assignElementNames(base)
		baseTarget := componentTarget{
			name:       compSlug,
			textNames:  baseTextNames,
			sourceNode: base,
		}
		c.compByID[set.ID] = baseTarget
		if set.Key != "" {
			c.compByKey[set.Key] = baseTarget
		}
		c.compByID[base.ID] = baseTarget
		if base.Key != "" {
			c.compByKey[base.Key] = baseTarget
		}

		rootEl := c.convertNodeWithNames(base, nil, true, baseTextNames)
		sealComponentRoot(&rootEl, base)
		screen := flowfile.Screen{
			Name: base.Name,
			UI:   []flowfile.Element{rootEl},
		}
		if set.Name != "" {
			screen.Name = set.Name
		}
		applyComponentHeaderSize(&screen, base)

		usedVarIDs := map[string]bool{}
		for _, vn := range variants[1:] {
			vid := uniqueVariantID(vn.Name, usedVarIDs)
			attrs := map[string]string{}
			if vCls := c.nodeClasses(vn, nil, true); vCls != "" {
				attrs["class"] = vCls
			}
			screen.Variants = append(screen.Variants, flowfile.Variant{ID: vid, Attrs: attrs})
			vt := componentTarget{
				name:       compSlug,
				variantID:  vid,
				textNames:  baseTextNames,
				isVariant:  true,
				sourceNode: vn,
			}
			c.compByID[vn.ID] = vt
			if vn.Key != "" {
				c.compByKey[vn.Key] = vt
			}
		}

		f := flowfile.File{Kind: flowfile.Component, Screens: []flowfile.Screen{screen}}
		rel := flowfile.ComponentPath(compSlug)
		c.files[rel] = []byte(f.Format())
		c.report.Components++
		c.board.Items = append(c.board.Items, boardItem{
			Path:    rel,
			X:       round2(set.X),
			Y:       round2(set.Y),
			W:       round2(math.Max(base.Width, 1)),
			H:       round2(math.Max(base.Height, 1)),
			Section: "Components",
		})
	}

	for _, n := range c.doc.Components {
		if n == nil || seenNode[n.ID] || n.ComponentSetID != "" {
			continue
		}
		seenNode[n.ID] = true
		standalone = append(standalone, n)
	}
	slices.SortFunc(standalone, func(a, b *Node) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })

	for _, comp := range standalone {
		compSlug := c.uniqueSlug(comp.Name, "component", c.usedCompSlug)
		textNames := assignElementNames(comp)
		target := componentTarget{
			name:       compSlug,
			textNames:  textNames,
			sourceNode: comp,
		}
		c.compByID[comp.ID] = target
		if comp.Key != "" {
			c.compByKey[comp.Key] = target
		}

		rootEl := c.convertNodeWithNames(comp, nil, true, textNames)
		sealComponentRoot(&rootEl, comp)
		screen := flowfile.Screen{
			Name: comp.Name,
			UI:   []flowfile.Element{rootEl},
		}
		applyComponentHeaderSize(&screen, comp)

		f := flowfile.File{Kind: flowfile.Component, Screens: []flowfile.Screen{screen}}
		rel := flowfile.ComponentPath(compSlug)
		c.files[rel] = []byte(f.Format())
		c.report.Components++
		c.board.Items = append(c.board.Items, boardItem{
			Path:    rel,
			X:       round2(comp.X),
			Y:       round2(comp.Y),
			W:       round2(math.Max(comp.Width, 1)),
			H:       round2(math.Max(comp.Height, 1)),
			Section: "Components",
		})
	}
}

func (c *converter) emitScreens() {
	multiPage := len(c.doc.Pages) > 1
	var pageOffsetY float64
	for _, page := range c.doc.Pages {
		frames := c.topLevelFrames(page)
		if len(frames) == 0 {
			continue
		}
		minY := math.Inf(1)
		maxY := math.Inf(-1)
		for _, node := range frames {
			if !node.Visible {
				continue
			}
			if node.Y < minY {
				minY = node.Y
			}
			if node.Y+node.Height > maxY {
				maxY = node.Y + node.Height
			}
		}
		if math.IsInf(minY, 1) {
			continue
		}
		for _, node := range frames {
			if !node.Visible {
				continue
			}
			slug := c.screenNames[node.ID]
			screenName := node.Name
			if multiPage && page.Name != "" {
				screenName = page.Name + "/" + node.Name
			}
			w := int(math.Round(node.Width))
			h := int(math.Round(node.Height))
			device := c.inferDevice(w)
			screen := flowfile.Screen{
				ID:     slug,
				Name:   screenName,
				Device: device,
			}
			if w > 0 {
				clamped := clampInt(w, flowfile.MinSize, flowfile.MaxSize)
				if clamped != w {
					c.warn("size_clamped", node, fmt.Sprintf("width %d clamped to %d for Scenra bounds", w, clamped))
				}
				screen.Width = clamped
			}
			if h > 0 {
				clamped := clampInt(h, flowfile.MinSize, flowfile.MaxSize)
				if clamped != h {
					c.warn("size_clamped", node, fmt.Sprintf("height %d clamped to %d for Scenra bounds", h, clamped))
				}
				screen.Height = clamped
			}
			if cls := c.nodeClasses(node, nil, true); cls != "" {
				screen.Class = cls
			}
			for _, child := range node.Children {
				if !child.Visible {
					c.report.SkippedNodes++
					continue
				}
				screen.UI = append(screen.UI, c.convertNodeWithNames(child, node, false, nil))
			}
			if imgFill := firstVisibleImageFill(node.Fills); imgFill != nil {
				imgEl := c.imageElement(node, *imgFill, true)
				screen.UI = append([]flowfile.Element{imgEl}, screen.UI...)
			}
			if len(node.Reactions) > 0 && len(screen.UI) == 0 {
				if tap := c.resolveTap(node); tap != "" {
					screen.UI = append(screen.UI, flowfile.Element{
						Kind:  "box",
						Attrs: map[string]string{"class": "flex-1", "tap": tap},
					})
				}
			}

			f := flowfile.File{Kind: flowfile.Design, Screens: []flowfile.Screen{screen}}
			rel := flowfile.DesignPath(slug)
			c.files[rel] = []byte(f.Format())
			c.report.Screens++

			c.board.Items = append(c.board.Items, boardItem{
				Path:    rel,
				X:       round2(node.X),
				Y:       round2(node.Y - minY + pageOffsetY),
				W:       round2(math.Max(node.Width, 1)),
				H:       round2(math.Max(node.Height, 1)),
				Section: page.Name,
			})
		}
		pageOffsetY += (maxY - minY) + 160
	}
}

func (c *converter) inferDevice(width int) string {
	if c.opts.DefaultDevice != "" {
		return c.opts.DefaultDevice
	}
	switch {
	case width >= 1000:
		return "desktop"
	case width >= 600:
		return "tablet"
	default:
		return "phone"
	}
}

func applyComponentHeaderSize(s *flowfile.Screen, n *Node) {
	w := int(math.Round(n.Width))
	h := int(math.Round(n.Height))
	if w >= flowfile.MinSize && w <= flowfile.MaxSize {
		s.Width = w
	}
	if h >= flowfile.MinSize && h <= flowfile.MaxSize {
		s.Height = h
	}
}

func sealComponentRoot(el *flowfile.Element, n *Node) {
	if el.Attrs == nil {
		return
	}
	cls := el.Attrs["class"]
	if cls == "" {
		return
	}
	parts := strings.Fields(cls)
	var out []string
	hasW, hasH := false, false
	for _, p := range parts {
		switch p {
		case "w-full", "h-full", "flex-1", "self-stretch":
			continue
		}
		if strings.HasPrefix(p, "w-") {
			hasW = true
		}
		if strings.HasPrefix(p, "h-") {
			hasH = true
		}
		out = append(out, p)
	}
	if !hasW && n.Width > 0 && n.SizingHorizontal != "HUG" {
		out = append(out, fmt.Sprintf("w-[%spx]", trimFloat(n.Width, 2)))
	}
	if !hasH && n.Height > 0 && n.SizingVertical != "HUG" {
		out = append(out, fmt.Sprintf("h-[%spx]", trimFloat(n.Height, 2)))
	}
	slices.Sort(out)
	if len(out) > 0 {
		el.Attrs["class"] = strings.Join(out, " ")
	} else {
		delete(el.Attrs, "class")
	}
}

func assignElementNames(root *Node) map[string]string {
	names := map[string]string{}
	used := map[string]bool{}
	counter := 0
	var walk func(n *Node)
	walk = func(n *Node) {
		if n.ID != root.ID && (n.Type == "TEXT" || firstVisibleImageFill(n.Fills) != nil) {
			base := slugify(n.Name)
			if base == "" || !flowfile.ValidName(base) {
				counter++
				base = fmt.Sprintf("slot-%d", counter)
			}
			name := base
			for i := 2; used[name] || !flowfile.ValidName(name); i++ {
				name = fmt.Sprintf("%s-%d", base, i)
			}
			used[name] = true
			names[n.ID] = name
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(root)
	return names
}

func (c *converter) convertNodeWithNames(n *Node, parent *Node, isRoot bool, elemNames map[string]string) flowfile.Element {
	if n.Type == "INSTANCE" {
		return c.convertInstance(n, parent, isRoot, elemNames)
	}
	if n.Type == "TEXT" {
		return c.convertText(n, parent, isRoot, elemNames)
	}
	if isVectorNode(n) {
		return c.convertVector(n, parent, isRoot)
	}
	if imgFill := firstVisibleImageFill(n.Fills); imgFill != nil && len(n.Children) == 0 {
		el := c.imageElement(n, *imgFill, false)
		c.mergeNodeAttrs(&el, n, parent, isRoot, elemNames)
		return el
	}
	return c.convertBox(n, parent, isRoot, elemNames)
}

func (c *converter) convertBox(n *Node, parent *Node, isRoot bool, elemNames map[string]string) flowfile.Element {
	el := flowfile.Element{Kind: "box"}
	attrs := map[string]string{}
	if cls := c.nodeClasses(n, parent, isRoot); cls != "" {
		attrs["class"] = cls
	}
	if elemNames != nil {
		if name, ok := elemNames[n.ID]; ok && flowfile.ValidName(name) {
			attrs["name"] = name
		}
	}
	if tap := c.resolveTap(n); tap != "" {
		attrs["tap"] = tap
	}
	if len(attrs) > 0 {
		el.Attrs = attrs
	}
	if imgFill := firstVisibleImageFill(n.Fills); imgFill != nil && len(n.Children) > 0 {
		el.Children = append(el.Children, c.imageElement(n, *imgFill, true))
	}
	for _, ch := range n.Children {
		if !ch.Visible {
			c.report.SkippedNodes++
			continue
		}
		el.Children = append(el.Children, c.convertNodeWithNames(ch, n, false, elemNames))
	}
	return el
}

func (c *converter) convertText(n *Node, parent *Node, isRoot bool, elemNames map[string]string) flowfile.Element {
	c.report.TextNodes++
	c.checkFontWarning(n, n.TextStyle.FontFamily)

	if len(n.TextRuns) > 1 {
		c.report.RichTextNodes++
		attrs := map[string]string{}
		if cls := c.textClasses(n, parent, isRoot, n.TextStyle); cls != "" {
			attrs["class"] = cls
		}
		if elemNames != nil {
			if name, ok := elemNames[n.ID]; ok && flowfile.ValidName(name) {
				attrs["name"] = name
			}
		}
		if tap := c.resolveTap(n); tap != "" {
			attrs["tap"] = tap
		}
		el := flowfile.Element{Kind: "rich", Attrs: nonEmptyMap(attrs)}
		for _, run := range n.TextRuns {
			if run.Text == "" {
				continue
			}
			span := flowfile.Element{Kind: "span", Text: run.Text}
			if run.HasStyle {
				c.checkFontWarning(n, run.Style.FontFamily)
				if sCls := c.spanClasses(run.Style); sCls != "" {
					span.Attrs = map[string]string{"class": sCls}
				}
			}
			el.Children = append(el.Children, span)
		}
		return el
	}

	attrs := map[string]string{}
	if cls := c.textClasses(n, parent, isRoot, n.TextStyle); cls != "" {
		attrs["class"] = cls
	}
	if elemNames != nil {
		if name, ok := elemNames[n.ID]; ok && flowfile.ValidName(name) {
			attrs["name"] = name
		}
	}
	if tap := c.resolveTap(n); tap != "" {
		attrs["tap"] = tap
	}
	return flowfile.Element{
		Kind:  "text",
		Text:  n.Text,
		Attrs: nonEmptyMap(attrs),
	}
}

func (c *converter) convertVector(n *Node, parent *Node, isRoot bool) flowfile.Element {
	c.report.VectorNodes++
	svgDoc := c.buildSVGDocument(n)
	attrs := map[string]string{}
	var cls []string
	cls = append(cls, c.positionAndSizeClasses(n, parent, isRoot)...)
	if n.Opacity < 0.999 {
		cls = append(cls, opacityClass(n.Opacity))
	}
	if math.Abs(n.Rotation) > 0.01 {
		cls = append(cls, fmt.Sprintf("rotate-[%sdeg]", trimFloat(n.Rotation, 1)))
	}
	slices.Sort(cls)
	if len(cls) > 0 {
		attrs["class"] = strings.Join(cls, " ")
	}
	if tap := c.resolveTap(n); tap != "" {
		attrs["tap"] = tap
	}
	if c.opts.ExtractVectorAssets {
		iconSlug := c.uniqueSlug(n.Name, "icon", c.usedIconSlug)
		rel := flowfile.AssetsDir + "/icons/" + iconSlug + ".svg"
		c.files[rel] = []byte(svgDoc)
		attrs["src"] = rel
		return flowfile.Element{
			Kind:  "image",
			Text:  n.Name,
			Attrs: nonEmptyMap(attrs),
		}
	}
	return flowfile.Element{
		Kind:  "svg",
		Text:  svgDoc,
		Attrs: nonEmptyMap(attrs),
	}
}

func (c *converter) buildSVGDocument(n *Node) string {
	w := math.Max(n.Width, 1)
	h := math.Max(n.Height, 1)
	var b strings.Builder
	fmt.Fprintf(&b, "<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 %s %s'", trimFloat(w, 2), trimFloat(h, 2))
	b.WriteByte('>')
	if len(n.SVGPaths) > 0 {
		for _, p := range n.SVGPaths {
			fillAttr := "none"
			fillOpacity := ""
			if p.Fill != nil && p.Fill.Visible && p.Fill.Type == "SOLID" {
				fillAttr = p.Fill.Color.HexRGB()
				if a := p.Fill.EffectiveAlpha(); a < 0.999 {
					fillOpacity = trimFloat(a, 3)
				}
			}
			d := p.D
			if fillAttr != "none" {
				d = closeOpenFilledSubpaths(d)
			}
			fmt.Fprintf(&b, "<path d='%s' fill='%s'", xmlEscapeSingle(d), xmlEscapeSingle(fillAttr))
			if fillOpacity != "" {
				fmt.Fprintf(&b, " fill-opacity='%s'", fillOpacity)
			}
			if p.WindingRule == "EVENODD" {
				b.WriteString(" fill-rule='evenodd'")
			}
			if p.Stroke != nil && p.Stroke.Visible && p.Stroke.Type == "SOLID" {
				fmt.Fprintf(&b, " stroke='%s' stroke-width='%s'", p.Stroke.Color.HexRGB(), trimFloat(math.Max(p.Stroke.Weight, 1), 2))
			}
			b.WriteString("/>")
		}
	} else {
		fillAttr := "none"
		if f := firstVisibleSolidFill(n.Fills); f != nil {
			fillAttr = f.Color.HexRGB()
		}
		strokeAttr := ""
		strokeW := ""
		if len(n.Strokes) > 0 && n.Strokes[0].Visible && n.Strokes[0].Type == "SOLID" {
			strokeAttr = n.Strokes[0].Color.HexRGB()
			strokeW = trimFloat(math.Max(n.StrokeWeight, 1), 2)
		}
		switch n.Type {
		case "ELLIPSE":
			fmt.Fprintf(&b, "<ellipse cx='%s' cy='%s' rx='%s' ry='%s' fill='%s'",
				trimFloat(w/2, 2), trimFloat(h/2, 2), trimFloat(w/2, 2), trimFloat(h/2, 2), fillAttr)
		case "LINE":
			if strokeAttr == "" {
				strokeAttr = "#000000"
				strokeW = "1"
			}
			fmt.Fprintf(&b, "<line x1='0' y1='0' x2='%s' y2='%s' fill='none'", trimFloat(w, 2), trimFloat(h, 2))
		default:
			fmt.Fprintf(&b, "<rect width='%s' height='%s' fill='%s'", trimFloat(w, 2), trimFloat(h, 2), fillAttr)
		}
		if strokeAttr != "" {
			fmt.Fprintf(&b, " stroke='%s' stroke-width='%s'", strokeAttr, strokeW)
		}
		b.WriteString("/>")
	}
	b.WriteString("</svg>")
	return b.String()
}

func closeOpenFilledSubpaths(d string) string {
	trimmed := strings.TrimSpace(d)
	if trimmed == "" {
		return trimmed
	}
	// Ensure each subpath in a filled path terminates with Z so renderers close it cleanly.
	var out strings.Builder
	hasCmd := false
	lastClosed := false
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		if (ch == 'M' || ch == 'm') && hasCmd && !lastClosed {
			out.WriteString(" Z ")
			lastClosed = true
		}
		out.WriteByte(ch)
		switch ch {
		case 'Z', 'z':
			lastClosed = true
			hasCmd = true
		case 'M', 'm', 'L', 'l', 'H', 'h', 'V', 'v', 'C', 'c', 'S', 's', 'Q', 'q', 'T', 't', 'A', 'a':
			lastClosed = false
			hasCmd = true
		}
	}
	if hasCmd && !lastClosed {
		out.WriteString(" Z")
	}
	return out.String()
}

func (c *converter) convertInstance(n *Node, parent *Node, isRoot bool, elemNames map[string]string) flowfile.Element {
	c.report.Instances++
	target, ok := c.compByID[n.ComponentID]
	if !ok && n.ComponentKey != "" {
		target, ok = c.compByKey[n.ComponentKey]
	}
	if !ok {
		c.warn("external_library_ref", n, fmt.Sprintf("component %q not found in document; inlining subtree", n.ComponentID))
		return c.convertBox(n, parent, isRoot, elemNames)
	}
	attrs := map[string]string{}
	if cls := c.positionAndSizeClasses(n, parent, isRoot); len(cls) > 0 {
		slices.Sort(cls)
		attrs["class"] = strings.Join(cls, " ")
	}
	if target.isVariant && target.variantID != "" {
		attrs["variant"] = target.variantID
	}
	for _, ov := range n.Overrides {
		if !ov.HasText {
			continue
		}
		if childName, found := target.textNames[ov.ID]; found && flowfile.ValidName(childName) {
			attrs[childName] = ov.Text
		}
	}
	if tap := c.resolveTap(n); tap != "" {
		attrs["tap"] = tap
	}
	return flowfile.Element{
		Kind:  "use",
		Text:  target.name,
		Attrs: nonEmptyMap(attrs),
	}
}

func (c *converter) imageElement(n *Node, fill Fill, backdrop bool) flowfile.Element {
	attrs := map[string]string{}
	var cls []string
	if backdrop {
		cls = append(cls, "absolute", "inset-0", "h-full", "w-full")
	}
	switch fill.ScaleMode {
	case "FIT":
		cls = append(cls, "object-contain")
	case "STRETCH", "TILE":
		cls = append(cls, "object-fill")
	default:
		cls = append(cls, "object-cover")
	}
	if fill.ImageRef != "" {
		if rel, ok := c.emittedImages[fill.ImageRef]; ok {
			attrs["src"] = rel
		} else {
			c.warn("missing_image", n, fmt.Sprintf("image ref %q not bundled", fill.ImageRef))
		}
	}
	slices.Sort(cls)
	attrs["class"] = strings.Join(cls, " ")
	desc := n.Name
	if desc == "" {
		desc = "Image"
	}
	return flowfile.Element{Kind: "image", Text: desc, Attrs: attrs}
}

func (c *converter) mergeNodeAttrs(el *flowfile.Element, n *Node, parent *Node, isRoot bool, elemNames map[string]string) {
	if el.Attrs == nil {
		el.Attrs = map[string]string{}
	}
	var cls []string
	if existing := el.Attrs["class"]; existing != "" {
		cls = append(cls, strings.Fields(existing)...)
	}
	cls = append(cls, c.nodeClassesList(n, parent, isRoot)...)
	slices.Sort(cls)
	cls = slices.Compact(cls)
	if len(cls) > 0 {
		el.Attrs["class"] = strings.Join(cls, " ")
	}
	if elemNames != nil {
		if name, ok := elemNames[n.ID]; ok && flowfile.ValidName(name) {
			el.Attrs["name"] = name
		}
	}
	if tap := c.resolveTap(n); tap != "" {
		el.Attrs["tap"] = tap
	}
}

func (c *converter) nodeClasses(n *Node, parent *Node, isRoot bool) string {
	cls := c.nodeClassesList(n, parent, isRoot)
	slices.Sort(cls)
	cls = slices.Compact(cls)
	return strings.Join(cls, " ")
}

func (c *converter) nodeClassesList(n *Node, parent *Node, isRoot bool) []string {
	var cls []string
	switch n.LayoutMode {
	case "HORIZONTAL":
		cls = append(cls, "flex", "flex-row")
	case "VERTICAL":
		cls = append(cls, "flex", "flex-col")
	default:
		if hasAbsoluteChildren(n) {
			cls = append(cls, "relative")
		}
	}
	if n.LayoutWrap == "WRAP" {
		cls = append(cls, "flex-wrap")
	}
	if n.LayoutMode != "NONE" {
		if n.ItemSpacing > 0 {
			cls = append(cls, spacingClass("gap", n.ItemSpacing))
		}
		switch n.PrimaryAxisAlign {
		case "CENTER":
			cls = append(cls, "justify-center")
		case "MAX":
			cls = append(cls, "justify-end")
		case "SPACE_BETWEEN":
			cls = append(cls, "justify-between")
		default:
			if n.PrimaryAxisAlign == "MIN" {
				cls = append(cls, "justify-start")
			}
		}
		switch n.CounterAxisAlign {
		case "CENTER":
			cls = append(cls, "items-center")
		case "MAX":
			cls = append(cls, "items-end")
		case "BASELINE":
			cls = append(cls, "items-baseline")
		default:
			if n.CounterAxisAlign == "MIN" {
				cls = append(cls, "items-start")
			}
		}
		cls = append(cls, paddingClasses(n.PaddingTop, n.PaddingRight, n.PaddingBottom, n.PaddingLeft)...)
	}
	if !isRoot {
		cls = append(cls, c.positionAndSizeClasses(n, parent, false)...)
	}
	if n.ClipsContent {
		cls = append(cls, "overflow-hidden")
	}
	cls = append(cls, c.fillClasses(n)...)
	cls = append(cls, strokeClasses(n)...)
	cls = append(cls, cornerClasses(n)...)
	cls = append(cls, c.effectClasses(n)...)
	if n.Opacity < 0.999 {
		cls = append(cls, opacityClass(n.Opacity))
	}
	if bm := blendModeClass(n.BlendMode); bm != "" {
		cls = append(cls, bm)
	}
	if math.Abs(n.Rotation) > 0.01 {
		cls = append(cls, fmt.Sprintf("rotate-[%sdeg]", trimFloat(n.Rotation, 1)))
	}
	return cls
}

func (c *converter) positionAndSizeClasses(n *Node, parent *Node, isRoot bool) []string {
	var cls []string
	if isRoot {
		return cls
	}
	isAbs := n.LayoutPositioning == "ABSOLUTE" || (parent != nil && parent.LayoutMode == "NONE")
	if isAbs {
		cls = append(cls, "absolute",
			fmt.Sprintf("left-[%spx]", trimFloat(n.X, 1)),
			fmt.Sprintf("top-[%spx]", trimFloat(n.Y, 1)))
	}
	origH, origV := n.SizingHorizontal, n.SizingVertical
	sizeH, sizeV := origH, origV
	if origH == "FILL_MAIN" {
		sizeH = ""
	}
	if origV == "FILL_CROSS" {
		sizeV = ""
	}
	if origH == "FILL_MAIN" && parent != nil {
		if parent.LayoutMode == "HORIZONTAL" {
			sizeH = "FILL"
		} else if parent.LayoutMode == "VERTICAL" {
			sizeV = "FILL"
		}
	}
	if origV == "FILL_CROSS" && parent != nil {
		if parent.LayoutMode == "HORIZONTAL" {
			sizeV = "FILL"
		} else if parent.LayoutMode == "VERTICAL" {
			sizeH = "FILL"
		}
	}
	switch sizeH {
	case "FILL":
		if parent != nil && parent.LayoutMode == "HORIZONTAL" {
			cls = append(cls, "flex-1")
		} else {
			cls = append(cls, "w-full")
		}
	case "HUG":
		cls = append(cls, "w-fit")
	default:
		if n.Width > 0 {
			cls = append(cls, fmt.Sprintf("w-[%spx]", trimFloat(n.Width, 1)))
		}
	}
	switch sizeV {
	case "FILL":
		if parent != nil && parent.LayoutMode == "VERTICAL" {
			cls = append(cls, "flex-1")
		} else {
			cls = append(cls, "h-full")
		}
	case "HUG":
		cls = append(cls, "h-fit")
	default:
		if n.Height > 0 {
			cls = append(cls, fmt.Sprintf("h-[%spx]", trimFloat(n.Height, 1)))
		}
	}
	return cls
}

func (c *converter) fillClasses(n *Node) []string {
	var cls []string
	for _, f := range n.Fills {
		if !f.Visible {
			continue
		}
		switch f.Type {
		case "SOLID":
			cls = append(cls, colorClass("bg", f.Color, f.Opacity))
		case "GRADIENT_LINEAR":
			if css := linearGradientClass(f); css != "" {
				cls = append(cls, css)
			}
		case "GRADIENT_RADIAL":
			if css := radialGradientClass(f); css != "" {
				cls = append(cls, css)
			}
		case "GRADIENT_ANGULAR":
			c.warn("angular_gradient_approx", n, "angular gradient approximated using conic-gradient")
			if css := conicGradientClass(f); css != "" {
				cls = append(cls, css)
			}
		case "GRADIENT_DIAMOND":
			c.warn("unsupported_diamond_gradient", n, "diamond gradient not directly supported in CSS; approximated with first stop")
			if len(f.GradientStops) > 0 {
				cls = append(cls, colorClass("bg", f.GradientStops[0].Color, f.Opacity))
			}
		case "VIDEO":
			c.warn("unsupported_video_fill", n, "video fill has no offline asset payload")
		case "IMAGE":
			// Rendered explicitly via image element.
		}
	}
	return cls
}

func linearGradientClass(f Fill) string {
	if len(f.GradientStops) == 0 {
		return ""
	}
	angle := 180.0
	if len(f.GradientHandles) >= 2 {
		dx := f.GradientHandles[1].X - f.GradientHandles[0].X
		dy := f.GradientHandles[1].Y - f.GradientHandles[0].Y
		angle = math.Atan2(dy, dx)*180/math.Pi + 90
	}
	stops := formatGradientStops(f.GradientStops, f.Opacity)
	return fmt.Sprintf("bg-[linear-gradient(%sdeg,%s)]", trimFloat(angle, 1), stops)
}

func radialGradientClass(f Fill) string {
	if len(f.GradientStops) == 0 {
		return ""
	}
	return fmt.Sprintf("bg-[radial-gradient(circle,%s)]", formatGradientStops(f.GradientStops, f.Opacity))
}

func conicGradientClass(f Fill) string {
	if len(f.GradientStops) == 0 {
		return ""
	}
	return fmt.Sprintf("bg-[conic-gradient(%s)]", formatGradientStops(f.GradientStops, f.Opacity))
}

func formatGradientStops(stops []GradientStop, opacity float64) string {
	parts := make([]string, len(stops))
	for i, s := range stops {
		col := s.Color
		col.A = clamp01(col.A * opacity)
		parts[i] = fmt.Sprintf("%s_%s%%", col.Hex(), trimFloat(s.Position*100, 1))
	}
	return strings.Join(parts, ",")
}

func strokeClasses(n *Node) []string {
	var cls []string
	for _, st := range n.Strokes {
		if !st.Visible || st.Type != "SOLID" {
			continue
		}
		w := st.Weight
		if w <= 0 {
			w = n.StrokeWeight
		}
		if w <= 0 {
			w = 1
		}
		if math.Abs(w-1) < 0.01 {
			cls = append(cls, "border")
		} else {
			cls = append(cls, fmt.Sprintf("border-[%spx]", trimFloat(w, 1)))
		}
		cls = append(cls, colorClass("border", st.Color, st.Opacity))
		if len(st.Dashes) > 0 {
			cls = append(cls, "border-dashed")
		}
		break
	}
	return cls
}

func cornerClasses(n *Node) []string {
	if n.Type == "ELLIPSE" && !n.HasMixedCorners {
		return []string{"rounded-full"}
	}
	if n.HasMixedCorners {
		return []string{
			fmt.Sprintf("rounded-tl-[%spx]", trimFloat(n.CornerRadii[0], 1)),
			fmt.Sprintf("rounded-tr-[%spx]", trimFloat(n.CornerRadii[1], 1)),
			fmt.Sprintf("rounded-br-[%spx]", trimFloat(n.CornerRadii[2], 1)),
			fmt.Sprintf("rounded-bl-[%spx]", trimFloat(n.CornerRadii[3], 1)),
		}
	}
	if n.CornerRadius <= 0 {
		return nil
	}
	if n.Width > 0 && n.Height > 0 && n.CornerRadius >= math.Min(n.Width, n.Height)/2 {
		return []string{"rounded-full"}
	}
	return []string{fmt.Sprintf("rounded-[%spx]", trimFloat(n.CornerRadius, 1))}
}

func (c *converter) effectClasses(n *Node) []string {
	var cls []string
	for _, ef := range n.Effects {
		if !ef.Visible {
			continue
		}
		switch ef.Type {
		case "DROP_SHADOW":
			cls = append(cls, fmt.Sprintf("shadow-[%spx_%spx_%spx_%spx_%s]",
				trimFloat(ef.Offset.X, 1), trimFloat(ef.Offset.Y, 1),
				trimFloat(ef.Radius, 1), trimFloat(ef.Spread, 1), ef.Color.RGBACSS()))
		case "INNER_SHADOW":
			cls = append(cls, fmt.Sprintf("inset-shadow-[%spx_%spx_%spx_%spx_%s]",
				trimFloat(ef.Offset.X, 1), trimFloat(ef.Offset.Y, 1),
				trimFloat(ef.Radius, 1), trimFloat(ef.Spread, 1), ef.Color.RGBACSS()))
		case "LAYER_BLUR":
			cls = append(cls, fmt.Sprintf("blur-[%spx]", trimFloat(ef.Radius, 1)))
		case "BACKGROUND_BLUR":
			cls = append(cls, fmt.Sprintf("backdrop-blur-[%spx]", trimFloat(ef.Radius, 1)))
		default:
			c.warn("unsupported_effect", n, fmt.Sprintf("effect type %q skipped", ef.Type))
		}
	}
	return cls
}

func (c *converter) textClasses(n *Node, parent *Node, isRoot bool, st Style) string {
	var cls []string
	cls = append(cls, c.positionAndSizeClasses(n, parent, isRoot)...)
	cls = append(cls, styleClasses(st)...)
	if n.TextTruncation == "ENDING" {
		if n.MaxLines > 1 {
			cls = append(cls, fmt.Sprintf("line-clamp-%d", n.MaxLines))
		} else {
			cls = append(cls, "truncate")
		}
	}
	if n.Opacity < 0.999 {
		cls = append(cls, opacityClass(n.Opacity))
	}
	if math.Abs(n.Rotation) > 0.01 {
		cls = append(cls, fmt.Sprintf("rotate-[%sdeg]", trimFloat(n.Rotation, 1)))
	}
	slices.Sort(cls)
	cls = slices.Compact(cls)
	return strings.Join(cls, " ")
}

func (c *converter) spanClasses(st Style) string {
	cls := styleClasses(st)
	slices.Sort(cls)
	cls = slices.Compact(cls)
	return strings.Join(cls, " ")
}

func styleClasses(st Style) []string {
	var cls []string
	if st.FontSize > 0 {
		cls = append(cls, fmt.Sprintf("text-[%spx]", trimFloat(st.FontSize, 1)))
	}
	if st.FontWeight > 0 {
		cls = append(cls, fontWeightClass(st.FontWeight))
	}
	if st.LineHeightPx > 0 {
		cls = append(cls, fmt.Sprintf("leading-[%spx]", trimFloat(st.LineHeightPx, 1)))
	}
	if math.Abs(st.LetterSpacing) > 0.01 {
		cls = append(cls, fmt.Sprintf("tracking-[%spx]", trimFloat(st.LetterSpacing, 2)))
	}
	switch st.TextAlignH {
	case "CENTER":
		cls = append(cls, "text-center")
	case "RIGHT":
		cls = append(cls, "text-right")
	case "JUSTIFIED":
		cls = append(cls, "text-justify")
	case "LEFT":
		cls = append(cls, "text-left")
	}
	switch st.TextDecoration {
	case "UNDERLINE":
		cls = append(cls, "underline")
	case "STRIKETHROUGH":
		cls = append(cls, "line-through")
	}
	switch st.TextCase {
	case "UPPER":
		cls = append(cls, "uppercase")
	case "LOWER":
		cls = append(cls, "lowercase")
	case "TITLE":
		cls = append(cls, "capitalize")
	}
	if st.FillColor != nil {
		cls = append(cls, colorClass("text", *st.FillColor, 1))
	}
	return cls
}

func (c *converter) checkFontWarning(n *Node, family string) {
	f := strings.TrimSpace(family)
	if f == "" {
		return
	}
	key := strings.ToLower(f)
	if systemSafeFonts[key] || c.warnedFonts[key] {
		return
	}
	c.warnedFonts[key] = true
	c.warn("missing_font", n, fmt.Sprintf("font family %q is not bundled; ensure it is installed or add it under assets/fonts/", f))
}

func (c *converter) resolveTap(n *Node) string {
	for _, rx := range n.Reactions {
		if rx.Trigger != "" && rx.Trigger != "ON_CLICK" && rx.Trigger != "ON_PRESS" {
			continue
		}
		if rx.Transition != nil {
			c.recordMotion(n, rx.Transition)
		}
		switch rx.Action {
		case "BACK", "CLOSE":
			c.report.Interactions++
			return "close"
		case "NAVIGATE", "OVERLAY", "SWAP", "NODE":
			if slug, ok := c.screenNames[rx.DestinationID]; ok && flowfile.ValidDesignName(slug) {
				c.report.Interactions++
				return "open " + slug
			}
		}
	}
	return ""
}

func (c *converter) recordMotion(n *Node, tr *Transition) {
	if tr.Spring != nil || strings.Contains(tr.Easing, "SPRING") {
		mass := 1.0
		stiffness := 200.0
		damping := 20.0
		if tr.Spring != nil {
			if tr.Spring.Mass > 0 {
				mass = tr.Spring.Mass
			}
			if tr.Spring.Stiffness > 0 {
				stiffness = tr.Spring.Stiffness
			}
			if tr.Spring.Damping >= 0 {
				damping = tr.Spring.Damping
			}
		}
		key := fmt.Sprintf("s:%s:%s:%s", trimFloat(mass, 2), trimFloat(stiffness, 2), trimFloat(damping, 2))
		if _, exists := c.motionByKey[key]; exists {
			return
		}
		name := fmt.Sprintf("spring-%d", len(c.motion.Springs)+1)
		c.motionByKey[key] = name
		c.motion.Springs[name] = flowfile.SpringSpec{
			Mass:      mass,
			Stiffness: stiffness,
			Damping:   damping,
		}
		return
	}
	durMs := math.Max(0, math.Round(tr.Duration*1000))
	if durMs == 0 && tr.Bezier == nil {
		return
	}
	bezier := easingToBezier(tr.Easing, tr.Bezier)
	key := fmt.Sprintf("t:%s:%v", trimFloat(durMs, 0), bezier)
	if _, exists := c.motionByKey[key]; exists {
		return
	}
	name := fmt.Sprintf("timing-%d", len(c.motion.Timings)+1)
	c.motionByKey[key] = name
	c.motion.Timings[name] = flowfile.TimingSpec{
		DurationMs: durMs,
		Bezier:     bezier,
	}
}

func easingToBezier(name string, custom *[4]float64) [4]float64 {
	if custom != nil {
		return [4]float64{
			clamp01(custom[0]),
			custom[1],
			clamp01(custom[2]),
			custom[3],
		}
	}
	switch strings.ToUpper(name) {
	case "LINEAR":
		return [4]float64{0, 0, 1, 1}
	case "EASE_IN":
		return [4]float64{0.42, 0, 1, 1}
	case "EASE_OUT":
		return [4]float64{0, 0, 0.58, 1}
	default:
		return [4]float64{0.42, 0, 0.58, 1}
	}
}

func (c *converter) emitVariables() {
	if len(c.doc.VariableCollections) == 0 {
		return
	}
	type varDoc struct {
		Modes     map[string][]string `yaml:"modes,omitempty"`
		Variables map[string]any      `yaml:"variables"`
	}
	out := varDoc{
		Modes:     map[string][]string{},
		Variables: map[string]any{},
	}
	usedVarNames := map[string]bool{}
	usedAxisNames := map[string]bool{"appearance": true, "theme": true}
	usedModeNames := map[string]bool{"light": true, "dark": true, "default": true}

	// Pre-assign stable variable names so alias references resolve across collections.
	for _, col := range c.doc.VariableCollections {
		for _, v := range col.Variables {
			name := sanitizeVarName(v.Name, usedVarNames)
			usedVarNames[name] = true
			if v.ID != "" {
				c.varNameByID[v.ID] = name
			}
		}
	}

	for _, col := range c.doc.VariableCollections {
		if len(col.Variables) == 0 {
			continue
		}
		c.report.VariableCollections++
		modeKey := map[string]string{} // Figma modeID -> Scenra mode name
		hasLight, hasDark := false, false
		var customModes []string
		for _, m := range col.Modes {
			low := strings.ToLower(strings.TrimSpace(m.Name))
			switch low {
			case "light":
				modeKey[m.ID] = "light"
				hasLight = true
			case "dark":
				modeKey[m.ID] = "dark"
				hasDark = true
			default:
				if len(col.Modes) == 1 {
					modeKey[m.ID] = "default"
					continue
				}
				ms := slugify(m.Name)
				if ms == "" || usedModeNames[ms] {
					ms = uniqueKey(ms, "mode", usedModeNames)
				}
				usedModeNames[ms] = true
				modeKey[m.ID] = ms
				customModes = append(customModes, ms)
			}
		}
		if len(customModes) > 0 {
			axisName := slugify(col.Name)
			if axisName == "" || axisName == "appearance" || axisName == "theme" || usedAxisNames[axisName] {
				base := axisName
				if base == "" || base == "appearance" || base == "theme" {
					base = "palette"
				}
				axisName = uniqueKey(base, "axis", usedAxisNames)
			}
			usedAxisNames[axisName] = true
			out.Modes[axisName] = customModes
		}

		for _, v := range col.Variables {
			name := c.varNameByID[v.ID]
			if name == "" {
				name = sanitizeVarName(v.Name, usedVarNames)
				usedVarNames[name] = true
			}
			if len(col.Modes) <= 1 {
				mid := col.DefaultModeID
				if mid == "" && len(col.Modes) == 1 {
					mid = col.Modes[0].ID
				}
				valStr, ok := c.formatVarValue(v.Type, v.ValuesByMode[mid])
				if !ok {
					c.warn("variable_skipped", nil, fmt.Sprintf("variable %q has empty or unresolved value", v.Name))
					continue
				}
				out.Variables[name] = valStr
				c.report.Variables++
				continue
			}

			valMap := map[string]string{}
			defVal, hasDef := "", false
			if col.DefaultModeID != "" {
				defVal, hasDef = c.formatVarValue(v.Type, v.ValuesByMode[col.DefaultModeID])
			}
			for _, m := range col.Modes {
				mk := modeKey[m.ID]
				if mk == "" {
					continue
				}
				s, ok := c.formatVarValue(v.Type, v.ValuesByMode[m.ID])
				if !ok {
					continue
				}
				if !hasDef {
					defVal = s
					hasDef = true
				}
				valMap[mk] = s
			}
			if len(valMap) == 0 {
				continue
			}
			// flowfile forbids non-color variables from differing between light and dark.
			if hasLight && hasDark && v.Type != "COLOR" {
				lv, lok := valMap["light"]
				dv, dok := valMap["dark"]
				if lok && dok && lv != dv {
					c.warn("appearance_non_color_mode", nil, fmt.Sprintf("non-color variable %q differs between light and dark; keeping default value", v.Name))
					out.Variables[name] = defVal
					c.report.Variables++
					continue
				}
			}
			if hasLight && !hasDark && hasDef {
				valMap["dark"] = defVal
			} else if hasDark && !hasLight && hasDef {
				valMap["light"] = defVal
			}
			out.Variables[name] = valMap
			c.report.Variables++
		}
	}
	if len(out.Variables) == 0 {
		return
	}
	if len(out.Modes) == 0 {
		out.Modes = nil
	}
	data, err := yaml.Marshal(out)
	if err != nil {
		c.warn("variables_marshal_failed", nil, err.Error())
		return
	}
	c.files[flowfile.VariablesFile] = data
}

func (c *converter) formatVarValue(varType string, vv VariableValue) (string, bool) {
	if vv.AliasID != "" {
		if target, ok := c.varNameByID[vv.AliasID]; ok {
			return "var(--" + target + ")", true
		}
		return "", false
	}
	switch varType {
	case "COLOR":
		if vv.Color != nil {
			return vv.Color.Hex(), true
		}
	case "FLOAT":
		if vv.Number != nil {
			return trimFloat(*vv.Number, 4) + "px", true
		}
	case "STRING":
		if vv.String != nil && strings.TrimSpace(*vv.String) != "" {
			return *vv.String, true
		}
	case "BOOLEAN":
		if vv.Bool != nil {
			if *vv.Bool {
				return "true", true
			}
			return "false", true
		}
	}
	return "", false
}

func (c *converter) uniqueSlug(raw, fallback string, used map[string]bool) string {
	base := slugify(raw)
	if base == "" {
		base = fallback
	}
	name := base
	for i := 2; used[name] || !flowfile.ValidDesignName(name) || !flowfile.ValidComponentName(name); i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	used[name] = true
	return name
}

func uniqueVariantID(raw string, used map[string]bool) string {
	base := slugify(raw)
	if base == "" {
		base = "variant"
	}
	id := base
	for i := 2; used[id] || !flowfile.ValidID(id); i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	used[id] = true
	return id
}

func uniqueKey(base, fallback string, used map[string]bool) string {
	if base == "" {
		base = fallback
	}
	name := base
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
}

func sanitizeVarName(raw string, used map[string]bool) string {
	s := slugify(raw)
	if s == "" {
		s = "token"
	}
	first := s[0]
	if !(first >= 'a' && first <= 'z' || first >= 'A' && first <= 'Z') {
		s = "v-" + s
	}
	if s == "appearance" || s == "theme" {
		s = "fig-" + s
	}
	name := s
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s-%d", s, i)
	}
	return name
}

func sanitizeAssetStem(raw string) string {
	s := slugify(raw)
	if s == "" {
		return "image"
	}
	return s
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case r == '_' || r == '-' || r == ' ' || r == '/' || r == '.' || r == '=' || r == ',':
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-.")
}

func colorClass(prefix string, col Color, opacity float64) string {
	a := clamp01(col.A * opacity)
	if a >= 0.999 {
		return fmt.Sprintf("%s-[%s]", prefix, col.HexRGB())
	}
	pct := int(math.Round(a * 100))
	return fmt.Sprintf("%s-[%s]/%d", prefix, col.HexRGB(), pct)
}

func opacityClass(op float64) string {
	pct := int(math.Round(clamp01(op) * 100))
	return fmt.Sprintf("opacity-%d", pct)
}

func spacingClass(prefix string, px float64) string {
	if px == 0 {
		return prefix + "-0"
	}
	steps := px / 4
	if math.Abs(steps-math.Round(steps)) < 0.01 && steps >= 0 && steps <= 24 {
		return fmt.Sprintf("%s-%d", prefix, int(math.Round(steps)))
	}
	return fmt.Sprintf("%s-[%spx]", prefix, trimFloat(px, 1))
}

func paddingClasses(top, right, bottom, left float64) []string {
	if top == 0 && right == 0 && bottom == 0 && left == 0 {
		return nil
	}
	if top == right && right == bottom && bottom == left {
		return []string{spacingClass("p", top)}
	}
	var out []string
	if top == bottom && top > 0 {
		out = append(out, spacingClass("py", top))
	} else {
		if top > 0 {
			out = append(out, spacingClass("pt", top))
		}
		if bottom > 0 {
			out = append(out, spacingClass("pb", bottom))
		}
	}
	if left == right && left > 0 {
		out = append(out, spacingClass("px", left))
	} else {
		if left > 0 {
			out = append(out, spacingClass("pl", left))
		}
		if right > 0 {
			out = append(out, spacingClass("pr", right))
		}
	}
	return out
}

func fontWeightClass(w int) string {
	switch {
	case w >= 900:
		return "font-black"
	case w >= 800:
		return "font-extrabold"
	case w >= 700:
		return "font-bold"
	case w >= 600:
		return "font-semibold"
	case w >= 500:
		return "font-medium"
	case w >= 400:
		return "font-normal"
	case w >= 300:
		return "font-light"
	case w >= 200:
		return "font-extralight"
	default:
		return "font-thin"
	}
}

func blendModeClass(mode string) string {
	switch mode {
	case "MULTIPLY":
		return "mix-blend-multiply"
	case "SCREEN":
		return "mix-blend-screen"
	case "OVERLAY":
		return "mix-blend-overlay"
	case "DARKEN":
		return "mix-blend-darken"
	case "LIGHTEN":
		return "mix-blend-lighten"
	case "COLOR_DODGE":
		return "mix-blend-color-dodge"
	case "COLOR_BURN":
		return "mix-blend-color-burn"
	case "HARD_LIGHT":
		return "mix-blend-hard-light"
	case "SOFT_LIGHT":
		return "mix-blend-soft-light"
	case "DIFFERENCE":
		return "mix-blend-difference"
	case "EXCLUSION":
		return "mix-blend-exclusion"
	case "HUE":
		return "mix-blend-hue"
	case "SATURATION":
		return "mix-blend-saturation"
	case "COLOR":
		return "mix-blend-color"
	case "LUMINOSITY":
		return "mix-blend-luminosity"
	default:
		return ""
	}
}

func isVectorNode(n *Node) bool {
	switch n.Type {
	case "VECTOR", "STAR", "POLYGON", "REGULAR_POLYGON", "BOOLEAN_OPERATION", "LINE":
		return true
	case "ELLIPSE":
		return len(n.SVGPaths) > 0
	default:
		return false
	}
}

func firstVisibleImageFill(fills []Fill) *Fill {
	for i := range fills {
		if fills[i].Visible && fills[i].Type == "IMAGE" {
			return &fills[i]
		}
	}
	return nil
}

func firstVisibleSolidFill(fills []Fill) *Fill {
	for i := range fills {
		if fills[i].Visible && fills[i].Type == "SOLID" {
			return &fills[i]
		}
	}
	return nil
}

func hasAbsoluteChildren(n *Node) bool {
	for _, ch := range n.Children {
		if ch.Visible && (ch.LayoutPositioning == "ABSOLUTE" || n.LayoutMode == "NONE") {
			return true
		}
	}
	return false
}

func xmlEscapeSingle(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	out := b.String()
	out = strings.ReplaceAll(out, "&#39;", "&apos;")
	out = strings.ReplaceAll(out, `'`, "&apos;")
	return out
}

func nonEmptyMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
