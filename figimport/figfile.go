package figimport

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
)

// DefaultZstdDecompress is an optional process-wide Zstd decoder hook
// (for example wired to github.com/klauspost/compress/zstd).
var DefaultZstdDecompress func(src []byte) ([]byte, error)

var zstdMagic = []byte{0x28, 0xB5, 0x2F, 0xFD}

// ParseFigFile reads an offline Figma .fig archive (or raw canvas.fig file)
// from disk and decodes it into a Document IR.
func ParseFigFile(filePath string, opts ImportOptions) (*Document, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	base := path.Base(strings.ReplaceAll(filePath, "\\", "/"))
	name := strings.TrimSuffix(base, path.Ext(base))
	return ParseFigBytes(data, name, opts)
}

// ParseFigBytes decodes either a .fig ZIP archive or a raw canvas.fig buffer.
func ParseFigBytes(data []byte, docName string, opts ImportOptions) (*Document, error) {
	doc := &Document{
		Name:          docName,
		Format:        "fig",
		Components:    map[string]*Node{},
		ComponentSets: map[string]*Node{},
		Styles:        map[string]Style{},
		Images:        map[string]ImageAsset{},
	}
	if isZIPMagic(data) {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, fmt.Errorf("open .fig zip archive: %w", err)
		}
		var canvasData []byte
		for _, f := range zr.File {
			clean := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
			switch {
			case clean == "canvas.fig":
				canvasData, err = readZipEntry(f)
				if err != nil {
					return nil, fmt.Errorf("read canvas.fig: %w", err)
				}
			case clean == "meta.json":
				metaData, err := readZipEntry(f)
				if err == nil {
					var meta struct {
						FileName string `json:"file_name"`
					}
					if json.Unmarshal(metaData, &meta) == nil && strings.TrimSpace(meta.FileName) != "" {
						doc.Name = strings.TrimSpace(meta.FileName)
					}
				}
			case strings.HasPrefix(clean, "images/") && !f.FileInfo().IsDir():
				raw, err := readZipEntry(f)
				if err != nil {
					doc.Warnings = append(doc.Warnings, Warning{
						Code:    "image_read_failed",
						Message: fmt.Sprintf("failed to read %s: %v", clean, err),
					})
					continue
				}
				ref := strings.TrimPrefix(clean, "images/")
				if ref == "" {
					continue
				}
				ext := detectImageExt(raw)
				doc.Images[ref] = ImageAsset{Ref: ref, Ext: ext, Data: raw}
			}
		}
		if len(canvasData) == 0 {
			return nil, errors.New(".fig archive does not contain canvas.fig")
		}
		if err := parseCanvasFig(canvasData, doc, opts); err != nil {
			return nil, err
		}
		return doc, nil
	}
	if err := parseCanvasFig(data, doc, opts); err != nil {
		return nil, err
	}
	return doc, nil
}

func isZIPMagic(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	return data[0] == 'P' && data[1] == 'K' &&
		((data[2] == 0x03 && data[3] == 0x04) ||
			(data[2] == 0x05 && data[3] == 0x06) ||
			(data[2] == 0x07 && data[3] == 0x08))
}

func readZipEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func detectImageExt(data []byte) string {
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}):
		return ".png"
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return ".jpg"
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return ".gif"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return ".webp"
	default:
		trimmed := bytes.TrimSpace(data)
		if bytes.HasPrefix(trimmed, []byte("<svg")) || (bytes.HasPrefix(trimmed, []byte("<?xml")) && bytes.Contains(trimmed, []byte("<svg"))) {
			return ".svg"
		}
		return ".png"
	}
}

func parseCanvasFig(data []byte, doc *Document, opts ImportOptions) error {
	if len(data) < 16 {
		return errors.New("canvas.fig is too short")
	}
	prelude := string(data[:8])
	if !strings.HasPrefix(prelude, "fig-") {
		return fmt.Errorf("unexpected canvas.fig prelude %q", prelude)
	}
	doc.Prelude = prelude
	doc.Version = binary.LittleEndian.Uint32(data[8:12])

	var chunks [][]byte
	pos := 12
	for pos+4 <= len(data) {
		n := int(binary.LittleEndian.Uint32(data[pos : pos+4]))
		pos += 4
		if n < 0 || pos+n > len(data) {
			return fmt.Errorf("canvas.fig chunk length %d exceeds buffer at offset %d", n, pos)
		}
		chunks = append(chunks, data[pos:pos+n])
		pos += n
	}
	if len(chunks) < 2 {
		return fmt.Errorf("canvas.fig expected at least 2 chunks (schema + data), got %d", len(chunks))
	}

	schemaBytes, usedZstdSchema, err := decompressFigChunk(chunks[0], opts)
	if err != nil {
		return fmt.Errorf("decompress kiwi schema chunk: %w", err)
	}
	msgBytes, usedZstdMsg, err := decompressFigChunk(chunks[1], opts)
	if err != nil {
		return fmt.Errorf("decompress kiwi message chunk: %w", err)
	}
	doc.ZstdUsed = usedZstdSchema || usedZstdMsg

	schema, err := DecodeSchema(schemaBytes)
	if err != nil {
		return fmt.Errorf("decode kiwi schema: %w", err)
	}
	msg, err := DecodeMessage(schema, "Message", msgBytes)
	if err != nil {
		return fmt.Errorf("decode kiwi message: %w", err)
	}
	return buildDocumentFromKiwi(msg, doc)
}

func decompressFigChunk(chunk []byte, opts ImportOptions) ([]byte, bool, error) {
	if len(chunk) >= 4 && bytes.Equal(chunk[:4], zstdMagic) {
		out, err := decompressZstd(chunk, opts)
		return out, true, err
	}
	if out, err := inflateRaw(chunk); err == nil {
		return out, false, nil
	}
	if out, err := inflateZlib(chunk); err == nil {
		return out, false, nil
	}
	return nil, false, errors.New("chunk is neither valid raw deflate, zlib, nor zstd")
}

func decompressZstd(chunk []byte, opts ImportOptions) ([]byte, error) {
	if opts.ZstdDecompress != nil {
		return opts.ZstdDecompress(chunk)
	}
	if DefaultZstdDecompress != nil {
		return DefaultZstdDecompress(chunk)
	}
	zstdPath, err := exec.LookPath("zstd")
	if err != nil {
		return nil, errors.New("zstd decoder missing: provide ImportOptions.ZstdDecompress or install zstd CLI")
	}
	cmd := exec.Command(zstdPath, "-d", "-c")
	cmd.Stdin = bytes.NewReader(chunk)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("zstd decompression failed: %w (%s)", err, msg)
		}
		return nil, fmt.Errorf("zstd decompression failed: %w", err)
	}
	return stdout.Bytes(), nil
}

func inflateRaw(src []byte) ([]byte, error) {
	r := flate.NewReader(bytes.NewReader(src))
	defer r.Close()
	return io.ReadAll(r)
}

func inflateZlib(src []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

type kiwiNodeEntry struct {
	node      *Node
	parentID  string
	parentPos string
}

func buildDocumentFromKiwi(msg *KiwiValue, doc *Document) error {
	blobs := decodeBlobs(msg)
	nodeChanges := msg.Array("nodeChanges")
	entries := make(map[string]*kiwiNodeEntry, len(nodeChanges))
	var order []string
	var docRootID string
	var varSets []*KiwiValue
	var varNodes []*KiwiValue

	for _, nc := range nodeChanges {
		id := formatGUID(nc.Object("guid"))
		if id == "" {
			continue
		}
		nodeType := strings.ToUpper(nc.String("type"))
		switch nodeType {
		case "VARIABLE_SET":
			varSets = append(varSets, nc)
			continue
		case "VARIABLE":
			varNodes = append(varNodes, nc)
			continue
		}
		if phase := strings.ToUpper(nc.String("phase")); phase == "REMOVED" {
			continue
		}
		node := kiwiNodeToIR(nc, id, nodeType, blobs)
		parentIdx := nc.Object("parentIndex")
		parentID := ""
		parentPos := ""
		if parentIdx != nil {
			parentID = formatGUID(parentIdx.Object("guid"))
			parentPos = parentIdx.String("position")
		}
		node.ParentID = parentID
		entries[id] = &kiwiNodeEntry{node: node, parentID: parentID, parentPos: parentPos}
		order = append(order, id)
		if nodeType == "DOCUMENT" && docRootID == "" {
			docRootID = id
		}
		if nodeType == "COMPONENT" {
			doc.Components[node.ID] = node
			if node.Key != "" {
				doc.Components[node.Key] = node
			}
		} else if nodeType == "COMPONENT_SET" {
			doc.ComponentSets[node.ID] = node
			if node.Key != "" {
				doc.ComponentSets[node.Key] = node
			}
		}
	}

	childrenByParent := make(map[string][]*kiwiNodeEntry, len(entries))
	for _, id := range order {
		e := entries[id]
		if e.parentID != "" {
			childrenByParent[e.parentID] = append(childrenByParent[e.parentID], e)
		}
	}
	for parentID, children := range childrenByParent {
		slices.SortFunc(children, func(a, b *kiwiNodeEntry) int {
			if a.parentPos < b.parentPos {
				return -1
			}
			if a.parentPos > b.parentPos {
				return 1
			}
			if a.node.ID < b.node.ID {
				return -1
			}
			if a.node.ID > b.node.ID {
				return 1
			}
			return 0
		})
		parent, ok := entries[parentID]
		if !ok {
			continue
		}
		parent.node.Children = make([]*Node, len(children))
		for i, c := range children {
			parent.node.Children[i] = c.node
			if parent.node.Type == "COMPONENT_SET" && c.node.Type == "COMPONENT" {
				c.node.ComponentSetID = parent.node.ID
			}
		}
	}

	if docRootID != "" {
		root := entries[docRootID].node
		for _, child := range root.Children {
			if child.Type == "CANVAS" {
				doc.Pages = append(doc.Pages, child)
			}
		}
	}
	if len(doc.Pages) == 0 {
		for _, id := range order {
			if entries[id].node.Type == "CANVAS" {
				doc.Pages = append(doc.Pages, entries[id].node)
			}
		}
	}
	if len(doc.Pages) == 0 {
		// Synthesize a single page from top-level orphan frames.
		page := &Node{ID: "0:1", Name: "Page 1", Type: "CANVAS", Visible: true, Opacity: 1}
		for _, id := range order {
			e := entries[id]
			if e.parentID == "" || entries[e.parentID] == nil {
				if e.node.Type != "DOCUMENT" {
					page.Children = append(page.Children, e.node)
				}
			}
		}
		if len(page.Children) > 0 {
			doc.Pages = append(doc.Pages, page)
		}
	}

	doc.VariableCollections = decodeKiwiVariables(varSets, varNodes)
	return nil
}

func formatGUID(g *KiwiValue) string {
	if g == nil {
		return ""
	}
	s, sok := g.Uint("sessionID")
	l, lok := g.Uint("localID")
	if !sok && !lok {
		return ""
	}
	return fmt.Sprintf("%d:%d", s, l)
}

func readKiwiID(v *KiwiValue, key string) string {
	if v == nil {
		return ""
	}
	if s := v.String(key); s != "" {
		return s
	}
	if obj := v.Object(key); obj != nil {
		if id := formatGUID(obj); id != "" {
			return id
		}
		if obj.Has("guid") {
			return formatGUID(obj.Object("guid"))
		}
	}
	return ""
}

func decodeBlobs(msg *KiwiValue) [][]byte {
	items := msg.Array("blobs")
	if len(items) == 0 {
		return nil
	}
	out := make([][]byte, len(items))
	for i, b := range items {
		if b != nil {
			out[i] = b.Bytes("bytes")
		}
	}
	return out
}

func kiwiNodeToIR(nc *KiwiValue, id, nodeType string, blobs [][]byte) *Node {
	visible := true
	if nc.Has("visible") {
		visible = nc.Bool("visible")
	}
	opacity := 1.0
	if op, ok := nc.Float("opacity"); ok {
		opacity = op
	}
	clips := false
	if nc.Has("clipsContent") {
		clips = nc.Bool("clipsContent")
	} else if nc.Has("frameMaskDisabled") {
		clips = !nc.Bool("frameMaskDisabled")
	}
	n := &Node{
		ID:                id,
		Key:               nc.String("componentKey"),
		Name:              nc.String("name"),
		Type:              nodeType,
		Visible:           visible,
		Opacity:           opacity,
		BlendMode:         strings.ToUpper(nc.String("blendMode")),
		ClipsContent:      clips,
		LayoutMode:        mapKiwiLayoutMode(nc.String("stackMode")),
		LayoutWrap:        mapKiwiWrap(nc.String("stackWrap")),
		PrimaryAxisAlign:  mapKiwiPrimaryAlign(nc.String("stackPrimaryAlignItems")),
		CounterAxisAlign:  mapKiwiCounterAlign(nc.String("stackCounterAlignItems")),
		LayoutPositioning: mapKiwiPositioning(nc.String("stackPositioning")),
		CornerRadius:      floatOrZero(nc, "cornerRadius"),
		StrokeWeight:      floatOrZero(nc, "strokeWeight"),
		StrokeAlign:       strings.ToUpper(nc.String("strokeAlign")),
		TextAutoResize:    strings.ToUpper(nc.String("textAutoResize")),
		TextTruncation:    strings.ToUpper(nc.String("textTruncation")),
	}
	if ml, ok := nc.Int("maxLines"); ok && ml > 0 {
		n.MaxLines = int(ml)
	}
	if n.Key == "" {
		n.Key = nc.String("key")
	}
	if sz := nc.Object("size"); sz != nil {
		n.Width = floatOrZero(sz, "x")
		n.Height = floatOrZero(sz, "y")
	}
	if tf := nc.Object("transform"); tf != nil {
		n.X = floatOrZero(tf, "m02")
		n.Y = floatOrZero(tf, "m12")
		m00 := floatOrZero(tf, "m00")
		m10 := floatOrZero(tf, "m10")
		if m00 != 0 || m10 != 0 {
			n.Rotation = math.Atan2(m10, m00) * 180 / math.Pi
		}
	}
	n.ItemSpacing = floatOrZero(nc, "stackSpacing")
	n.CounterSpacing = floatOrZero(nc, "stackCounterSpacing")
	hPad := floatOrZero(nc, "stackHorizontalPadding")
	vPad := floatOrZero(nc, "stackVerticalPadding")
	n.PaddingTop = floatDefault(nc, "stackPaddingTop", vPad)
	n.PaddingLeft = floatDefault(nc, "stackPaddingLeft", hPad)
	n.PaddingRight = floatDefault(nc, "stackPaddingRight", hPad)
	n.PaddingBottom = floatDefault(nc, "stackPaddingBottom", vPad)

	// Map primary/counter sizing onto horizontal/vertical axes.
	pSize := mapKiwiSizing(nc.String("stackPrimarySizing"))
	cSize := mapKiwiSizing(nc.String("stackCounterSizing"))
	if n.LayoutMode == "HORIZONTAL" {
		n.SizingHorizontal = pSize
		n.SizingVertical = cSize
	} else if n.LayoutMode == "VERTICAL" {
		n.SizingVertical = pSize
		n.SizingHorizontal = cSize
	}
	if grow, ok := nc.Float("stackChildPrimaryGrow"); ok && grow > 0 {
		// Parent layout direction resolves main axis fill during Convert; mark sentinel.
		if n.SizingHorizontal == "" {
			n.SizingHorizontal = "FILL_MAIN"
		}
	}
	if strings.ToUpper(nc.String("stackChildAlignSelf")) == "STRETCH" {
		if n.SizingVertical == "" {
			n.SizingVertical = "FILL_CROSS"
		}
	}
	if nc.Has("rectangleCornerRadiiIndependent") && nc.Bool("rectangleCornerRadiiIndependent") ||
		nc.Has("rectangleTopLeftCornerRadius") || nc.Has("rectangleTopRightCornerRadius") ||
		nc.Has("rectangleBottomRightCornerRadius") || nc.Has("rectangleBottomLeftCornerRadius") {
		n.CornerRadii = [4]float64{
			floatDefault(nc, "rectangleTopLeftCornerRadius", n.CornerRadius),
			floatDefault(nc, "rectangleTopRightCornerRadius", n.CornerRadius),
			floatDefault(nc, "rectangleBottomRightCornerRadius", n.CornerRadius),
			floatDefault(nc, "rectangleBottomLeftCornerRadius", n.CornerRadius),
		}
		if n.CornerRadii[0] != n.CornerRadii[1] || n.CornerRadii[1] != n.CornerRadii[2] || n.CornerRadii[2] != n.CornerRadii[3] {
			n.HasMixedCorners = true
		}
	}

	for _, p := range nc.Array("fillPaints") {
		n.Fills = append(n.Fills, kiwiPaintToFill(p))
	}
	for _, p := range nc.Array("strokePaints") {
		n.Strokes = append(n.Strokes, Stroke{
			Fill:   kiwiPaintToFill(p),
			Weight: n.StrokeWeight,
			Align:  n.StrokeAlign,
			Dashes: n.StrokeDashes,
		})
	}
	for _, dv := range nc.Array("dashPattern") {
		if f, ok := asFloat64(dv.Raw); ok {
			n.StrokeDashes = append(n.StrokeDashes, f)
		}
	}
	for i := range n.Strokes {
		n.Strokes[i].Dashes = n.StrokeDashes
	}
	for _, ef := range nc.Array("effects") {
		n.Effects = append(n.Effects, kiwiEffectToIR(ef))
	}

	if nodeType == "TEXT" || nc.Has("textData") {
		decodeKiwiText(nc, n)
	}
	decodeKiwiGeometry(nc, n, blobs)

	if sd := nc.Object("symbolData"); sd != nil {
		n.ComponentID = formatGUID(sd.Object("symbolID"))
		n.ComponentKey = sd.String("componentKey")
		for _, ov := range sd.Array("symbolOverrides") {
			o := NodeOverride{}
			if gp := ov.Object("guidPath"); gp != nil {
				guids := gp.Array("guids")
				if len(guids) > 0 {
					o.ID = formatGUID(guids[len(guids)-1])
				}
			}
			if td := ov.Object("textData"); td != nil && td.Has("characters") {
				o.Text = td.String("characters")
				o.HasText = true
			}
			if ov.Has("visible") {
				v := ov.Bool("visible")
				o.Visible = &v
			}
			if fps := ov.Array("fillPaints"); len(fps) > 0 {
				f := kiwiPaintToFill(fps[0])
				o.Fill = &f
			}
			if o.ID != "" && (o.HasText || o.Visible != nil || o.Fill != nil) {
				n.Overrides = append(n.Overrides, o)
			}
		}
	}

	for _, rx := range nc.Array("prototypeInteractions") {
		n.Reactions = append(n.Reactions, kiwiReactionsToIR(rx)...)
	}
	return n
}

func kiwiPaintToFill(p *KiwiValue) Fill {
	if p == nil {
		return Fill{}
	}
	visible := true
	if p.Has("visible") {
		visible = p.Bool("visible")
	}
	opacity := 1.0
	if op, ok := p.Float("opacity"); ok {
		opacity = op
	}
	f := Fill{
		Type:      strings.ToUpper(p.String("type")),
		Visible:   visible,
		Opacity:   opacity,
		Color:     kiwiColor(p.Object("color")),
		BlendMode: strings.ToUpper(p.String("blendMode")),
		ScaleMode: strings.ToUpper(p.String("imageScaleMode")),
	}
	for _, st := range p.Array("stops") {
		f.GradientStops = append(f.GradientStops, GradientStop{
			Position: floatOrZero(st, "position"),
			Color:    kiwiColor(st.Object("color")),
		})
	}
	if tf := p.Object("transform"); tf != nil {
		f.GradientHandles = gradientHandlesFromMatrix(tf)
	}
	if img := p.Object("image"); img != nil {
		if h := img.Bytes("hash"); len(h) > 0 {
			f.ImageRef = hex.EncodeToString(h)
		} else if s := img.String("hash"); s != "" {
			f.ImageRef = s
		}
	}
	return f
}

func gradientHandlesFromMatrix(tf *KiwiValue) []Point {
	m00 := floatOrZero(tf, "m00")
	m01 := floatOrZero(tf, "m01")
	m02 := floatOrZero(tf, "m02")
	m10 := floatOrZero(tf, "m10")
	m11 := floatOrZero(tf, "m11")
	m12 := floatOrZero(tf, "m12")
	det := m00*m11 - m01*m10
	if math.Abs(det) < 1e-9 {
		return nil
	}
	inv := func(x, y float64) Point {
		dx := x - m02
		dy := y - m12
		return Point{
			X: (m11*dx - m01*dy) / det,
			Y: (-m10*dx + m00*dy) / det,
		}
	}
	return []Point{inv(0, 0.5), inv(1, 0.5), inv(0, 1)}
}

func kiwiColor(c *KiwiValue) Color {
	if c == nil {
		return Color{A: 1}
	}
	a := 1.0
	if av, ok := c.Float("a"); ok {
		a = av
	}
	return Color{
		R: floatOrZero(c, "r"),
		G: floatOrZero(c, "g"),
		B: floatOrZero(c, "b"),
		A: a,
	}
}

func kiwiEffectToIR(ef *KiwiValue) Effect {
	if ef == nil {
		return Effect{}
	}
	visible := true
	if ef.Has("visible") {
		visible = ef.Bool("visible")
	}
	var offset Point
	if off := ef.Object("offset"); off != nil {
		offset = Point{X: floatOrZero(off, "x"), Y: floatOrZero(off, "y")}
	}
	return Effect{
		Type:    strings.ToUpper(ef.String("type")),
		Visible: visible,
		Color:   kiwiColor(ef.Object("color")),
		Offset:  offset,
		Radius:  floatOrZero(ef, "radius"),
		Spread:  floatOrZero(ef, "spread"),
	}
}

func decodeKiwiText(nc *KiwiValue, n *Node) {
	baseStyle := kiwiStyleFromObj(nc)
	if len(n.Fills) > 0 && n.Fills[0].Visible && n.Fills[0].Type == "SOLID" {
		c := n.Fills[0].Color
		c.A = n.Fills[0].EffectiveAlpha()
		baseStyle.FillColor = &c
	}
	n.TextStyle = baseStyle

	td := nc.Object("textData")
	if td == nil {
		return
	}
	n.Text = td.String("characters")
	styleIDsRaw := td.Array("characterStyleIDs")
	if len(styleIDsRaw) == 0 || n.Text == "" {
		return
	}
	table := map[uint64]Style{}
	for _, entry := range td.Array("styleOverrideTable") {
		sid, ok := entry.Uint("styleID")
		if !ok {
			continue
		}
		st := kiwiStyleFromObj(entry)
		if fps := entry.Array("fillPaints"); len(fps) > 0 {
			f := kiwiPaintToFill(fps[0])
			if f.Visible && f.Type == "SOLID" {
				c := f.Color
				c.A = f.EffectiveAlpha()
				st.FillColor = &c
			}
		}
		table[sid] = st
	}
	if len(table) == 0 {
		return
	}
	runes := []rune(n.Text)
	limit := min(len(runes), len(styleIDsRaw))
	start := 0
	curID, _ := asUint64(styleIDsRaw[0].Raw)
	for i := 1; i <= len(runes); i++ {
		var nextID uint64
		if i < limit {
			nextID, _ = asUint64(styleIDsRaw[i].Raw)
		} else if i < len(runes) {
			nextID = 0
		}
		if i == len(runes) || nextID != curID {
			chunk := string(runes[start:i])
			st, has := table[curID]
			n.TextRuns = append(n.TextRuns, TextRun{Text: chunk, Style: st, HasStyle: has && curID != 0})
			start = i
			curID = nextID
		}
	}
	if len(n.TextRuns) <= 1 && (len(n.TextRuns) == 0 || !n.TextRuns[0].HasStyle) {
		n.TextRuns = nil
	}
}

func kiwiStyleFromObj(obj *KiwiValue) Style {
	st := Style{
		FontSize:       floatOrZero(obj, "fontSize"),
		TextAlignH:     strings.ToUpper(obj.String("textAlignHorizontal")),
		TextAlignV:     strings.ToUpper(obj.String("textAlignVertical")),
		TextDecoration: strings.ToUpper(obj.String("textDecoration")),
		TextCase:       strings.ToUpper(obj.String("textCase")),
	}
	if fn := obj.Object("fontName"); fn != nil {
		st.FontFamily = fn.String("family")
		st.FontStyle = fn.String("style")
		st.FontWeight = inferFontWeight(st.FontStyle)
	}
	if w, ok := obj.Int("fontWeight"); ok && w > 0 {
		st.FontWeight = int(w)
	}
	if lh := obj.Object("lineHeight"); lh != nil {
		val := floatOrZero(lh, "value")
		unit := strings.ToUpper(lh.String("units"))
		st.LineHeightUnit = unit
		switch unit {
		case "PIXELS":
			st.LineHeightPx = val
		case "PERCENT":
			if st.FontSize > 0 {
				st.LineHeightPx = st.FontSize * val / 100
			}
		}
	}
	if ls := obj.Object("letterSpacing"); ls != nil {
		val := floatOrZero(ls, "value")
		unit := strings.ToUpper(ls.String("units"))
		if unit == "PERCENT" && st.FontSize > 0 {
			st.LetterSpacing = st.FontSize * val / 100
		} else {
			st.LetterSpacing = val
		}
	}
	return st
}

func inferFontWeight(style string) int {
	s := strings.ToLower(style)
	switch {
	case strings.Contains(s, "black"), strings.Contains(s, "heavy"):
		return 900
	case strings.Contains(s, "extrabold"), strings.Contains(s, "extra bold"), strings.Contains(s, "ultrabold"):
		return 800
	case strings.Contains(s, "semibold"), strings.Contains(s, "semi bold"), strings.Contains(s, "demibold"):
		return 600
	case strings.Contains(s, "bold"):
		return 700
	case strings.Contains(s, "medium"):
		return 500
	case strings.Contains(s, "extralight"), strings.Contains(s, "extra light"), strings.Contains(s, "ultralight"):
		return 200
	case strings.Contains(s, "light"):
		return 300
	case strings.Contains(s, "thin"), strings.Contains(s, "hairline"):
		return 100
	default:
		return 400
	}
}

func decodeKiwiGeometry(nc *KiwiValue, n *Node, blobs [][]byte) {
	for _, g := range nc.Array("fillGeometry") {
		idx, ok := g.Uint("commandsBlob")
		if !ok || int(idx) >= len(blobs) {
			continue
		}
		d := decodeCommandsBlob(blobs[idx])
		if d == "" {
			continue
		}
		var fill *Fill
		if len(n.Fills) > 0 {
			f := n.Fills[0]
			fill = &f
		}
		n.SVGPaths = append(n.SVGPaths, SVGPath{
			D:           d,
			WindingRule: strings.ToUpper(g.String("windingRule")),
			Fill:        fill,
		})
	}
	for _, g := range nc.Array("strokeGeometry") {
		idx, ok := g.Uint("commandsBlob")
		if !ok || int(idx) >= len(blobs) {
			continue
		}
		d := decodeCommandsBlob(blobs[idx])
		if d == "" {
			continue
		}
		var fill *Fill
		if len(n.Strokes) > 0 {
			f := n.Strokes[0].Fill
			fill = &f
		}
		n.SVGPaths = append(n.SVGPaths, SVGPath{
			D:           d,
			WindingRule: strings.ToUpper(g.String("windingRule")),
			Fill:        fill,
		})
	}
}

// decodeCommandsBlob converts Figma's binary vector commands stream to an SVG path d string.
func decodeCommandsBlob(blob []byte) string {
	var b strings.Builder
	readF32 := func(pos int) (float32, bool) {
		if pos+4 > len(blob) {
			return 0, false
		}
		bits := binary.LittleEndian.Uint32(blob[pos : pos+4])
		return math.Float32frombits(bits), true
	}
	pos := 0
	for pos < len(blob) {
		cmd := blob[pos]
		pos++
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		switch cmd {
		case 0: // CLOSE
			b.WriteByte('Z')
		case 1: // MOVE_TO
			x, ok1 := readF32(pos)
			y, ok2 := readF32(pos + 4)
			if !ok1 || !ok2 {
				return strings.TrimSpace(b.String())
			}
			pos += 8
			fmt.Fprintf(&b, "M%s %s", trimFloat(float64(x), 3), trimFloat(float64(y), 3))
		case 2: // LINE_TO
			x, ok1 := readF32(pos)
			y, ok2 := readF32(pos + 4)
			if !ok1 || !ok2 {
				return strings.TrimSpace(b.String())
			}
			pos += 8
			fmt.Fprintf(&b, "L%s %s", trimFloat(float64(x), 3), trimFloat(float64(y), 3))
		case 3: // QUAD_TO
			cx, ok1 := readF32(pos)
			cy, ok2 := readF32(pos + 4)
			x, ok3 := readF32(pos + 8)
			y, ok4 := readF32(pos + 12)
			if !ok1 || !ok2 || !ok3 || !ok4 {
				return strings.TrimSpace(b.String())
			}
			pos += 16
			fmt.Fprintf(&b, "Q%s %s %s %s",
				trimFloat(float64(cx), 3), trimFloat(float64(cy), 3),
				trimFloat(float64(x), 3), trimFloat(float64(y), 3))
		case 4: // CUBIC_TO
			cx1, ok1 := readF32(pos)
			cy1, ok2 := readF32(pos + 4)
			cx2, ok3 := readF32(pos + 8)
			cy2, ok4 := readF32(pos + 12)
			x, ok5 := readF32(pos + 16)
			y, ok6 := readF32(pos + 20)
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
				return strings.TrimSpace(b.String())
			}
			pos += 24
			fmt.Fprintf(&b, "C%s %s %s %s %s %s",
				trimFloat(float64(cx1), 3), trimFloat(float64(cy1), 3),
				trimFloat(float64(cx2), 3), trimFloat(float64(cy2), 3),
				trimFloat(float64(x), 3), trimFloat(float64(y), 3))
		default:
			return strings.TrimSpace(b.String())
		}
	}
	return strings.TrimSpace(b.String())
}

func kiwiReactionsToIR(rx *KiwiValue) []Reaction {
	if rx == nil {
		return nil
	}
	trigger := ""
	if tr := rx.Object("event"); tr != nil {
		trigger = strings.ToUpper(tr.String("interactionType"))
	} else {
		trigger = strings.ToUpper(rx.String("interactionType"))
	}
	actions := rx.Array("actions")
	if len(actions) == 0 {
		if a := rx.Object("action"); a != nil {
			actions = []*KiwiValue{a}
		}
	}
	var out []Reaction
	for _, a := range actions {
		r := Reaction{
			Trigger:       trigger,
			Action:        strings.ToUpper(a.String("navigationType")),
			DestinationID: formatGUID(a.Object("transitionNodeID")),
		}
		if r.Action == "" {
			r.Action = strings.ToUpper(a.String("connectionType"))
		}
		if r.DestinationID == "" {
			r.DestinationID = readKiwiID(a, "destinationId")
		}
		dur, hasDur := a.Float("transitionDuration")
		tType := strings.ToUpper(a.String("transitionType"))
		ease := strings.ToUpper(a.String("easingType"))
		if hasDur || tType != "" || ease != "" {
			tr := &Transition{Type: tType, Duration: dur, Easing: ease}
			if ef := a.Object("easingFunction"); ef != nil {
				if strings.Contains(ease, "SPRING") {
					tr.Spring = &SpringParams{
						Mass:      floatDefault(ef, "m00", 1),
						Stiffness: floatDefault(ef, "m01", 200),
						Damping:   floatDefault(ef, "m10", 20),
					}
				} else if x1, ok1 := ef.Float("m00"); ok1 {
					tr.Bezier = &[4]float64{
						x1,
						floatOrZero(ef, "m01"),
						floatOrZero(ef, "m10"),
						floatOrZero(ef, "m11"),
					}
				}
			}
			r.Transition = tr
		}
		out = append(out, r)
	}
	return out
}

func decodeKiwiVariables(varSets, varNodes []*KiwiValue) []VariableCollection {
	byID := make(map[string]*VariableCollection, len(varSets))
	order := make([]string, 0, len(varSets))
	for _, vs := range varSets {
		id := formatGUID(vs.Object("guid"))
		if id == "" {
			continue
		}
		col := &VariableCollection{
			ID:            id,
			Name:          vs.String("name"),
			DefaultModeID: readKiwiID(vs, "defaultVariableModeID"),
		}
		for _, m := range vs.Array("variableSetModes") {
			mid := readKiwiID(m, "id")
			if mid == "" {
				continue
			}
			col.Modes = append(col.Modes, VariableMode{
				ID:   mid,
				Name: m.String("name"),
			})
		}
		if col.DefaultModeID == "" && len(col.Modes) > 0 {
			col.DefaultModeID = col.Modes[0].ID
		}
		byID[id] = col
		order = append(order, id)
	}

	for _, vn := range varNodes {
		setID := readKiwiID(vn, "variableSetID")
		col, ok := byID[setID]
		if !ok {
			continue
		}
		v := Variable{
			ID:           formatGUID(vn.Object("guid")),
			Name:         vn.String("name"),
			Type:         strings.ToUpper(vn.String("variableResolvedType")),
			Description:  vn.String("description"),
			ValuesByMode: map[string]VariableValue{},
		}
		if vData := vn.Object("variableDataValues"); vData != nil {
			for _, entry := range vData.Array("entries") {
				mid := readKiwiID(entry, "modeID")
				data := entry.Object("variableData")
				if mid == "" || data == nil {
					continue
				}
				v.ValuesByMode[mid] = decodeKiwiVarValue(data)
			}
		}
		col.Variables = append(col.Variables, v)
	}

	out := make([]VariableCollection, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	return out
}

func decodeKiwiVarValue(data *KiwiValue) VariableValue {
	val := data.Object("value")
	if val == nil {
		return VariableValue{}
	}
	if alias := val.Object("alias"); alias != nil {
		if id := readKiwiID(alias, "assetRef"); id != "" {
			return VariableValue{AliasID: id}
		}
		if id := formatGUID(alias.Object("guid")); id != "" {
			return VariableValue{AliasID: id}
		}
	}
	switch strings.ToUpper(data.String("dataType")) {
	case "COLOR":
		c := kiwiColor(val.Object("colorValue"))
		return VariableValue{Color: &c}
	case "FLOAT":
		f := floatOrZero(val, "floatValue")
		return VariableValue{Number: &f}
	case "STRING":
		s := val.String("textValue")
		return VariableValue{String: &s}
	case "BOOLEAN":
		b := val.Bool("boolValue")
		return VariableValue{Bool: &b}
	default:
		if val.Has("colorValue") {
			c := kiwiColor(val.Object("colorValue"))
			return VariableValue{Color: &c}
		}
		if f, ok := val.Float("floatValue"); ok {
			return VariableValue{Number: &f}
		}
		if val.Has("textValue") {
			s := val.String("textValue")
			return VariableValue{String: &s}
		}
		if val.Has("boolValue") {
			b := val.Bool("boolValue")
			return VariableValue{Bool: &b}
		}
		return VariableValue{}
	}
}

func floatOrZero(v *KiwiValue, key string) float64 {
	if v == nil {
		return 0
	}
	f, _ := v.Float(key)
	return f
}

func floatDefault(v *KiwiValue, key string, def float64) float64 {
	if v == nil {
		return def
	}
	if f, ok := v.Float(key); ok {
		return f
	}
	return def
}

func mapKiwiLayoutMode(s string) string {
	switch strings.ToUpper(s) {
	case "HORIZONTAL":
		return "HORIZONTAL"
	case "VERTICAL":
		return "VERTICAL"
	default:
		return "NONE"
	}
}

func mapKiwiWrap(s string) string {
	if strings.ToUpper(s) == "WRAP" {
		return "WRAP"
	}
	return "NO_WRAP"
}

func mapKiwiPrimaryAlign(s string) string {
	switch strings.ToUpper(s) {
	case "CENTER":
		return "CENTER"
	case "MAX":
		return "MAX"
	case "SPACE_EVENLY", "SPACE_BETWEEN":
		return "SPACE_BETWEEN"
	default:
		return "MIN"
	}
}

func mapKiwiCounterAlign(s string) string {
	switch strings.ToUpper(s) {
	case "CENTER":
		return "CENTER"
	case "MAX":
		return "MAX"
	case "BASELINE":
		return "BASELINE"
	default:
		return "MIN"
	}
}

func mapKiwiSizing(s string) string {
	switch strings.ToUpper(s) {
	case "RESIZE_TO_FIT", "RESIZE_TO_FIT_WITH_IMPLICIT_SIZE", "HUG":
		return "HUG"
	case "FILL", "FILL_CONTAINER":
		return "FILL"
	case "FIXED":
		return "FIXED"
	default:
		return ""
	}
}

func mapKiwiPositioning(s string) string {
	if strings.ToUpper(s) == "ABSOLUTE" {
		return "ABSOLUTE"
	}
	return "AUTO"
}
