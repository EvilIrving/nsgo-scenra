package scenraview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo-agio/mcp"
	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/figimport"
	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

const (
	ToolImportFigma    = "import_figma"
	ToolImportTokens   = "import_tokens"
	ToolExportTokens   = "export_tokens"
	ToolGetBoard       = "get_board"
	ToolSetBoardLayout = "set_board_layout"
	ToolBatchEdit      = "batch_edit"
)

func extControlTools() []mcp.Tool {
	object := func(props map[string]any, required ...string) map[string]any {
		s := map[string]any{"type": "object", "properties": naming(props)}
		if len(required) > 0 {
			s["required"] = required
		}
		return s
	}
	return []mcp.Tool{
		{Name: ToolImportFigma,
			Description: "Import a Figma .fig archive or REST JSON document into a Scenra project directory, optionally attaching a REST variables JSON file and extracting vector nodes to assets/icons/*.svg.",
			InputSchema: object(map[string]any{
				"input_path":      map[string]any{"type": "string", "description": "Path to the .fig or Figma REST .json file"},
				"out_dir":         map[string]any{"type": "string", "description": "Output project directory (defaults to the active project root)"},
				"vars_json":       map[string]any{"type": "string", "description": "Optional Figma REST variables JSON path (REST JSON input only)"},
				"extract_vectors": map[string]any{"type": "boolean", "description": "Write vector nodes to assets/icons/*.svg and emit image elements"},
			}, "input_path")},
		{Name: ToolImportTokens,
			Description: "Import W3C DTCG 2025.10 tokens.json into variables.yaml in out_dir (or the active project root).",
			InputSchema: object(map[string]any{
				"tokens_path": map[string]any{"type": "string", "description": "Path to the DTCG tokens.json file"},
				"out_dir":     map[string]any{"type": "string", "description": "Target project directory (defaults to the active project root)"},
			}, "tokens_path")},
		{Name: ToolExportTokens,
			Description: "Export the active project's variables.yaml to W3C DTCG 2025.10 tokens.json.",
			InputSchema: object(map[string]any{
				"out_path": map[string]any{"type": "string", "description": "Destination tokens.json path (absolute or relative to the project root)"},
			}, "out_path")},
		{Name: ToolGetBoard,
			Description: "Return the project's spatial board layout (.scenra-board.yaml) as JSON.",
			InputSchema: object(map[string]any{})},
		{Name: ToolSetBoardLayout,
			Description: "Update .scenra-board.yaml atomically (with EditHistory snapshot) from items, sections, or auto_layout.",
			InputSchema: object(map[string]any{
				"items":       map[string]any{"type": "array", "items": map[string]any{"type": "object"}, "description": "Board items ({path, x, y, w, h, z, section, note})"},
				"sections":    map[string]any{"type": "array", "items": map[string]any{"type": "object"}, "description": "Optional board sections ({id, name, x, y, w, h, color})"},
				"auto_layout": map[string]any{"type": "boolean", "description": "Arrange board items automatically into columns"},
			})},
		{Name: ToolBatchEdit,
			Description: "Apply multiple design/flow patches atomically across files with rollback on error and a single EditHistory coalesced transaction.",
			InputSchema: object(map[string]any{
				"ops":   map[string]any{"type": "array", "items": map[string]any{"type": "object"}, "description": "Array of {kind: \"design\"|\"flow\", path, design?, flow?, ops}"},
				"force": map[string]any{"type": "boolean", "description": "Save unsaved editor changes and write even while an agent works"},
			}, "ops")},
	}
}

func (c *Control) extControl(ctx context.Context, at attached, name string, arguments json.RawMessage) (string, bool) {
	e := at.e
	switch name {
	case ToolImportFigma:
		var args struct {
			InputPath      string `json:"input_path"`
			OutDir         string `json:"out_dir"`
			VarsJSON       string `json:"vars_json"`
			ExtractVectors bool   `json:"extract_vectors"`
		}
		if err := json.Unmarshal(arguments, &args); err != nil || strings.TrimSpace(args.InputPath) == "" {
			return "error: " + ToolImportFigma + " takes input_path", true
		}
		return onEditor(ctx, at, func(done func(string, bool)) {
			done(e.importFigmaJSON(args.InputPath, args.OutDir, args.VarsJSON, args.ExtractVectors))
		})
	case ToolImportTokens:
		var args struct {
			TokensPath string `json:"tokens_path"`
			OutDir     string `json:"out_dir"`
		}
		if err := json.Unmarshal(arguments, &args); err != nil || strings.TrimSpace(args.TokensPath) == "" {
			return "error: " + ToolImportTokens + " takes tokens_path", true
		}
		return onEditor(ctx, at, func(done func(string, bool)) {
			done(e.importTokensJSON(args.TokensPath, args.OutDir))
		})
	case ToolExportTokens:
		var args struct {
			OutPath string `json:"out_path"`
		}
		if err := json.Unmarshal(arguments, &args); err != nil || strings.TrimSpace(args.OutPath) == "" {
			return "error: " + ToolExportTokens + " takes out_path", true
		}
		return onEditor(ctx, at, func(done func(string, bool)) {
			done(e.exportTokensJSON(args.OutPath))
		})
	case ToolGetBoard:
		return onEditor(ctx, at, func(done func(string, bool)) {
			done(e.getBoardJSON())
		})
	case ToolSetBoardLayout:
		var args struct {
			Items      []flowfile.BoardItem    `json:"items"`
			Sections   []flowfile.BoardSection `json:"sections"`
			AutoLayout bool                    `json:"auto_layout"`
		}
		if err := json.Unmarshal(arguments, &args); err != nil {
			return "error: " + err.Error(), true
		}
		return onEditor(ctx, at, func(done func(string, bool)) {
			done(e.setBoardLayoutJSON(args.Items, args.Sections, args.AutoLayout))
		})
	case ToolBatchEdit:
		var args struct {
			Ops   []batchEditItem `json:"ops"`
			Force bool            `json:"force"`
		}
		if err := json.Unmarshal(arguments, &args); err != nil || len(args.Ops) == 0 {
			return "error: " + ToolBatchEdit + " takes non-empty ops", true
		}
		return onEditor(ctx, at, func(done func(string, bool)) {
			text, failed := e.batchEditJSON(args.Ops, args.Force)
			if !failed && c.o.Reveal != nil {
				c.o.Reveal(e)
			}
			done(text, failed)
		})
	}
	return "error: no tool " + name, true
}

func (e *Editor) importFigmaJSON(inputPath, outDir, varsJSON string, extractVectors bool) (string, bool) {
	root := e.root.GetUntracked()
	if strings.TrimSpace(outDir) == "" {
		outDir = root
	} else if !filepath.IsAbs(outDir) && root != "" {
		var err error
		outDir, err = resolveOutputPath(root, outDir)
		if err != nil {
			return "error: " + err.Error(), true
		}
	}
	if outDir == "" {
		return "error: no open project or out_dir", true
	}
	ext := strings.ToLower(filepath.Ext(inputPath))
	opts := figimport.ImportOptions{ExtractVectorAssets: extractVectors}
	var doc *figimport.Document
	var err error
	switch ext {
	case ".fig":
		if varsJSON != "" {
			return "error: vars_json applies only to Figma REST JSON inputs", true
		}
		doc, err = figimport.ParseFigFile(inputPath, opts)
	case ".json":
		var data []byte
		data, err = os.ReadFile(inputPath)
		if err == nil {
			doc, err = figimport.ParseRESTJSON(data)
		}
		if err == nil && varsJSON != "" {
			var varsData []byte
			varsData, err = os.ReadFile(varsJSON)
			if err == nil {
				err = figimport.AttachVariablesJSON(doc, varsData)
			}
		}
	default:
		return fmt.Sprintf("error: unsupported input %q; expected .fig or .json", inputPath), true
	}
	if err != nil {
		return "error: " + err.Error(), true
	}
	out, report, err := figimport.Convert(doc, opts)
	if err != nil {
		return "error: " + err.Error(), true
	}
	if err := figimport.WriteProject(out, outDir); err != nil {
		return "error: " + err.Error(), true
	}
	e.scanNow()
	return marshalJSON(map[string]any{
		"output":     outDir,
		"format":     doc.Format,
		"files":      len(out.Files),
		"screens":    report.Screens,
		"components": report.Components,
		"variables":  report.Variables,
		"warnings":   report.Warnings,
	})
}

func (e *Editor) importTokensJSON(tokensPath, outDir string) (string, bool) {
	root := e.root.GetUntracked()
	if strings.TrimSpace(outDir) == "" {
		outDir = root
	} else if !filepath.IsAbs(outDir) && root != "" {
		var err error
		outDir, err = resolveOutputPath(root, outDir)
		if err != nil {
			return "error: " + err.Error(), true
		}
	}
	if outDir == "" {
		return "error: no open project or out_dir", true
	}
	data, err := os.ReadFile(tokensPath)
	if err != nil {
		return "error: " + err.Error(), true
	}
	vars, warnings, err := flowfile.ParseDTCG(data)
	if err != nil {
		return "error: " + err.Error(), true
	}
	yamlData, err := vars.FormatYAML()
	if err != nil {
		return "error: " + err.Error(), true
	}
	target := filepath.Join(outDir, flowfile.VariablesFile)
	before := ""
	if old, err := os.ReadFile(target); err == nil {
		before = string(old)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "error: " + err.Error(), true
	}
	if err := writeBytesAtomic(target, yamlData, 0o644); err != nil {
		return "error: " + err.Error(), true
	}
	e.recordHistory("import-tokens", target, before, string(yamlData))
	e.scanNow()
	if warnings == nil {
		warnings = []string{}
	}
	return marshalJSON(map[string]any{
		"output":   target,
		"tokens":   len(vars.Names),
		"axes":     len(vars.Axes),
		"warnings": warnings,
	})
}

func (e *Editor) exportTokensJSON(outPath string) (string, bool) {
	root := e.root.GetUntracked()
	if root == "" {
		return "error: no folder is open in Scenra", true
	}
	vars := e.assets.GetUntracked().variables()
	if vars == nil {
		data, err := os.ReadFile(filepath.Join(root, flowfile.VariablesFile))
		if err != nil {
			return "error: " + err.Error(), true
		}
		vars, err = flowfile.ParseVariables(data)
		if err != nil {
			return "error: " + err.Error(), true
		}
	}
	out, err := flowfile.ExportDTCG(vars)
	if err != nil {
		return "error: " + err.Error(), true
	}
	dest, err := resolveOutputPath(root, outPath)
	if err != nil {
		return "error: " + err.Error(), true
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "error: " + err.Error(), true
	}
	if err := writeBytesAtomic(dest, out, 0o644); err != nil {
		return "error: " + err.Error(), true
	}
	return marshalJSON(map[string]any{
		"output": dest,
		"tokens": len(vars.Names),
		"axes":   len(vars.Axes),
		"bytes":  len(out),
	})
}

func (e *Editor) getBoardJSON() (string, bool) {
	root := e.root.GetUntracked()
	if root == "" {
		return "error: no folder is open in Scenra", true
	}
	items := e.defaultBoardItems(root, e.files.GetUntracked())
	b := loadOrInitBoard(root, items)
	return marshalJSON(b)
}

func (e *Editor) setBoardLayoutJSON(items []flowfile.BoardItem, sections []flowfile.BoardSection, autoLayout bool) (string, bool) {
	root := e.root.GetUntracked()
	if root == "" {
		return "error: no folder is open in Scenra", true
	}
	defaults := e.defaultBoardItems(root, e.files.GetUntracked())
	cur := loadOrInitBoard(root, defaults)
	boardPath := filepath.Join(root, flowfile.BoardFile)
	beforeYAML := boardSnapshotYAML(cur)
	if data, err := os.ReadFile(boardPath); err == nil {
		beforeYAML = string(data)
	}
	next := &flowfile.Board{Version: 1, Items: cur.Items, Sections: cur.Sections}
	if len(items) > 0 {
		next.Items = items
	}
	if sections != nil {
		next.Sections = sections
	}
	if autoLayout {
		laid := flowfile.AutoLayoutBoard(next.Items, 0, 80, 100)
		laid.Sections = next.Sections
		next = laid
	}
	if err := saveBoard(root, next); err != nil {
		return "error: " + err.Error(), true
	}
	e.recordHistory("set-board-layout", boardPath, beforeYAML, boardSnapshotYAML(next))
	if e.boardRev != nil {
		e.boardRev.Update(func(n int) int { return n + 1 })
	}
	return marshalJSON(next)
}

type batchEditItem struct {
	Kind   string          `json:"kind"`
	Path   string          `json:"path"`
	Design string          `json:"design"`
	Flow   string          `json:"flow"`
	Ops    json.RawMessage `json:"ops"`
}

func (e *Editor) batchEditJSON(items []batchEditItem, force bool) (string, bool) {
	if len(items) == 0 {
		return "error: ops must not be empty", true
	}
	if err := e.guardMutation(force, "batch editing"); err != nil {
		return "error: " + err.Error(), true
	}
	type stagedFile struct {
		abs      string
		rel      string
		existed  bool
		before   []byte
		after    []byte
		isShown  bool
		shownDoc flowfile.File
		nextDoc  flowfile.File
		opCount  int
	}
	stagedByAbs := map[string]*stagedFile{}
	var order []string
	d := e.shown()
	for i, it := range items {
		inProj, ok := e.inProject(it.Path)
		if !ok {
			return "error: " + strings.TrimSuffix(inProj, "."), true
		}
		abs, rel, err := e.target(inProj)
		if err != nil {
			return fmt.Sprintf("error: op[%d] %s: %v", i, it.Path, err), true
		}
		st := stagedByAbs[abs]
		if st == nil {
			isShown := d.path != "" && (d.path == abs || sameFile(d.path, abs))
			st = &stagedFile{abs: abs, rel: rel, isShown: isShown}
			if isShown {
				if core.Untracked(e.cx, d.unread) {
					return fmt.Sprintf("error: %s has never parsed", rel), true
				}
				f := d.doc.GetUntracked()
				st.existed = true
				st.before = []byte(f.Format())
				st.shownDoc = f
				st.nextDoc = f
			} else {
				raw, err := os.ReadFile(abs)
				if err != nil {
					return fmt.Sprintf("error: op[%d]: there is no %s in the project", i, rel), true
				}
				f, err := flowfile.Parse(string(raw))
				if err != nil {
					return fmt.Sprintf("error: op[%d] %s does not parse: %v", i, rel, err), true
				}
				st.existed = true
				st.before = raw
				st.nextDoc = f
			}
			stagedByAbs[abs] = st
			order = append(order, abs)
		}
		switch strings.ToLower(strings.TrimSpace(it.Kind)) {
		case "design":
			var ops []flowfile.DesignPatchOp
			if err := json.Unmarshal(it.Ops, &ops); err != nil {
				return fmt.Sprintf("error: op[%d] design ops: %v", i, err), true
			}
			next, err := flowfile.ApplyDesignPatch(st.nextDoc, it.Design, ops)
			if err != nil {
				return fmt.Sprintf("error: op[%d] %s: %v", i, rel, err), true
			}
			st.nextDoc = next
			st.opCount += len(ops)
		case "flow":
			var ops []flowfile.FlowPatchOp
			if err := json.Unmarshal(it.Ops, &ops); err != nil {
				return fmt.Sprintf("error: op[%d] flow ops: %v", i, err), true
			}
			next, err := flowfile.ApplyFlowPatch(st.nextDoc, it.Flow, ops)
			if err != nil {
				return fmt.Sprintf("error: op[%d] %s: %v", i, rel, err), true
			}
			st.nextDoc = next
			st.opCount += len(ops)
		default:
			return fmt.Sprintf("error: op[%d] unknown kind %q; use design or flow", i, it.Kind), true
		}
	}
	// Validate formatted output for every touched file before writing anything.
	for _, abs := range order {
		st := stagedByAbs[abs]
		formatted := st.nextDoc.Format()
		if _, err := flowfile.Parse(formatted); err != nil {
			return fmt.Sprintf("error: %s patched result does not parse: %v", st.rel, err), true
		}
		st.after = []byte(formatted)
	}
	// Write atomically, rolling back any already-written file on failure.
	var written []*stagedFile
	rollback := func() {
		for i := len(written) - 1; i >= 0; i-- {
			st := written[i]
			if st.existed {
				_ = writeBytesAtomic(st.abs, st.before, 0o644)
			} else {
				_ = os.Remove(st.abs)
			}
			if st.isShown {
				e.cx.Batch(func() {
					d.doc.Set(st.shownDoc)
					d.dirty.Set(false)
				})
			}
		}
	}
	if e.history != nil {
		e.history.BeginCoalesce("batch-edit")
		defer e.history.EndCoalesce()
	}
	totalOps := 0
	var filesOut []string
	for _, abs := range order {
		st := stagedByAbs[abs]
		if err := writeBytesAtomic(st.abs, st.after, 0o644); err != nil {
			rollback()
			return fmt.Sprintf("error: write %s: %v (rolled back)", st.rel, err), true
		}
		written = append(written, st)
		if st.isShown {
			e.cx.Batch(func() {
				d.doc.Set(st.nextDoc)
				d.mark()
				d.dirty.Set(false)
				d.show(d.at())
			})
		}
		e.recordHistory("batch-edit", st.abs, string(st.before), string(st.after))
		totalOps += st.opCount
		filesOut = append(filesOut, st.rel)
	}
	if len(written) == 0 {
		return "error: " + errors.New("no files updated").Error(), true
	}
	e.scanNow()
	return marshalJSON(map[string]any{
		"files":   filesOut,
		"batches": len(items),
		"ops":     totalOps,
	})
}
