package figimport

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"go.yaml.in/yaml/v3"
)

// minimal 1x1 transparent PNG
var testPNGBytes = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func testFigSchema() *KiwiSchema {
	// Def indices (referenced by non-negative TypeID):
	// 0: NodeType (ENUM)
	// 1: GUID (STRUCT)
	// 2: ParentIndex (STRUCT)
	// 3: Vector (STRUCT)
	// 4: Matrix (STRUCT)
	// 5: Color (STRUCT)
	// 6: ColorStop (STRUCT)
	// 7: ImageRef (MESSAGE)
	// 8: Paint (MESSAGE)
	// 9: Effect (MESSAGE)
	// 10: FontName (STRUCT)
	// 11: LineHeight (STRUCT)
	// 12: StyleOverride (MESSAGE)
	// 13: TextData (MESSAGE)
	// 14: Path (MESSAGE)
	// 15: Blob (MESSAGE)
	// 16: GUIDPath (MESSAGE)
	// 17: SymbolOverride (MESSAGE)
	// 18: SymbolData (MESSAGE)
	// 19: ProtoEvent (MESSAGE)
	// 20: ProtoAction (MESSAGE)
	// 21: ProtoInteraction (MESSAGE)
	// 22: VariableSetMode (MESSAGE)
	// 23: VariableValueUnion (MESSAGE)
	// 24: VariableData (MESSAGE)
	// 25: VariableEntry (MESSAGE)
	// 26: VariableDataValues (MESSAGE)
	// 27: NodeChange (MESSAGE)
	// 28: Message (MESSAGE)
	return &KiwiSchema{
		Defs: []KiwiDef{
			{Name: "NodeType", Kind: KiwiEnum, Fields: []KiwiField{
				{Name: "DOCUMENT", Value: 0},
				{Name: "CANVAS", Value: 1},
				{Name: "FRAME", Value: 2},
				{Name: "RECTANGLE", Value: 3},
				{Name: "TEXT", Value: 4},
				{Name: "VECTOR", Value: 5},
				{Name: "COMPONENT", Value: 6},
				{Name: "INSTANCE", Value: 7},
				{Name: "VARIABLE_SET", Value: 8},
				{Name: "VARIABLE", Value: 9},
			}},
			{Name: "GUID", Kind: KiwiStruct, Fields: []KiwiField{
				{Name: "sessionID", TypeID: KiwiTypeUint, Value: 1},
				{Name: "localID", TypeID: KiwiTypeUint, Value: 2},
			}},
			{Name: "ParentIndex", Kind: KiwiStruct, Fields: []KiwiField{
				{Name: "guid", TypeID: 1, Value: 1},
				{Name: "position", TypeID: KiwiTypeString, Value: 2},
			}},
			{Name: "Vector", Kind: KiwiStruct, Fields: []KiwiField{
				{Name: "x", TypeID: KiwiTypeFloat, Value: 1},
				{Name: "y", TypeID: KiwiTypeFloat, Value: 2},
			}},
			{Name: "Matrix", Kind: KiwiStruct, Fields: []KiwiField{
				{Name: "m00", TypeID: KiwiTypeFloat, Value: 1},
				{Name: "m01", TypeID: KiwiTypeFloat, Value: 2},
				{Name: "m02", TypeID: KiwiTypeFloat, Value: 3},
				{Name: "m10", TypeID: KiwiTypeFloat, Value: 4},
				{Name: "m11", TypeID: KiwiTypeFloat, Value: 5},
				{Name: "m12", TypeID: KiwiTypeFloat, Value: 6},
			}},
			{Name: "Color", Kind: KiwiStruct, Fields: []KiwiField{
				{Name: "r", TypeID: KiwiTypeFloat, Value: 1},
				{Name: "g", TypeID: KiwiTypeFloat, Value: 2},
				{Name: "b", TypeID: KiwiTypeFloat, Value: 3},
				{Name: "a", TypeID: KiwiTypeFloat, Value: 4},
			}},
			{Name: "ColorStop", Kind: KiwiStruct, Fields: []KiwiField{
				{Name: "color", TypeID: 5, Value: 1},
				{Name: "position", TypeID: KiwiTypeFloat, Value: 2},
			}},
			{Name: "ImageRef", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "hash", TypeID: KiwiTypeByte, IsArray: true, Value: 1},
			}},
			{Name: "Paint", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "type", TypeID: KiwiTypeString, Value: 1},
				{Name: "color", TypeID: 5, Value: 2},
				{Name: "opacity", TypeID: KiwiTypeFloat, Value: 3},
				{Name: "visible", TypeID: KiwiTypeBool, Value: 4},
				{Name: "stops", TypeID: 6, IsArray: true, Value: 5},
				{Name: "transform", TypeID: 4, Value: 6},
				{Name: "image", TypeID: 7, Value: 7},
				{Name: "imageScaleMode", TypeID: KiwiTypeString, Value: 8},
			}},
			{Name: "Effect", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "type", TypeID: KiwiTypeString, Value: 1},
				{Name: "color", TypeID: 5, Value: 2},
				{Name: "offset", TypeID: 3, Value: 3},
				{Name: "radius", TypeID: KiwiTypeFloat, Value: 4},
				{Name: "spread", TypeID: KiwiTypeFloat, Value: 5},
				{Name: "visible", TypeID: KiwiTypeBool, Value: 6},
			}},
			{Name: "FontName", Kind: KiwiStruct, Fields: []KiwiField{
				{Name: "family", TypeID: KiwiTypeString, Value: 1},
				{Name: "style", TypeID: KiwiTypeString, Value: 2},
			}},
			{Name: "LineHeight", Kind: KiwiStruct, Fields: []KiwiField{
				{Name: "value", TypeID: KiwiTypeFloat, Value: 1},
				{Name: "units", TypeID: KiwiTypeString, Value: 2},
			}},
			{Name: "StyleOverride", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "styleID", TypeID: KiwiTypeUint, Value: 1},
				{Name: "fontName", TypeID: 10, Value: 2},
				{Name: "fontSize", TypeID: KiwiTypeFloat, Value: 3},
				{Name: "fillPaints", TypeID: 8, IsArray: true, Value: 4},
			}},
			{Name: "TextData", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "characters", TypeID: KiwiTypeString, Value: 1},
				{Name: "characterStyleIDs", TypeID: KiwiTypeUint, IsArray: true, Value: 2},
				{Name: "styleOverrideTable", TypeID: 12, IsArray: true, Value: 3},
			}},
			{Name: "Path", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "windingRule", TypeID: KiwiTypeString, Value: 1},
				{Name: "commandsBlob", TypeID: KiwiTypeUint, Value: 2},
			}},
			{Name: "Blob", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "bytes", TypeID: KiwiTypeByte, IsArray: true, Value: 1},
			}},
			{Name: "GUIDPath", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "guids", TypeID: 1, IsArray: true, Value: 1},
			}},
			{Name: "SymbolOverride", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "guidPath", TypeID: 16, Value: 1},
				{Name: "textData", TypeID: 13, Value: 2},
			}},
			{Name: "SymbolData", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "symbolID", TypeID: 1, Value: 1},
				{Name: "symbolOverrides", TypeID: 17, IsArray: true, Value: 2},
			}},
			{Name: "ProtoEvent", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "interactionType", TypeID: KiwiTypeString, Value: 1},
			}},
			{Name: "ProtoAction", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "navigationType", TypeID: KiwiTypeString, Value: 1},
				{Name: "transitionNodeID", TypeID: 1, Value: 2},
				{Name: "transitionType", TypeID: KiwiTypeString, Value: 3},
				{Name: "easingType", TypeID: KiwiTypeString, Value: 4},
				{Name: "easingFunction", TypeID: 4, Value: 5},
			}},
			{Name: "ProtoInteraction", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "event", TypeID: 19, Value: 1},
				{Name: "actions", TypeID: 20, IsArray: true, Value: 2},
			}},
			{Name: "VariableSetMode", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "id", TypeID: 1, Value: 1},
				{Name: "name", TypeID: KiwiTypeString, Value: 2},
			}},
			{Name: "VariableValueUnion", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "colorValue", TypeID: 5, Value: 1},
				{Name: "floatValue", TypeID: KiwiTypeFloat, Value: 2},
				{Name: "textValue", TypeID: KiwiTypeString, Value: 3},
				{Name: "boolValue", TypeID: KiwiTypeBool, Value: 4},
			}},
			{Name: "VariableData", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "dataType", TypeID: KiwiTypeString, Value: 1},
				{Name: "value", TypeID: 23, Value: 2},
			}},
			{Name: "VariableEntry", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "modeID", TypeID: 1, Value: 1},
				{Name: "variableData", TypeID: 24, Value: 2},
			}},
			{Name: "VariableDataValues", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "entries", TypeID: 25, IsArray: true, Value: 1},
			}},
			{Name: "NodeChange", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "guid", TypeID: 1, Value: 1},
				{Name: "parentIndex", TypeID: 2, Value: 2},
				{Name: "type", TypeID: 0, Value: 3},
				{Name: "name", TypeID: KiwiTypeString, Value: 4},
				{Name: "visible", TypeID: KiwiTypeBool, Value: 5},
				{Name: "size", TypeID: 3, Value: 6},
				{Name: "transform", TypeID: 4, Value: 7},
				{Name: "opacity", TypeID: KiwiTypeFloat, Value: 8},
				{Name: "clipsContent", TypeID: KiwiTypeBool, Value: 9},
				{Name: "stackMode", TypeID: KiwiTypeString, Value: 10},
				{Name: "stackSpacing", TypeID: KiwiTypeFloat, Value: 11},
				{Name: "stackHorizontalPadding", TypeID: KiwiTypeFloat, Value: 12},
				{Name: "stackVerticalPadding", TypeID: KiwiTypeFloat, Value: 13},
				{Name: "stackPrimaryAlignItems", TypeID: KiwiTypeString, Value: 14},
				{Name: "stackCounterAlignItems", TypeID: KiwiTypeString, Value: 15},
				{Name: "cornerRadius", TypeID: KiwiTypeFloat, Value: 16},
				{Name: "fillPaints", TypeID: 8, IsArray: true, Value: 17},
				{Name: "effects", TypeID: 9, IsArray: true, Value: 18},
				{Name: "textData", TypeID: 13, Value: 19},
				{Name: "fontName", TypeID: 10, Value: 20},
				{Name: "fontSize", TypeID: KiwiTypeFloat, Value: 21},
				{Name: "lineHeight", TypeID: 11, Value: 22},
				{Name: "fillGeometry", TypeID: 14, IsArray: true, Value: 23},
				{Name: "symbolData", TypeID: 18, Value: 24},
				{Name: "prototypeInteractions", TypeID: 21, IsArray: true, Value: 25},
				{Name: "variableSetModes", TypeID: 22, IsArray: true, Value: 26},
				{Name: "variableSetID", TypeID: 1, Value: 27},
				{Name: "variableResolvedType", TypeID: KiwiTypeString, Value: 28},
				{Name: "variableDataValues", TypeID: 26, Value: 29},
			}},
			{Name: "Message", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "nodeChanges", TypeID: 27, IsArray: true, Value: 1},
				{Name: "blobs", TypeID: 15, IsArray: true, Value: 2},
			}},
		},
	}
}

func guidMap(s, l uint32) map[string]any {
	return map[string]any{"sessionID": s, "localID": l}
}

func parentMap(s, l uint32, pos string) map[string]any {
	return map[string]any{"guid": guidMap(s, l), "position": pos}
}

func vecMap(x, y float32) map[string]any {
	return map[string]any{"x": x, "y": y}
}

func matMap(m00, m01, m02, m10, m11, m12 float32) map[string]any {
	return map[string]any{"m00": m00, "m01": m01, "m02": m02, "m10": m10, "m11": m11, "m12": m12}
}

func colMap(r, g, b, a float32) map[string]any {
	return map[string]any{"r": r, "g": g, "b": b, "a": a}
}

func encodeCommandsBlob() []byte {
	var buf bytes.Buffer
	writeF32 := func(f float32) {
		_ = binary.Write(&buf, binary.LittleEndian, f)
	}
	buf.WriteByte(1) // MOVE_TO
	writeF32(0)
	writeF32(12)
	buf.WriteByte(2) // LINE_TO
	writeF32(12)
	writeF32(0)
	buf.WriteByte(4) // CUBIC_TO
	writeF32(16)
	writeF32(0)
	writeF32(24)
	writeF32(8)
	writeF32(24)
	writeF32(12)
	buf.WriteByte(0) // CLOSE
	return buf.Bytes()
}

func deflateRaw(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	fw, err := flate.NewWriter(&buf, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := fw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildCanvasFigBytes(t *testing.T, imageHash []byte) []byte {
	t.Helper()
	schema := testFigSchema()
	schemaBin, err := EncodeSchema(schema)
	if err != nil {
		t.Fatal(err)
	}

	hello := "Hello Scenra"
	styleIDs := make([]any, len([]rune(hello)))
	for i := range styleIDs {
		if i >= 6 {
			styleIDs[i] = uint32(1)
		} else {
			styleIDs[i] = uint32(0)
		}
	}

	msg := map[string]any{
		"blobs": []any{
			map[string]any{"bytes": encodeCommandsBlob()},
		},
		"nodeChanges": []any{
			map[string]any{
				"guid": guidMap(0, 1),
				"type": "DOCUMENT",
				"name": "Document",
			},
			map[string]any{
				"guid":        guidMap(0, 2),
				"parentIndex": parentMap(0, 1, "!"),
				"type":        "CANVAS",
				"name":        "Mobile App",
			},
			// Component: Primary Button
			map[string]any{
				"guid":                   guidMap(1, 10),
				"parentIndex":            parentMap(0, 2, "a"),
				"type":                   "COMPONENT",
				"name":                   "Primary Button",
				"size":                   vecMap(200, 48),
				"transform":              matMap(1, 0, 0, 0, 1, 0),
				"stackMode":              "HORIZONTAL",
				"stackPrimaryAlignItems": "CENTER",
				"stackCounterAlignItems": "CENTER",
				"cornerRadius":           float32(12),
				"fillPaints": []any{
					map[string]any{
						"type":    "SOLID",
						"color":   colMap(0.145, 0.388, 0.922, 1),
						"opacity": float32(1),
						"visible": true,
					},
				},
			},
			map[string]any{
				"guid":        guidMap(1, 11),
				"parentIndex": parentMap(1, 10, "!"),
				"type":        "TEXT",
				"name":        "Label",
				"size":        vecMap(80, 20),
				"transform":   matMap(1, 0, 0, 0, 1, 0),
				"fontName":    map[string]any{"family": "Inter", "style": "SemiBold"},
				"fontSize":    float32(15),
				"fillPaints": []any{
					map[string]any{"type": "SOLID", "color": colMap(1, 1, 1, 1), "opacity": float32(1), "visible": true},
				},
				"textData": map[string]any{"characters": "Continue"},
			},
			// Screen 1: Home
			map[string]any{
				"guid":                   guidMap(1, 1),
				"parentIndex":            parentMap(0, 2, "b"),
				"type":                   "FRAME",
				"name":                   "Home",
				"visible":                true,
				"clipsContent":           true,
				"size":                   vecMap(390, 844),
				"transform":              matMap(1, 0, 0, 0, 1, 0),
				"stackMode":              "VERTICAL",
				"stackSpacing":           float32(16),
				"stackHorizontalPadding": float32(20),
				"stackVerticalPadding":   float32(24),
				"fillPaints": []any{
					map[string]any{"type": "SOLID", "color": colMap(1, 1, 1, 1), "opacity": float32(1), "visible": true},
				},
			},
			// Gradient card with drop shadow
			map[string]any{
				"guid":         guidMap(1, 2),
				"parentIndex":  parentMap(1, 1, "a"),
				"type":         "RECTANGLE",
				"name":         "Hero Card",
				"size":         vecMap(350, 160),
				"transform":    matMap(1, 0, 0, 0, 1, 0),
				"cornerRadius": float32(20),
				"fillPaints": []any{
					map[string]any{
						"type":      "GRADIENT_LINEAR",
						"opacity":   float32(1),
						"visible":   true,
						"transform": matMap(1, 0, 0, 0, 1, 0),
						"stops": []any{
							map[string]any{"color": colMap(0.15, 0.39, 0.92, 1), "position": float32(0)},
							map[string]any{"color": colMap(0.49, 0.23, 0.93, 1), "position": float32(1)},
						},
					},
				},
				"effects": []any{
					map[string]any{
						"type":    "DROP_SHADOW",
						"visible": true,
						"color":   colMap(0, 0, 0, 0.16),
						"offset":  vecMap(0, 8),
						"radius":  float32(24),
						"spread":  float32(0),
					},
				},
			},
			// Rich text node
			map[string]any{
				"guid":        guidMap(1, 3),
				"parentIndex": parentMap(1, 1, "b"),
				"type":        "TEXT",
				"name":        "Headline",
				"size":        vecMap(350, 32),
				"transform":   matMap(1, 0, 0, 0, 1, 0),
				"fontName":    map[string]any{"family": "CustomDisplayFont", "style": "Regular"},
				"fontSize":    float32(24),
				"lineHeight":  map[string]any{"value": float32(32), "units": "PIXELS"},
				"fillPaints": []any{
					map[string]any{"type": "SOLID", "color": colMap(0.07, 0.09, 0.15, 1), "opacity": float32(1), "visible": true},
				},
				"textData": map[string]any{
					"characters":        hello,
					"characterStyleIDs": styleIDs,
					"styleOverrideTable": []any{
						map[string]any{
							"styleID":  uint32(1),
							"fontName": map[string]any{"family": "Inter", "style": "Bold"},
							"fontSize": float32(24),
							"fillPaints": []any{
								map[string]any{"type": "SOLID", "color": colMap(0.145, 0.388, 0.922, 1), "opacity": float32(1), "visible": true},
							},
						},
					},
				},
			},
			// Vector node referencing blob 0
			map[string]any{
				"guid":        guidMap(1, 4),
				"parentIndex": parentMap(1, 1, "c"),
				"type":        "VECTOR",
				"name":        "Mark",
				"size":        vecMap(24, 24),
				"transform":   matMap(1, 0, 0, 0, 1, 0),
				"fillPaints": []any{
					map[string]any{"type": "SOLID", "color": colMap(0.1, 0.6, 0.4, 1), "opacity": float32(1), "visible": true},
				},
				"fillGeometry": []any{
					map[string]any{"windingRule": "NONZERO", "commandsBlob": uint32(0)},
				},
			},
			// Embedded image rectangle
			map[string]any{
				"guid":        guidMap(1, 5),
				"parentIndex": parentMap(1, 1, "d"),
				"type":        "RECTANGLE",
				"name":        "Photo",
				"size":        vecMap(120, 120),
				"transform":   matMap(1, 0, 0, 0, 1, 0),
				"fillPaints": []any{
					map[string]any{
						"type":           "IMAGE",
						"visible":        true,
						"opacity":        float32(1),
						"imageScaleMode": "FILL",
						"image":          map[string]any{"hash": imageHash},
					},
				},
			},
			// Unsupported diamond gradient rect to assert warning reporting
			map[string]any{
				"guid":        guidMap(1, 6),
				"parentIndex": parentMap(1, 1, "e"),
				"type":        "RECTANGLE",
				"name":        "Diamond Accent",
				"size":        vecMap(48, 48),
				"transform":   matMap(1, 0, 0, 0, 1, 0),
				"fillPaints": []any{
					map[string]any{
						"type":    "GRADIENT_DIAMOND",
						"visible": true,
						"opacity": float32(1),
						"stops": []any{
							map[string]any{"color": colMap(1, 0.5, 0, 1), "position": float32(0)},
							map[string]any{"color": colMap(1, 0, 0.5, 1), "position": float32(1)},
						},
					},
				},
			},
			// Component Instance with override + ON_CLICK spring navigation to Details
			map[string]any{
				"guid":        guidMap(1, 7),
				"parentIndex": parentMap(1, 1, "f"),
				"type":        "INSTANCE",
				"name":        "Start Button",
				"size":        vecMap(200, 48),
				"transform":   matMap(1, 0, 0, 0, 1, 0),
				"symbolData": map[string]any{
					"symbolID": guidMap(1, 10),
					"symbolOverrides": []any{
						map[string]any{
							"guidPath": map[string]any{"guids": []any{guidMap(1, 11)}},
							"textData": map[string]any{"characters": "Get Started"},
						},
					},
				},
				"prototypeInteractions": []any{
					map[string]any{
						"event": map[string]any{"interactionType": "ON_CLICK"},
						"actions": []any{
							map[string]any{
								"navigationType":   "NAVIGATE",
								"transitionNodeID": guidMap(1, 20),
								"transitionType":   "SMART_ANIMATE",
								"easingType":       "CUSTOM_SPRING",
								"easingFunction":   matMap(1, 300, 0, 22, 0, 0),
							},
						},
					},
				},
			},
			// Screen 2: Details
			map[string]any{
				"guid":        guidMap(1, 20),
				"parentIndex": parentMap(0, 2, "c"),
				"type":        "FRAME",
				"name":        "Details",
				"visible":     true,
				"size":        vecMap(390, 844),
				"transform":   matMap(1, 0, 0, 0, 1, 470),
				"stackMode":   "VERTICAL",
			},
			// Variable collection with Light & Dark modes
			map[string]any{
				"guid": guidMap(2, 1),
				"type": "VARIABLE_SET",
				"name": "Theme",
				"variableSetModes": []any{
					map[string]any{"id": guidMap(2, 10), "name": "Light"},
					map[string]any{"id": guidMap(2, 11), "name": "Dark"},
				},
			},
			map[string]any{
				"guid":                 guidMap(2, 2),
				"type":                 "VARIABLE",
				"name":                 "brand/primary",
				"variableSetID":        guidMap(2, 1),
				"variableResolvedType": "COLOR",
				"variableDataValues": map[string]any{
					"entries": []any{
						map[string]any{
							"modeID": guidMap(2, 10),
							"variableData": map[string]any{
								"dataType": "COLOR",
								"value":    map[string]any{"colorValue": colMap(0.145, 0.388, 0.922, 1)},
							},
						},
						map[string]any{
							"modeID": guidMap(2, 11),
							"variableData": map[string]any{
								"dataType": "COLOR",
								"value":    map[string]any{"colorValue": colMap(0.376, 0.647, 0.980, 1)},
							},
						},
					},
				},
			},
		},
	}

	msgBin, err := EncodeMessage(schema, "Message", msg)
	if err != nil {
		t.Fatal(err)
	}
	schemaComp := deflateRaw(t, schemaBin)
	msgComp := deflateRaw(t, msgBin)

	var out bytes.Buffer
	out.WriteString("fig-kiwi")
	_ = binary.Write(&out, binary.LittleEndian, uint32(106))
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(schemaComp)))
	out.Write(schemaComp)
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(msgComp)))
	out.Write(msgComp)
	return out.Bytes()
}

func buildFigZip(t *testing.T, canvas []byte, imgHex string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	w, err := zw.Create("canvas.fig")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(canvas); err != nil {
		t.Fatal(err)
	}
	mw, err := zw.Create("meta.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = mw.Write([]byte(`{"file_name":"Demo Design"}`))

	iw, err := zw.Create("images/" + imgHex)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = iw.Write(testPNGBytes)

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestKiwiRoundTrip(t *testing.T) {
	schema := &KiwiSchema{
		Defs: []KiwiDef{
			{Name: "Color", Kind: KiwiEnum, Fields: []KiwiField{
				{Name: "RED", Value: 0},
				{Name: "BLUE", Value: 3},
			}},
			{Name: "Pair", Kind: KiwiStruct, Fields: []KiwiField{
				{Name: "a", TypeID: KiwiTypeInt, Value: 1},
				{Name: "b", TypeID: KiwiTypeFloat, Value: 2},
			}},
			{Name: "Message", Kind: KiwiMessage, Fields: []KiwiField{
				{Name: "flag", TypeID: KiwiTypeBool, Value: 1},
				{Name: "tiny", TypeID: KiwiTypeByte, Value: 2},
				{Name: "signed", TypeID: KiwiTypeInt, Value: 3},
				{Name: "unsigned", TypeID: KiwiTypeUint, Value: 4},
				{Name: "fzero", TypeID: KiwiTypeFloat, Value: 5},
				{Name: "fneg", TypeID: KiwiTypeFloat, Value: 6},
				{Name: "text", TypeID: KiwiTypeString, Value: 7},
				{Name: "i64min", TypeID: KiwiTypeInt64, Value: 8},
				{Name: "u64max", TypeID: KiwiTypeUint64, Value: 9},
				{Name: "color", TypeID: 0, Value: 10},
				{Name: "pair", TypeID: 1, Value: 11},
				{Name: "raw", TypeID: KiwiTypeByte, IsArray: true, Value: 12},
			}},
		},
	}
	rawSchema, err := EncodeSchema(schema)
	if err != nil {
		t.Fatal(err)
	}
	decodedSchema, err := DecodeSchema(rawSchema)
	if err != nil {
		t.Fatal(err)
	}
	input := map[string]any{
		"flag":     true,
		"tiny":     byte(200),
		"signed":   int32(-12345),
		"unsigned": uint32(98765),
		"fzero":    float32(0),
		"fneg":     float32(-3.25),
		"text":     "hello kiwi",
		"i64min":   int64(math.MinInt64),
		"u64max":   uint64(math.MaxUint64),
		"color":    "BLUE",
		"pair":     map[string]any{"a": int32(-2), "b": float32(1.5)},
		"raw":      []byte{1, 2, 3, 4},
	}
	encoded, err := EncodeMessage(decodedSchema, "Message", input)
	if err != nil {
		t.Fatal(err)
	}
	val, err := DecodeMessage(decodedSchema, "Message", encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !val.Bool("flag") || val.String("text") != "hello kiwi" || val.String("color") != "BLUE" {
		t.Fatalf("unexpected decoded fields: %#v", val.Map())
	}
	if got, _ := val.Int("signed"); got != -12345 {
		t.Fatalf("signed = %d, want -12345", got)
	}
	if got, _ := val.Int("i64min"); got != math.MinInt64 {
		t.Fatalf("i64min = %d, want %d", got, int64(math.MinInt64))
	}
	if got, _ := val.Uint("u64max"); got != math.MaxUint64 {
		t.Fatalf("u64max = %d, want %d", got, uint64(math.MaxUint64))
	}
	if got, _ := val.Float("fzero"); got != 0 {
		t.Fatalf("fzero = %g, want 0", got)
	}
	if got, _ := val.Float("fneg"); got != -3.25 {
		t.Fatalf("fneg = %g, want -3.25", got)
	}
	if !bytes.Equal(val.Bytes("raw"), []byte{1, 2, 3, 4}) {
		t.Fatalf("raw = %v", val.Bytes("raw"))
	}
}

func TestParseAndConvertFigArchive(t *testing.T) {
	imgHash := []byte{0xde, 0xad, 0xbe, 0xef, 0x01, 0x02, 0x03, 0x04}
	imgHex := hex.EncodeToString(imgHash)
	canvas := buildCanvasFigBytes(t, imgHash)
	archive := buildFigZip(t, canvas, imgHex)

	doc, err := ParseFigBytes(archive, "fallback", ImportOptions{})
	if err != nil {
		t.Fatalf("ParseFigBytes: %v", err)
	}
	if doc.Name != "Demo Design" || doc.Prelude != "fig-kiwi" || doc.Version != 106 {
		t.Fatalf("unexpected doc header: %+v", doc)
	}

	out, report, err := Convert(doc, ImportOptions{})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if report.Screens != 2 || report.Components != 1 || report.Instances != 1 || report.RichTextNodes != 1 || report.VectorNodes != 1 || report.Images != 1 || report.Variables != 1 || report.Interactions != 1 || report.MotionPresets != 1 {
		t.Fatalf("unexpected report counts: %+v", report)
	}

	hasDiamondWarn := false
	hasFontWarn := false
	for _, w := range report.Warnings {
		if w.Code == "unsupported_diamond_gradient" {
			hasDiamondWarn = true
		}
		if w.Code == "missing_font" {
			hasFontWarn = true
		}
	}
	if !hasDiamondWarn || !hasFontWarn {
		t.Fatalf("expected diamond gradient and missing font warnings, got %+v", report.Warnings)
	}

	for rel, data := range out.Files {
		if strings.HasSuffix(rel, ".scenra") {
			if _, err := flowfile.Parse(string(data)); err != nil {
				t.Fatalf("flowfile.Parse(%s) failed: %v\n%s", rel, err, string(data))
			}
		}
	}
	if home := string(out.Files["home.scenra"]); !strings.Contains(home, "rich ") || !strings.Contains(home, `use "primary-button"`) || !strings.Contains(home, `label="Get Started"`) || !strings.Contains(home, `tap="open details"`) {
		t.Fatalf("unexpected home.scenra:\n%s", home)
	}
	if _, ok := out.Files["assets/"+imgHex+".png"]; !ok {
		t.Fatalf("expected embedded PNG under assets/%s.png", imgHex)
	}

	vars, err := flowfile.ParseVariables(out.Files[flowfile.VariablesFile])
	if err != nil {
		t.Fatalf("ParseVariables failed: %v\n%s", err, string(out.Files[flowfile.VariablesFile]))
	}
	if probs := vars.Problems(nil); len(probs) > 0 {
		t.Fatalf("variable problems: %v", probs)
	}

	motion, err := flowfile.ParseMotion(out.Files[flowfile.MotionFile])
	if err != nil {
		t.Fatalf("ParseMotion failed: %v\n%s", err, string(out.Files[flowfile.MotionFile]))
	}
	if len(motion.Springs) != 1 {
		t.Fatalf("expected 1 spring preset, got %d", len(motion.Springs))
	}

	var board boardFile
	if err := yaml.Unmarshal(out.Files[".scenra-board.yaml"], &board); err != nil {
		t.Fatalf("parse .scenra-board.yaml: %v", err)
	}
	if len(board.Items) != 3 {
		t.Fatalf("expected 3 board items (2 screens + 1 component), got %d", len(board.Items))
	}

	dest := t.TempDir()
	if err := WriteProject(out, dest); err != nil {
		t.Fatalf("WriteProject: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "home.scenra")); err != nil {
		t.Fatalf("expected written home.scenra: %v", err)
	}
}

func TestParseAndConvertRawCanvasFig(t *testing.T) {
	imgHash := []byte{0x01, 0x02, 0x03, 0x04}
	canvas := buildCanvasFigBytes(t, imgHash)

	doc, err := ParseFigBytes(canvas, "Raw", ImportOptions{})
	if err != nil {
		t.Fatalf("ParseFigBytes raw: %v", err)
	}
	out, report, err := Convert(doc, ImportOptions{ExtractVectorAssets: true})
	if err != nil {
		t.Fatalf("Convert raw: %v", err)
	}
	if report.Screens != 2 || report.VectorNodes != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	if _, ok := out.Files["assets/icons/mark.svg"]; !ok {
		t.Fatalf("expected extracted icon SVG asset")
	}
	for rel, data := range out.Files {
		if strings.HasSuffix(rel, ".scenra") {
			if _, err := flowfile.Parse(string(data)); err != nil {
				t.Fatalf("flowfile.Parse(%s) failed: %v", rel, err)
			}
		}
	}
}

func TestParseAndConvertRESTJSON(t *testing.T) {
	fileJSON := `{
		"name": "REST App",
		"components": {
			"10:1": {"key": "btn-key", "name": "Button"}
		},
		"document": {
			"id": "0:0",
			"name": "Document",
			"type": "DOCUMENT",
			"children": [
				{
					"id": "0:1",
					"name": "Screens",
					"type": "CANVAS",
					"children": [
						{
							"id": "10:1",
							"name": "Button",
							"type": "COMPONENT",
							"absoluteBoundingBox": {"x": 0, "y": 0, "width": 160, "height": 44},
							"layoutMode": "HORIZONTAL",
							"primaryAxisAlignItems": "CENTER",
							"counterAxisAlignItems": "CENTER",
							"cornerRadius": 10,
							"fills": [{"type": "SOLID", "color": {"r": 0.1, "g": 0.4, "b": 0.9, "a": 1}}],
							"children": [
								{
									"id": "10:2",
									"name": "Title",
									"type": "TEXT",
									"characters": "Save",
									"absoluteBoundingBox": {"x": 40, "y": 12, "width": 80, "height": 20},
									"style": {"fontFamily": "Inter", "fontSize": 14, "fontWeight": 600},
									"fills": [{"type": "SOLID", "color": {"r": 1, "g": 1, "b": 1, "a": 1}}]
								}
							]
						},
						{
							"id": "1:1",
							"name": "Settings",
							"type": "FRAME",
							"absoluteBoundingBox": {"x": 100, "y": 50, "width": 390, "height": 844},
							"layoutMode": "VERTICAL",
							"itemSpacing": 12,
							"paddingTop": 16,
							"paddingRight": 16,
							"paddingBottom": 16,
							"paddingLeft": 16,
							"clipsContent": true,
							"children": [
								{
									"id": "1:2",
									"name": "Note",
									"type": "TEXT",
									"characters": "Tap Save",
									"absoluteBoundingBox": {"x": 116, "y": 66, "width": 120, "height": 20},
									"style": {"fontFamily": "Inter", "fontSize": 16, "fontWeight": 400},
									"characterStyleOverrides": [0, 0, 0, 0, 1, 1, 1, 1],
									"styleOverrideTable": {
										"1": {"fontWeight": 700}
									},
									"fills": [{"type": "SOLID", "color": {"r": 0.1, "g": 0.1, "b": 0.1, "a": 1}}]
								},
								{
									"id": "1:3",
									"name": "Save Action",
									"type": "INSTANCE",
									"componentId": "10:1",
									"absoluteBoundingBox": {"x": 116, "y": 98, "width": 160, "height": 44},
									"interactions": [
										{
											"trigger": {"type": "ON_CLICK"},
											"actions": [
												{
													"type": "NODE",
													"navigation": "NAVIGATE",
													"destinationId": "2:1",
													"transition": {
														"type": "DISSOLVE",
														"duration": 0.25,
														"easing": {"type": "EASE_OUT"}
													}
												}
											]
										}
									]
								}
							]
						},
						{
							"id": "2:1",
							"name": "Done",
							"type": "FRAME",
							"absoluteBoundingBox": {"x": 540, "y": 50, "width": 390, "height": 844},
							"layoutMode": "VERTICAL"
						}
					]
				}
			]
		}
	}`
	varsJSON := `{
		"meta": {
			"variableCollections": {
				"col1": {
					"id": "col1",
					"name": "Theme",
					"defaultModeId": "m1",
					"modes": [
						{"modeId": "m1", "name": "Light"},
						{"modeId": "m2", "name": "Dark"}
					],
					"variableIds": ["v1", "v2"]
				}
			},
			"variables": {
				"v1": {
					"id": "v1",
					"name": "surface/bg",
					"resolvedType": "COLOR",
					"variableCollectionId": "col1",
					"valuesByMode": {
						"m1": {"r": 1, "g": 1, "b": 1, "a": 1},
						"m2": {"r": 0.09, "g": 0.09, "b": 0.11, "a": 1}
					}
				},
				"v2": {
					"id": "v2",
					"name": "space/card",
					"resolvedType": "FLOAT",
					"variableCollectionId": "col1",
					"valuesByMode": {
						"m1": 16,
						"m2": 16
					}
				}
			}
		}
	}`

	doc, err := ParseRESTJSON([]byte(fileJSON))
	if err != nil {
		t.Fatalf("ParseRESTJSON: %v", err)
	}
	if err := AttachVariablesJSON(doc, []byte(varsJSON)); err != nil {
		t.Fatalf("AttachVariablesJSON: %v", err)
	}
	out, report, err := Convert(doc, ImportOptions{})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if report.Screens != 2 || report.Components != 1 || report.Instances != 1 || report.RichTextNodes != 1 || report.Variables != 2 || report.Interactions != 1 || report.MotionPresets != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	for rel, data := range out.Files {
		if strings.HasSuffix(rel, ".scenra") {
			if _, err := flowfile.Parse(string(data)); err != nil {
				t.Fatalf("flowfile.Parse(%s) failed: %v\n%s", rel, err, string(data))
			}
		}
	}
	vars, err := flowfile.ParseVariables(out.Files[flowfile.VariablesFile])
	if err != nil {
		t.Fatalf("ParseVariables failed: %v\n%s", err, string(out.Files[flowfile.VariablesFile]))
	}
	if probs := vars.Problems(nil); len(probs) > 0 {
		t.Fatalf("variable problems: %v", probs)
	}
	if _, err := flowfile.ParseMotion(out.Files[flowfile.MotionFile]); err != nil {
		t.Fatalf("ParseMotion failed: %v\n%s", err, string(out.Files[flowfile.MotionFile]))
	}
}

func TestZstdHookAndMissingDecoderError(t *testing.T) {
	fakePayload := []byte("decompressed-kiwi-bytes")
	fakeZstd := append(append([]byte(nil), zstdMagic...), []byte("fake-frame")...)
	called := false
	got, used, err := decompressFigChunk(fakeZstd, ImportOptions{
		ZstdDecompress: func(src []byte) ([]byte, error) {
			called = true
			if !bytes.Equal(src, fakeZstd) {
				return nil, errors.New("unexpected input")
			}
			return fakePayload, nil
		},
	})
	if err != nil || !used || !called || !bytes.Equal(got, fakePayload) {
		t.Fatalf("hook decompress failed: used=%v called=%v err=%v got=%q", used, called, err, got)
	}

	t.Setenv("PATH", t.TempDir())
	if _, _, err := decompressFigChunk(fakeZstd, ImportOptions{}); err == nil || !strings.Contains(err.Error(), "zstd") {
		t.Fatalf("expected missing zstd error, got %v", err)
	}
}
