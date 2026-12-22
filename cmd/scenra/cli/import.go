package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo-scenra/figimport"
)

type importResult struct {
	Input               string              `json:"input"`
	Output              string              `json:"output"`
	Format              string              `json:"format"`
	Files               int                 `json:"files"`
	Pages               int                 `json:"pages"`
	Screens             int                 `json:"screens"`
	Components          int                 `json:"components"`
	Instances           int                 `json:"instances"`
	TextNodes           int                 `json:"textNodes"`
	RichTextNodes       int                 `json:"richTextNodes"`
	VectorNodes         int                 `json:"vectorNodes"`
	Images              int                 `json:"images"`
	Variables           int                 `json:"variables"`
	VariableCollections int                 `json:"variableCollections"`
	Interactions        int                 `json:"interactions"`
	MotionPresets       int                 `json:"motionPresets"`
	SkippedNodes        int                 `json:"skippedNodes"`
	ZstdUsed            bool                `json:"zstdUsed"`
	Warnings            []figimport.Warning `json:"warnings"`
}

func runImport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scenra import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var varsPath string
	var extractVectors bool
	var jsonOut bool
	fs.StringVar(&varsPath, "vars", "", "attach a Figma REST variables `JSON` file when importing REST JSON")
	fs.BoolVar(&extractVectors, "extract-vectors", false, "write vector nodes to assets/icons/*.svg and emit image elements")
	fs.BoolVar(&jsonOut, "json", false, "write JSON")
	fs.Usage = func() {
		fmt.Fprint(stderr, "usage: scenra import <input.fig|input.json> [outDir] [--vars <variables.json>] [--extract-vectors] [--json]\n\nImport a Figma .fig archive or REST JSON document into a Scenra project.\n\n")
		fs.PrintDefaults()
	}

	rest, err := parse(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return ExitOK
	}
	if err != nil {
		return ExitUsage
	}
	fail := func(code int, msg string) int {
		msg = strings.TrimSpace(msg)
		if jsonOut {
			writeCLIJSON(stdout, map[string]any{"error": msg})
		} else {
			fmt.Fprintln(stderr, msg)
		}
		return code
	}

	if len(rest) < 1 || len(rest) > 2 {
		return fail(ExitUsage, "scenra import: takes <input.fig|input.json> and optional [outDir]")
	}
	inputPath := rest[0]
	ext := strings.ToLower(filepath.Ext(inputPath))
	if ext != ".fig" && ext != ".json" {
		return fail(ExitUsage, fmt.Sprintf("scenra import: unsupported input %q; expected a .fig or .json file", inputPath))
	}
	if varsPath != "" && ext != ".json" {
		return fail(ExitUsage, "scenra import: --vars applies only to Figma REST JSON inputs")
	}

	outDir := ""
	if len(rest) == 2 {
		outDir = rest[1]
	} else {
		base := filepath.Base(inputPath)
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		if stem == "" || stem == "." || stem == ".." {
			stem = "imported"
		}
		outDir = stem
	}

	opts := figimport.ImportOptions{
		ExtractVectorAssets: extractVectors,
	}

	var doc *figimport.Document
	switch ext {
	case ".fig":
		doc, err = figimport.ParseFigFile(inputPath, opts)
		if err != nil {
			return fail(ExitFailed, "scenra import: "+err.Error())
		}
	case ".json":
		data, readErr := os.ReadFile(inputPath)
		if readErr != nil {
			return fail(ExitFailed, "scenra import: "+readErr.Error())
		}
		doc, err = figimport.ParseRESTJSON(data)
		if err != nil {
			return fail(ExitFailed, "scenra import: "+err.Error())
		}
		if varsPath != "" {
			varsData, varsErr := os.ReadFile(varsPath)
			if varsErr != nil {
				return fail(ExitFailed, "scenra import: "+varsErr.Error())
			}
			if err := figimport.AttachVariablesJSON(doc, varsData); err != nil {
				return fail(ExitFailed, "scenra import: "+err.Error())
			}
		}
	}

	out, report, err := figimport.Convert(doc, opts)
	if err != nil {
		return fail(ExitFailed, "scenra import: "+err.Error())
	}
	if err := figimport.WriteProject(out, outDir); err != nil {
		return fail(ExitFailed, "scenra import: "+err.Error())
	}

	absOut := outDir
	if a, absErr := filepath.Abs(outDir); absErr == nil {
		absOut = a
	}
	warnings := report.Warnings
	if warnings == nil {
		warnings = []figimport.Warning{}
	}

	if jsonOut {
		writeCLIJSON(stdout, importResult{
			Input:               inputPath,
			Output:              absOut,
			Format:              doc.Format,
			Files:               len(out.Files),
			Pages:               report.Pages,
			Screens:             report.Screens,
			Components:          report.Components,
			Instances:           report.Instances,
			TextNodes:           report.TextNodes,
			RichTextNodes:       report.RichTextNodes,
			VectorNodes:         report.VectorNodes,
			Images:              report.Images,
			Variables:           report.Variables,
			VariableCollections: report.VariableCollections,
			Interactions:        report.Interactions,
			MotionPresets:       report.MotionPresets,
			SkippedNodes:        report.SkippedNodes,
			ZstdUsed:            report.ZstdUsed,
			Warnings:            warnings,
		})
		return ExitOK
	}

	fmt.Fprintf(stdout, "Imported %s (%s) -> %s\n", inputPath, doc.Format, absOut)
	fmt.Fprintf(stdout, "  files: %d  pages: %d  screens: %d  components: %d  instances: %d\n",
		len(out.Files), report.Pages, report.Screens, report.Components, report.Instances)
	fmt.Fprintf(stdout, "  text: %d (rich: %d)  vectors: %d  images: %d\n",
		report.TextNodes, report.RichTextNodes, report.VectorNodes, report.Images)
	fmt.Fprintf(stdout, "  variables: %d (collections: %d)  interactions: %d  motionPresets: %d  skipped: %d\n",
		report.Variables, report.VariableCollections, report.Interactions, report.MotionPresets, report.SkippedNodes)
	if len(warnings) > 0 {
		fmt.Fprintf(stdout, "Warnings (%d):\n", len(warnings))
		for _, w := range warnings {
			fmt.Fprintf(stdout, "  %s\n", w.String())
		}
	}
	return ExitOK
}

func writeCLIJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
