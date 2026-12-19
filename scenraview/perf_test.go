package scenraview

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func encodeAnimatedTestGIF(t *testing.T, w, h, frames int) []byte {
	t.Helper()
	pal := color.Palette{
		color.RGBA{R: 220, G: 40, B: 40, A: 255},
		color.RGBA{R: 40, G: 180, B: 60, A: 255},
	}
	g := &gif.GIF{}
	for i := range frames {
		img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		ci := uint8(i % len(pal))
		for j := range img.Pix {
			img.Pix[j] = ci
		}
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, 4)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatalf("gif.EncodeAll: %v", err)
	}
	return buf.Bytes()
}

func TestLazyAssetBlobSkipsUnreferencedFilesAndPreservesSliceIdentity(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel string, data []byte) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("main.scenra", []byte("design\nimage \"Hero\" src=\"assets/hero.png\" class=\"w-32 h-24\"\n"))
	mustWrite("assets/hero.png", encodeTestPNG(t, 64, 48))
	for i := 1; i <= 5; i++ {
		mustWrite(fmt.Sprintf("assets/models/hero/turntable/frame_%03d.png", i), encodeTestPNG(t, 128, 96))
	}

	_, _, pics, cache, _, _ := scan(dir, nil)
	hero := pics["assets/hero.png"]
	frame1 := pics["assets/models/hero/turntable/frame_001.png"]
	if !hero.present() || !frame1.present() {
		t.Fatalf("expected scanned assets to be present")
	}
	if hero.blob == nil || hero.blob.data != nil {
		t.Fatalf("expected hero.png to remain unloaded before first read")
	}
	if frame1.blob == nil || frame1.blob.data != nil {
		t.Fatalf("expected unreferenced turntable frame to remain unloaded")
	}

	b1 := hero.bytes()
	if len(b1) == 0 {
		t.Fatalf("expected hero.png bytes to load on demand")
	}
	if frame1.blob.data != nil {
		t.Fatalf("reading hero.png must not load unreferenced turntable frames")
	}

	_, _, pics2, _, _, _ := scan(dir, cache)
	b2 := pics2["assets/hero.png"].bytes()
	if &b1[0] != &b2[0] {
		t.Fatalf("rescan did not preserve byte slice identity for unchanged asset")
	}
	if pics2["assets/models/hero/turntable/frame_001.png"].blob.data != nil {
		t.Fatalf("rescan must not load unreferenced turntable frames")
	}
}

func TestReadFolderReusesScanCacheAndPreservesAssetIdentity(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets", "models", "hero", "turntable"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.scenra"), []byte("design\nimage \"Hero\" src=\"assets/hero.png\" class=\"w-32 h-24\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "hero.png"), encodeTestPNG(t, 64, 48), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "models", "hero", "turntable", "frame_001.png"), encodeTestPNG(t, 64, 48), 0o644); err != nil {
		t.Fatal(err)
	}

	var e *Editor
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		e = New(cx, Options{Folder: dir})
		return Workspace{e}
	})
	app.WaitUntil(5*time.Second, func() bool {
		return e.assets.GetUntracked()["assets/hero.png"].present()
	})

	var firstPtr *byte
	var secondPtr *byte
	var frameLoaded bool
	app.Post(func() {
		b1 := e.assets.GetUntracked()["assets/hero.png"].bytes()
		firstPtr = &b1[0]
		_, _, _, pics := e.readFolder(dir)
		b2 := pics["assets/hero.png"].bytes()
		secondPtr = &b2[0]
		frameLoaded = pics["assets/models/hero/turntable/frame_001.png"].blob.data != nil
	})
	app.Settle()

	if firstPtr == nil || firstPtr != secondPtr {
		t.Fatalf("readFolder did not preserve asset byte slice identity")
	}
	if frameLoaded {
		t.Fatalf("readFolder unexpectedly loaded unreferenced turntable frame bytes")
	}
}

func TestUnrelatedAssetChurnDoesNotInvalidateDesignLook(t *testing.T) {
	f, err := flowfile.Parse("design\nuse card\nimage \"Hero\" src=\"assets/hero.gif\" class=\"w-40 h-32\"\n")
	if err != nil {
		t.Fatal(err)
	}
	cardPart := flowfile.Part{
		Path: "components/card.scenra",
		UI: []flowfile.Element{
			{Kind: "image", Attrs: map[string]string{"src": "assets/card.png"}},
		},
		Variants: []flowfile.Variant{
			{ID: "alt", Attrs: map[string]string{"img.src": "assets/card-alt.png"}},
		},
	}
	unusedPart := flowfile.Part{
		Path: "components/unused.scenra",
		UI:   []flowfile.Element{{Kind: "text", Text: "v1"}},
	}
	partsA := components{"card": cardPart, "unused": unusedPart}
	t0 := time.Unix(1000, 0)
	t1 := time.Unix(2000, 0)
	assetsA := assets{
		"assets/hero.gif":     {stamp: stamp{size: 100, mod: t0}},
		"assets/card.png":     {stamp: stamp{size: 50, mod: t0}},
		"assets/card-alt.png": {stamp: stamp{size: 60, mod: t0}},
	}
	dsA := designs{"other": {Kind: flowfile.Design}}

	makeLook := func(parts components, pics assets, ds designs) lookOf {
		return lookOf{
			text:    f.Format(),
			name:    "main",
			doc:     f,
			parts:   parts,
			assets:  pics,
			designs: ds,
			deps:    collectLookDeps("main", f, parts, ds, nil),
		}
	}

	base := makeLook(partsA, assetsA, dsA)

	// Adding an unreferenced Kiln turntable frame must not invalidate look.
	assetsChurn := assets{
		"assets/hero.gif":                        {stamp: stamp{size: 100, mod: t0}},
		"assets/card.png":                        {stamp: stamp{size: 50, mod: t0}},
		"assets/card-alt.png":                    {stamp: stamp{size: 60, mod: t0}},
		"assets/models/hero/turntable/f_001.png": {stamp: stamp{size: 999, mod: t1}},
	}
	if !sameLook(base, makeLook(partsA, assetsChurn, dsA)) {
		t.Fatalf("unrelated turntable frame invalidated design look")
	}

	// Changing an unused component or unrelated design must not invalidate look.
	partsChurn := components{
		"card":   cardPart,
		"unused": {Path: "components/unused.scenra", UI: []flowfile.Element{{Kind: "text", Text: "v2"}}},
	}
	dsChurn := designs{"other": {Kind: flowfile.Design, Screens: []flowfile.Screen{{ID: "s1"}}}}
	if !sameLook(base, makeLook(partsChurn, assetsChurn, dsChurn)) {
		t.Fatalf("unrelated component or design invalidated design look")
	}

	// Updating a referenced image (direct or via variant) must invalidate look.
	assetsHeroUpdated := assets{
		"assets/hero.gif":     {stamp: stamp{size: 200, mod: t1}},
		"assets/card.png":     {stamp: stamp{size: 50, mod: t0}},
		"assets/card-alt.png": {stamp: stamp{size: 60, mod: t0}},
	}
	if sameLook(base, makeLook(partsA, assetsHeroUpdated, dsA)) {
		t.Fatalf("updating referenced hero.gif failed to invalidate design look")
	}

	assetsVariantUpdated := assets{
		"assets/hero.gif":     {stamp: stamp{size: 100, mod: t0}},
		"assets/card.png":     {stamp: stamp{size: 50, mod: t0}},
		"assets/card-alt.png": {stamp: stamp{size: 99, mod: t1}},
	}
	if sameLook(base, makeLook(partsA, assetsVariantUpdated, dsA)) {
		t.Fatalf("updating variant-referenced asset failed to invalidate design look")
	}
}

func TestUnseenImageLaysOutWithoutReadingAssetBytes(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "hero.png"), encodeTestPNG(t, 128, 96), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := flowfile.Parse("design width=320 height=240\nimage \"Hero\" src=\"assets/hero.png\" class=\"w-32 h-24\"\n")
	if err != nil {
		t.Fatal(err)
	}
	_, parts, pics, _, _, _ := scan(dir, nil)

	var sel selection
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sel = stillSelection(cx, f.Screens, parts, pics)
		sel.unseen = true
		sel.origins = []core.Point{{}}
		return unseen("test-unseen", []core.Node{screenView(cx, f, 0, sel)})
	})
	app.Settle()

	fr, ok := sel.frames["0/0"]
	if !ok {
		t.Fatalf("expected unseen image to report layout frame")
	}
	if fr.Size.Width != 128 || fr.Size.Height != 96 {
		t.Fatalf("unseen image size = %v, want 128x96", fr.Size)
	}
	if pics["assets/hero.png"].blob.data != nil {
		t.Fatalf("unseen layout unexpectedly read image bytes from disk")
	}
}

func TestStillFrameDecodesFirstFrameOfAnimatedGIF(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "spin.gif"), encodeAnimatedTestGIF(t, 40, 30, 8), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, pics, _, _, _ := scan(dir, nil)
	pic := pics["assets/spin.gif"]

	f1 := pic.stillFrame()
	if f1 == nil {
		t.Fatalf("expected stillFrame to decode frame 0 of animated GIF")
	}
	if f1.Rect.Dx() != 40 || f1.Rect.Dy() != 30 {
		t.Fatalf("stillFrame size = %dx%d, want 40x30", f1.Rect.Dx(), f1.Rect.Dy())
	}
	// Frame 0 is red (220, 40, 40, 255).
	got := f1.RGBAAt(0, 0)
	if got.R != 220 || got.G != 40 || got.B != 40 || got.A != 255 {
		t.Fatalf("stillFrame pixel(0,0) = %+v, want red frame 0", got)
	}
	if f2 := pic.stillFrame(); f2 != f1 {
		t.Fatalf("expected stillFrame to be cached on assetBlob")
	}
}
