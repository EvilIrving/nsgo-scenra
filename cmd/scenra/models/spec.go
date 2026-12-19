package models

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kiln"
)

// SpecFormats are the Kiln source formats shipped as references in the scenra-3d skill (for built-in authoring and display), in canonical order.
var SpecFormats = []string{"cad", "sculpt", "assembly", "texture", "scene", "material", "animation", "cutscene"}

// CLISpecFormats are the Kiln formats left to the kiln command line, whose own skill and `kiln spec` teach them, as they serve capabilities outside Scenra's built-in authoring and display.
var CLISpecFormats = []string{"reference", "batch", "character", "strokes", "localize", "scatter", "soundscape", "curve", "skin", "kitbash", "trim", "pose", "ragdoll", "lattice", "hooks", "rigidbody", "joints", "soundmap", "tween", "rbf", "ikchain", "drivers", "matanim", "roadnet", "hairguides", "texlayer", "surfacetype", "namelint", "budgetfit", "skeleton2d", "spriteshape"}

var (
	reKilnSpecFix   = regexp.MustCompile(`kiln spec ([a-z0-9-]+) lists the keys`)
	reKilnSchemaRef = regexp.MustCompile(`\s*Full descriptions:\s*kiln schema [a-z0-9-]+\.`)
	reKilnTitleCmd  = regexp.MustCompile(`;\s*(?:build with |make maps and a material with |check with |render with |preview with )?kiln\b.*$`)
	reKilnCLI       = regexp.MustCompile(`\bkiln\s+(?:cad|sculpt|assemble|check|render|views|mesh|texture|material|spec|schema|import|export|fit|compare|turntable|sprite|frames|batch|init|assets|bake|bakemaps|retarget|preview|rig|clip|draw|inspect|uv|scopes|diff|reference|mcp)\b[^,;.]*`)
)

// FormatSpec returns the sanitized Markdown reference for format in the scenra-3d skill, generated from the linked Kiln's kiln.Spec with command-line instructions removed so agents use Scenra's built-in authoring loop.
func FormatSpec(format string) (string, error) {
	raw, err := kiln.Spec(format)
	if err != nil {
		return "", err
	}
	return sanitizeSpec(format, raw), nil
}

func formatHeading(format string) string {
	if format == "cad" {
		return "CAD"
	}
	return strings.ToUpper(format[:1]) + format[1:]
}

func sanitizeSpec(format, raw string) string {
	lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
	if len(lines) == 0 {
		return ""
	}
	first := strings.TrimPrefix(lines[0], "kiln "+format+": ")
	first = strings.TrimSpace(reKilnTitleCmd.ReplaceAllString(first, ""))
	first = strings.ReplaceAll(first, "merged into one .glb", "combined into one model")

	var body []string
	for _, line := range lines[1:] {
		line = reKilnSchemaRef.ReplaceAllString(line, "")
		line = strings.NewReplacer(
			"; kiln sculpt -pose", "",
			" (-param, -seed)", "",
			"sculpt only: kiln sculpt flags", "sculpt only: sculpt build options",
			"kiln sculpt's flags of the same names; unset keeps its defaults.", "Sculpt build options; unset keeps its defaults.",
			" (added to -seed)", "",
			"layer shading a -basecolor input", "layer shading a basecolor input",
			"Convex edges of a -curvature input.", "Convex edges of a curvature map.",
			"Hollows of -ao and -curvature inputs.", "Hollows of AO and curvature maps.",
			"-renderer pathtrace shades", "Path tracing shades",
		).Replace(line)
		if reKilnCLI.MatchString(line) {
			line = reKilnCLI.ReplaceAllString(line, "the built-in compiler")
		}
		body = append(body, strings.TrimRight(line, " \t"))
	}

	title := formatHeading(format)
	var b strings.Builder
	fmt.Fprintf(&b, "<!-- Generated from the linked Kiln library (format: %q); do not edit by hand. Run go generate ./cmd/scenra/models after updating Kiln. -->\n\n", format)
	fmt.Fprintf(&b, "# %s format\n\n", title)
	if first != "" {
		b.WriteString(first)
		if !strings.HasSuffix(first, ".") {
			b.WriteByte('.')
		}
		b.WriteString("\n\n")
	}
	b.WriteString("```text\n")
	b.WriteString(strings.Join(body, "\n"))
	b.WriteString("\n```\n")
	return b.String()
}

// SanitizeDiagnostic rewrites any Kiln CLI instructions in a diagnostic's message and fix into guidance for the scenra-3d skill and source files.
func SanitizeDiagnostic(msg, fix string) (string, string) {
	return sanitizeDiagText(msg), sanitizeDiagText(fix)
}

func sanitizeDiagText(s string) string {
	if s == "" {
		return ""
	}
	s = reKilnSpecFix.ReplaceAllString(s, "see references/$1.md in the scenra-3d skill for the valid keys")
	s = strings.NewReplacer(
		"kiln sculpt extracts", "the sculpt builder extracts",
		"kiln reads ", "the loader reads ",
		"kiln compiles", "the compiler supports",
		"generate UVs with kiln mesh -unwrap-uv or author UVs on the source model", "author UVs on the source model",
		" (or run kiln mesh -ground)", "",
		", or refit the colliders with kiln mesh -collision", "",
		", or refit them with kiln mesh -collision decompose", "",
		"fit a tighter collider with kiln mesh -collision hull or decompose, or raise -collider-tolerance", "fit a tighter collider to the mesh",
		", or pass -probes off", "",
		" or -target-tris", " or targetTris",
	).Replace(s)
	if reKilnCLI.MatchString(s) {
		s = reKilnCLI.ReplaceAllString(s, "the source file")
	}
	return strings.TrimSpace(s)
}
