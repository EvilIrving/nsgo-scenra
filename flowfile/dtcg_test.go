package flowfile

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestParseDTCGTypesAndInheritedType(t *testing.T) {
	doc := `{
  "$schema": "https://www.designtokens.org/TR/2025.10/format/",
  "color": {
    "$type": "color",
    "hex": { "$value": "#3b82f6", "$description": "Brand blue" },
    "hexAlpha": { "$value": "#3b82f680" },
    "srgbObj": {
      "$value": {
        "colorSpace": "srgb",
        "components": [1, 0, 0.5],
        "alpha": 0.5,
        "hex": "#ff0080"
      }
    },
    "oklchObj": {
      "$value": {
        "colorSpace": "oklch",
        "components": [0.65, 0.15, 250]
      }
    },
    "hslObj": {
      "$value": {
        "colorSpace": "hsl",
        "components": [0, 100, 50]
      }
    },
    "p3Obj": {
      "$value": {
        "colorSpace": "display-p3",
        "components": [1, 0, 0]
      }
    },
    "noneComp": {
      "$value": {
        "colorSpace": "srgb",
        "components": [0.5, "none", 1]
      }
    },
    "labFallback": {
      "$value": {
        "colorSpace": "lab",
        "components": [50, 20, 30],
        "hex": "#884422"
      }
    },
    "labNoHex": {
      "$value": {
        "colorSpace": "lab",
        "components": [50, 20, 30]
      }
    },
    "brand": {
      "$root": { "$value": "#2563eb" },
      "hover": { "$value": "#1d4ed8" }
    }
  },
  "space": {
    "$type": "dimension",
    "sm": { "$value": { "value": 8, "unit": "px" } },
    "lg": { "$value": { "value": 1.5, "unit": "rem" } },
    "legacy": { "$value": "12px" }
  },
  "font": {
    "sans": { "$type": "fontFamily", "$value": ["Inter", "sans-serif"] },
    "mono": { "$type": "fontFamily", "$value": "JetBrains Mono" },
    "weightNum": { "$type": "fontWeight", "$value": 600 },
    "weightName": { "$type": "fontWeight", "$value": "semi-bold" }
  },
  "scale": { "$type": "number", "$value": 1.25 },
  "motion": {
    "fast": { "$type": "duration", "$value": { "value": 150, "unit": "ms" } },
    "slow": { "$type": "duration", "$value": "0.4s" },
    "ease": { "$type": "cubicBezier", "$value": [0.2, 0, 0, 1] }
  },
  "shadow": {
    "card": {
      "$type": "shadow",
      "$value": {
        "color": "{color.hexAlpha}",
        "offsetX": { "value": 0, "unit": "px" },
        "offsetY": { "value": 4, "unit": "px" },
        "blur": { "value": 12, "unit": "px" },
        "spread": { "value": 0, "unit": "px" }
      }
    },
    "multi": {
      "$type": "shadow",
      "$value": [
        {
          "color": "#00000020",
          "offsetX": "0px",
          "offsetY": "1px",
          "blur": "2px"
        },
        {
          "color": "#ffffff40",
          "offsetX": "0px",
          "offsetY": "1px",
          "blur": "0px",
          "inset": true
        }
      ]
    }
  },
  "type": {
    "heading": {
      "$type": "typography",
      "$value": {
        "fontFamily": "{font.sans}",
        "fontSize": { "value": 24, "unit": "px" },
        "fontWeight": "bold",
        "lineHeight": 1.2,
        "letterSpacing": { "value": -0.5, "unit": "px" }
      }
    },
    "title": {
      "$value": "{type.heading}"
    }
  },
  "unsupported": {
    "$type": "gradient",
    "$value": [],
    "$extensions": { "com.example.meta": { "v": 1 } }
  }
}`

	vars, warnings, err := ParseDTCG([]byte(doc))
	if err != nil {
		t.Fatalf("ParseDTCG failed: %v", err)
	}
	if p := vars.Problems(nil); len(p) > 0 {
		t.Fatalf("Variables.Problems unexpected: %v", p)
	}

	joinedWarns := strings.Join(warnings, "\n")
	for _, want := range []string{"hex fallback", "unsupported colorSpace", "unsupported $type \"gradient\"", "com.example.meta"} {
		if !strings.Contains(joinedWarns, want) {
			t.Errorf("expected warning containing %q, got:\n%s", want, joinedWarns)
		}
	}

	res := vars.Resolve([]string{"light"}, nil)
	check := func(name, want string) {
		t.Helper()
		got, ok := res.Values[name]
		if !ok {
			t.Errorf("--%s missing (problem: %s)", name, res.Problems[name])
			return
		}
		if got.String() != want {
			t.Errorf("--%s = %q, want %q", name, got.String(), want)
		}
	}

	check("color-hex", "#3b82f6")
	check("color-hexAlpha", "#3b82f680")
	check("color-srgbObj", "#ff008080")
	check("color-hslObj", "#ff0000")
	check("color-noneComp", "#8000ff")
	check("color-labFallback", "#884422")
	check("color-brand", "#2563eb")
	check("color-brand-hover", "#1d4ed8")
	check("space-sm", "8px")
	check("space-lg", "24px")
	check("space-legacy", "12px")
	check("font-sans", "Inter, sans-serif")
	check("font-mono", "JetBrains Mono")
	check("font-weightNum", "600")
	check("font-weightName", "600")
	check("scale", "1.25")
	check("motion-fast", "150ms")
	check("motion-slow", "0.4s")
	check("motion-ease", "0.2, 0, 0, 1")
	check("shadow-card", "0px 4px 12px 0px #3b82f680")
	check("shadow-multi", "0px 1px 2px 0px #00000020, inset 0px 1px 0px 0px #ffffff40")
	check("type-heading-font-family", "Inter, sans-serif")
	check("type-heading-font-size", "24px")
	check("type-heading-font-weight", "700")
	check("type-heading-line-height", "1.2")
	check("type-heading-letter-spacing", "-0.5px")
	check("type-title-font-size", "24px")

	if vars.Has("color-labNoHex") {
		t.Error("expected color-labNoHex to be skipped")
	}
	if vars.Has("unsupported") {
		t.Error("expected unsupported gradient token to be skipped")
	}
	if val, ok := res.Values["color-oklchObj"]; !ok || val.Kind != ColorValue {
		t.Errorf("expected color-oklchObj to resolve as color, got %+v", val)
	}
	if val, ok := res.Values["color-p3Obj"]; !ok || val.Kind != ColorValue || math.Abs(val.Color.R-1) > 0.05 {
		t.Errorf("expected color-p3Obj to resolve near red, got %+v", val)
	}
	if src, ok := vars.Source("type-title-font-family", []string{"light"}); !ok || src != "var(--type-heading-font-family)" {
		t.Errorf("expected typography alias source var(--type-heading-font-family), got %q (%v)", src, ok)
	}
}

func TestParseDTCGModesAndExtensions(t *testing.T) {
	doc := `{
  "$extensions": {
    "com.scenra.modes": {
      "brand": ["coffee", "tea"]
    }
  },
  "palette": {
    "$type": "color",
    "lightBg": { "$value": "#ffffff" },
    "darkBg": { "$value": "#111827" }
  },
  "surface": {
    "$type": "color",
    "$value": "{palette.lightBg}",
    "$extensions": {
      "com.scenra.modes": {
        "light": "{palette.lightBg}",
        "dark": "{palette.darkBg}"
      }
    }
  },
  "accent": {
    "$type": "color",
    "$value": "#92400e",
    "$extensions": {
      "com.scenra.modes": {
        "coffee": "#92400e",
        "tea": "#065f46"
      }
    }
  },
  "penpotSurface": {
    "$type": "color",
    "$value": "#f8fafc",
    "$extensions": {
      "com.penpot.modes": {
        "light": "#f8fafc",
        "dark": "#0f172a"
      }
    }
  },
  "studioSurface": {
    "$type": "color",
    "$value": "#fafafa",
    "$extensions": {
      "com.tokens.studio": {
        "modes": {
          "light": "#fafafa",
          "dark": "#18181b"
        }
      }
    }
  }
}`

	vars, _, err := ParseDTCG([]byte(doc))
	if err != nil {
		t.Fatalf("ParseDTCG failed: %v", err)
	}
	if len(vars.Axes) != 1 || vars.Axes[0].Name != "brand" || !slices.Equal(vars.Axes[0].Modes, []string{"coffee", "tea"}) {
		t.Fatalf("unexpected axes: %+v", vars.Axes)
	}
	if p := vars.Problems(nil); len(p) > 0 {
		t.Fatalf("unexpected problems: %v", p)
	}

	lightCoffee := vars.Resolve([]string{"light", "coffee"}, nil)
	darkTea := vars.Resolve([]string{"dark", "tea"}, nil)
	if got := lightCoffee.Values["surface"].String(); got != "#ffffff" {
		t.Errorf("light surface = %q, want #ffffff", got)
	}
	if got := darkTea.Values["surface"].String(); got != "#111827" {
		t.Errorf("dark surface = %q, want #111827", got)
	}
	if got := lightCoffee.Values["accent"].String(); got != "#92400e" {
		t.Errorf("coffee accent = %q, want #92400e", got)
	}
	if got := darkTea.Values["accent"].String(); got != "#065f46" {
		t.Errorf("tea accent = %q, want #065f46", got)
	}
	if got := darkTea.Values["penpotSurface"].String(); got != "#0f172a" {
		t.Errorf("dark penpotSurface = %q, want #0f172a", got)
	}
	if got := darkTea.Values["studioSurface"].String(); got != "#18181b" {
		t.Errorf("dark studioSurface = %q, want #18181b", got)
	}
}

func TestParseDTCGErrors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"invalid json", `{not json`, "invalid DTCG JSON"},
		{"non-object root", `[]`, "invalid DTCG JSON"},
		{"null root", `null`, "JSON object"},
		{"self cycle", `{"a":{"$type":"color","$value":"{a}"}}`, "alias cycle"},
		{"two-node cycle", `{"a":{"$type":"color","$value":"{b}"},"b":{"$type":"color","$value":"{a}"}}`, "alias cycle"},
		{"mode cycle", `{"a":{"$type":"color","$value":"#fff","$extensions":{"com.scenra.modes":{"dark":"{b}"}}},"b":{"$type":"color","$value":"{a}"}}`, "alias cycle"},
		{"unresolved alias", `{"a":{"$type":"color","$value":"{missing.tok}"}}`, "unresolved alias"},
		{"bad alias syntax", `{"a":{"$type":"color","$value":"{unclosed"}}`, "invalid alias"},
		{"bad bezier length", `{"e":{"$type":"cubicBezier","$value":[0.1,0.2,0.3]}}`, "4 numbers"},
		{"bad bezier x", `{"e":{"$type":"cubicBezier","$value":[1.5,0,0.5,1]}}`, "[0, 1]"},
		{"bad dimension unit", `{"d":{"$type":"dimension","$value":{"value":10,"unit":"km"}}}`, "invalid dimension unit"},
		{"bad font weight", `{"w":{"$type":"fontWeight","$value":"chunky"}}`, "invalid fontWeight"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := ParseDTCG([]byte(tc.src))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}
}

func TestExportAndRoundTripDTCG(t *testing.T) {
	yamlSrc := `
modes:
  brand: [coffee, tea]
variables:
  accent: shades(#3b82f6)
  primary: var(--accent)
  surface:
    light: "#ffffff"
    dark: "#111827"
  swatch:
    coffee: "#92400e"
    tea: "#065f46"
  space:
    sm: 8px
    lg: 1.5rem
  font-sans: Inter, sans-serif
  font-weight: 700
  motion-fast: 150ms
  motion-ease: 0.2, 0, 0, 1
  shadow-card: "0px 4px 12px 0px #00000040"
  ratio: 1.5
`
	orig, err := ParseVariables([]byte(yamlSrc))
	if err != nil {
		t.Fatalf("ParseVariables failed: %v", err)
	}

	exported1, err := ExportDTCG(orig)
	if err != nil {
		t.Fatalf("ExportDTCG failed: %v", err)
	}
	exported2, err := ExportDTCG(orig)
	if err != nil {
		t.Fatalf("second ExportDTCG failed: %v", err)
	}
	if !bytes.Equal(exported1, exported2) {
		t.Fatalf("ExportDTCG is not deterministic:\n%s\nvs\n%s", exported1, exported2)
	}

	// Ensure shades() root token emitted under $root.
	var rawDoc map[string]any
	if err := json.Unmarshal(exported1, &rawDoc); err != nil {
		t.Fatalf("ExportDTCG produced invalid JSON: %v", err)
	}
	accentObj, ok := rawDoc["accent"].(map[string]any)
	if !ok || accentObj["$root"] == nil || accentObj["500"] == nil {
		t.Fatalf("expected accent.$root and accent.500 in exported DTCG, got %#v", rawDoc["accent"])
	}
	primaryObj, ok := rawDoc["primary"].(map[string]any)
	if !ok || primaryObj["$value"] != "{accent.$root}" {
		t.Fatalf("expected primary to preserve alias {accent.$root}, got %#v", rawDoc["primary"])
	}

	roundTripped, warns, err := ParseDTCG(exported1)
	if err != nil {
		t.Fatalf("ParseDTCG(ExportDTCG) failed: %v\nJSON:\n%s", err, exported1)
	}
	if len(warns) > 0 {
		t.Fatalf("unexpected warnings on round-trip: %v", warns)
	}
	if p := roundTripped.Problems(nil); len(p) > 0 {
		t.Fatalf("round-tripped Variables.Problems: %v", p)
	}

	for _, modes := range [][]string{
		{"light", "coffee"},
		{"dark", "coffee"},
		{"light", "tea"},
		{"dark", "tea"},
	} {
		r1 := orig.Resolve(modes, nil)
		r2 := roundTripped.Resolve(modes, nil)
		for _, name := range orig.Names {
			v1, ok1 := r1.Values[name]
			v2, ok2 := r2.Values[name]
			if !ok1 || !ok2 {
				t.Errorf("modes=%v --%s missing (orig=%v rt=%v)", modes, name, ok1, ok2)
				continue
			}
			if v1.String() != v2.String() {
				t.Errorf("modes=%v --%s = %q after round-trip, want %q", modes, name, v2.String(), v1.String())
			}
		}
	}

	emptyJSON, err := ExportDTCG(nil)
	if err != nil || string(emptyJSON) != "{}\n" {
		t.Errorf("ExportDTCG(nil) = (%q, %v), want ({}\\n, nil)", emptyJSON, err)
	}
}
