package scenraview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

func TestWave2BControlToolsBoardTokensBatchAndVectorExport(t *testing.T) {
	// Verify all 6 new MCP tools are registered with exact names.
	var names []string
	for _, tool := range extControlTools() {
		names = append(names, tool.Name)
	}
	wantTools := []string{
		ToolImportFigma,
		ToolImportTokens,
		ToolExportTokens,
		ToolGetBoard,
		ToolSetBoardLayout,
		ToolBatchEdit,
	}
	for _, want := range wantTools {
		if !slices.Contains(names, want) {
			t.Fatalf("missing MCP tool %q in %v", want, names)
		}
	}

	dir := folderOfFiles(t, map[string]string{
		"variables.yaml": "variables:\n  brand:\n    light: \"#2563eb\"\n    dark: \"#60a5fa\"\n",
		"main.scenra": "design main device=phone\n" +
			"box class=\"p-4 bg-background\"\n" +
			"  text \"Hello\" class=\"text-foreground\"\n" +
			"  svg \"<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 10 10'><rect width='10' height='10' fill='var(--brand)'/></svg>\"\n" +
			"end\n",
		"flows/flow.scenra":    "flow main name=\"Main\"\nnode a \"Start\" kind=start\nnode b \"End\" kind=end\na -> b \"Go\"\n",
		"assets/icons/dot.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><circle cx="4" cy="4" r="3" fill="var(--brand)"/></svg>`,
	})
	app, e := startEditor(t)
	openPath(t, app, e, filepath.Join(dir, "main.scenra"))
	app.WaitFor("design >> text:Hello", 5*time.Second)

	// 1. Export & import DTCG tokens round-trip through Editor.
	var res string
	var failed bool
	app.Post(func() { res, failed = e.exportTokensJSON("out/tokens.json") })
	app.Settle()
	if failed {
		t.Fatalf("exportTokensJSON failed: %s", res)
	}
	tokensPath := filepath.Join(dir, "out", "tokens.json")
	if data, err := os.ReadFile(tokensPath); err != nil || !strings.Contains(string(data), "brand") {
		t.Fatalf("exported tokens.json invalid: err=%v body=%s", err, string(data))
	}
	outTokDir := filepath.Join(dir, "imported-tokens")
	app.Post(func() { res, failed = e.importTokensJSON(tokensPath, outTokDir) })
	app.Settle()
	if failed {
		t.Fatalf("importTokensJSON failed: %s", res)
	}
	if _, err := os.Stat(filepath.Join(outTokDir, flowfile.VariablesFile)); err != nil {
		t.Fatalf("importTokensJSON did not write variables.yaml: %v", err)
	}

	// 2. get_board and set_board_layout with EditHistory undo.
	app.Post(func() { res, failed = e.getBoardJSON() })
	app.Settle()
	if failed {
		t.Fatalf("getBoardJSON failed: %s", res)
	}
	var board flowfile.Board
	if err := json.Unmarshal([]byte(res), &board); err != nil || len(board.Items) < 2 {
		t.Fatalf("getBoardJSON unexpected: err=%v body=%s", err, res)
	}
	moved := slices.Clone(board.Items)
	moved[0].X = 240
	moved[0].Y = 180
	app.Post(func() { res, failed = e.setBoardLayoutJSON(moved, nil, false) })
	app.Settle()
	if failed {
		t.Fatalf("setBoardLayoutJSON failed: %s", res)
	}
	if _, err := os.Stat(filepath.Join(dir, flowfile.BoardFile)); err != nil {
		t.Fatalf("setBoardLayoutJSON did not write %s: %v", flowfile.BoardFile, err)
	}
	app.Post(func() { e.ShowBoard(); e.Undo() })
	app.Settle()

	// 3. batch_edit atomic failure rolls back without modifying main.scenra.
	badBatch := []batchEditItem{
		{
			Kind: "design",
			Path: "main.scenra",
			Ops:  json.RawMessage(`[{"op":"set_text","path":"0.0","text":"ShouldRollback"}]`),
		},
		{
			Kind: "design",
			Path: "missing.scenra",
			Ops:  json.RawMessage(`[{"op":"set_text","path":"0","text":"Nope"}]`),
		},
	}
	app.Post(func() { res, failed = e.batchEditJSON(badBatch, true) })
	app.Settle()
	if !failed {
		t.Fatalf("expected bad batch_edit to fail, got %s", res)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "main.scenra")); strings.Contains(string(raw), "ShouldRollback") {
		t.Fatal("failed batch_edit leaked partial edit to main.scenra")
	}

	// 4. export_image svg/pdf on both design and flow.
	for _, tc := range []struct {
		path   string
		format string
		prefix string
	}{
		{"main.scenra", "svg", "<svg"},
		{"main.scenra", "pdf", "%PDF-"},
		{"flows/flow.scenra", "svg", "<svg"},
		{"flows/flow.scenra", "pdf", "%PDF-"},
	} {
		out, fail := runExportImage(t, app, e, ImageOptions{Path: tc.path, Format: tc.format})
		if fail {
			t.Fatalf("export %s %s failed: %s", tc.path, tc.format, out)
		}
		p := exportDlgParseOutputPath(out)
		if p == "" {
			t.Fatalf("no output path in %q", out)
		}
		t.Cleanup(func() { os.Remove(p) })
		data, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(data), tc.prefix) {
			t.Fatalf("export %s %s invalid: err=%v head=%q", tc.path, tc.format, err, string(data[:min(len(data), 40)]))
		}
	}

	// 5. export_assets with resolve_tokens resolves var(--brand) for dark mode.
	destDir := filepath.Join(dir, "exported-assets")
	app.Post(func() {
		res, failed = e.exportAssetsWithOptions(destDir, []string{"images"}, []string{"main.scenra"}, true, true, "dark")
	})
	app.Settle()
	if failed {
		t.Fatalf("exportAssetsWithOptions failed: %s", res)
	}
	svgEntries, err := filepath.Glob(filepath.Join(destDir, "svg", "*.svg"))
	if err != nil || len(svgEntries) == 0 {
		t.Fatalf("expected resolved inline SVG under %s/svg, err=%v", destDir, err)
	}
	svgData, _ := os.ReadFile(svgEntries[0])
	if !strings.Contains(strings.ToLower(string(svgData)), "#60a5fa") {
		t.Fatalf("expected var(--brand) resolved to #60a5fa in dark mode, got %s", string(svgData))
	}
}
