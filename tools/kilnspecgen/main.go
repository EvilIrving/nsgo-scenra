// Command kilnspecgen generates the Kiln format reference Markdown files in cmd/scenra/resources/skills/scenra-3d/references/ from the linked Kiln module. Run it with `go generate ./cmd/scenra/models` after updating Kiln. The kiln skill needs no generating, as Kiln embeds it and agents read it from `kiln skill`.
package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/headless-kiln/apps/kiln/pkg/kiln"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/models"
)

func main() {
	rootBytes, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}").Output()
	if err != nil {
		log.Fatal(err)
	}
	root := strings.TrimSpace(string(rootBytes))

	// Ensure every format exported by the linked Kiln is categorized.
	allFormats := kiln.Formats()
	var missing []string
	for _, f := range allFormats {
		if !slices.Contains(models.SpecFormats, f) && !slices.Contains(models.CLISpecFormats, f) {
			missing = append(missing, f)
		}
	}
	if len(missing) > 0 {
		log.Fatalf("linked Kiln exposes uncategorized formats %v; add them to SpecFormats or CLISpecFormats in cmd/scenra/models/spec.go", missing)
	}

	// Built-in 3D authoring & animation format references for scenra-3d.
	scenra3DRefs := filepath.Join(root, "cmd", "scenra", "resources", "skills", "scenra-3d", "references")
	if err := os.MkdirAll(scenra3DRefs, 0o755); err != nil {
		log.Fatal(err)
	}
	for _, format := range models.SpecFormats {
		text, err := models.FormatSpec(format)
		if err != nil {
			log.Fatalf("scenra-3d %s: %v", format, err)
		}
		if err := os.WriteFile(filepath.Join(scenra3DRefs, format+".md"), []byte(text), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
