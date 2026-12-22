package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

type tokensImportResult struct {
	Input    string   `json:"input"`
	Output   string   `json:"output"`
	Tokens   int      `json:"tokens"`
	Axes     int      `json:"axes"`
	Warnings []string `json:"warnings"`
}

type tokensExportResult struct {
	Input  string `json:"input"`
	Output string `json:"output"`
	Tokens int    `json:"tokens"`
	Axes   int    `json:"axes"`
}

func runTokens(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scenra tokens", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var jsonOut bool
	fs.BoolVar(&jsonOut, "json", false, "write JSON")
	fs.Usage = func() {
		fmt.Fprint(stderr, "usage:\n  scenra tokens import <tokens.json> [projectDir] [--json]\n  scenra tokens export [projectDir] [out.json] [--json]\n\nImport or export W3C DTCG 2025.10 tokens.json with variables.yaml.\n\n")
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

	if len(rest) == 0 {
		return fail(ExitUsage, "scenra tokens: expected subcommand import or export")
	}

	switch rest[0] {
	case "import":
		return runTokensImport(rest[1:], jsonOut, stdout, fail)
	case "export":
		return runTokensExport(rest[1:], jsonOut, stdout, fail)
	default:
		return fail(ExitUsage, fmt.Sprintf("scenra tokens: unknown subcommand %q; use import or export", rest[0]))
	}
}

func runTokensImport(args []string, jsonOut bool, stdout io.Writer, fail func(int, string) int) int {
	if len(args) < 1 || len(args) > 2 {
		return fail(ExitUsage, "scenra tokens import: takes <tokens.json> and optional [projectDir]")
	}
	inputPath := args[0]
	projectDir := "."
	if len(args) == 2 {
		projectDir = args[1]
	}

	data, err := os.ReadFile(inputPath)
	if err != nil {
		return fail(ExitFailed, "scenra tokens import: "+err.Error())
	}
	vars, warnings, err := flowfile.ParseDTCG(data)
	if err != nil {
		return fail(ExitFailed, "scenra tokens import: "+err.Error())
	}
	yamlData, err := vars.FormatYAML()
	if err != nil {
		return fail(ExitFailed, "scenra tokens import: "+err.Error())
	}

	target := filepath.Join(projectDir, flowfile.VariablesFile)
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		return fail(ExitFailed, "scenra tokens import: "+err.Error())
	}
	if err := writeFileAtomic(target, yamlData); err != nil {
		return fail(ExitFailed, "scenra tokens import: "+err.Error())
	}

	absTarget := target
	if a, absErr := filepath.Abs(target); absErr == nil {
		absTarget = a
	}
	if warnings == nil {
		warnings = []string{}
	}

	if jsonOut {
		writeCLIJSON(stdout, tokensImportResult{
			Input:    inputPath,
			Output:   absTarget,
			Tokens:   len(vars.Names),
			Axes:     len(vars.Axes),
			Warnings: warnings,
		})
		return ExitOK
	}

	fmt.Fprintf(stdout, "Imported %d tokens (%d mode axes) from %s -> %s\n", len(vars.Names), len(vars.Axes), inputPath, absTarget)
	if len(warnings) > 0 {
		fmt.Fprintf(stdout, "Warnings (%d):\n", len(warnings))
		for _, w := range warnings {
			fmt.Fprintf(stdout, "  %s\n", w)
		}
	}
	return ExitOK
}

func runTokensExport(args []string, jsonOut bool, stdout io.Writer, fail func(int, string) int) int {
	if len(args) > 2 {
		return fail(ExitUsage, "scenra tokens export: takes optional [projectDir] and [out.json]")
	}
	projectDir := "."
	if len(args) >= 1 {
		projectDir = args[0]
	}
	outPath := ""
	if len(args) == 2 {
		outPath = args[1]
	}

	varsPath := filepath.Join(projectDir, flowfile.VariablesFile)
	data, err := os.ReadFile(varsPath)
	if err != nil {
		return fail(ExitFailed, "scenra tokens export: "+err.Error())
	}
	vars, err := flowfile.ParseVariables(data)
	if err != nil {
		return fail(ExitFailed, "scenra tokens export: "+err.Error())
	}
	out, err := flowfile.ExportDTCG(vars)
	if err != nil {
		return fail(ExitFailed, "scenra tokens export: "+err.Error())
	}

	if outPath == "" || outPath == "-" {
		if _, err := stdout.Write(out); err != nil {
			return fail(ExitFailed, "scenra tokens export: "+err.Error())
		}
		return ExitOK
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return fail(ExitFailed, "scenra tokens export: "+err.Error())
	}
	if err := writeFileAtomic(outPath, out); err != nil {
		return fail(ExitFailed, "scenra tokens export: "+err.Error())
	}

	absVars := varsPath
	if a, absErr := filepath.Abs(varsPath); absErr == nil {
		absVars = a
	}
	absOut := outPath
	if a, absErr := filepath.Abs(outPath); absErr == nil {
		absOut = a
	}
	if jsonOut {
		writeCLIJSON(stdout, tokensExportResult{
			Input:  absVars,
			Output: absOut,
			Tokens: len(vars.Names),
			Axes:   len(vars.Axes),
		})
		return ExitOK
	}

	fmt.Fprintf(stdout, "Exported %d tokens (%d mode axes) from %s -> %s\n", len(vars.Names), len(vars.Axes), absVars, absOut)
	return ExitOK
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
