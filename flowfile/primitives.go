package flowfile

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Scroll container enum values.
var (
	ScrollAxes  = []string{"y", "x", "both"}
	ScrollSnaps = []string{"none", "page", "start", "center"}
	Scrollbars  = []string{"auto", "always", "hidden"}
)

// ChartTypes are the chart visualizations supported by chart's type=.
var ChartTypes = []string{
	"line", "area", "bar", "stacked", "grouped", "hbar",
	"pie", "donut", "scatter", "heatmap", "radar", "sankey",
	"treemap", "sparkline",
}

// ChartLegends are the values accepted by chart's legend=.
var ChartLegends = []string{"true", "false", "top", "bottom", "left", "right", "none"}

// TableSelectables are the values accepted by table's selectable=.
var TableSelectables = []string{"none", "row", "multi", "cell"}

// CalendarModes and CalendarWeekStarts enumerate calendar's mode= and weekStart= values.
var (
	CalendarModes      = []string{"single", "range", "month"}
	CalendarWeekStarts = []string{"mon", "sun"}
)

// MapThemes enumerates map's theme= values.
var MapThemes = []string{"light", "dark", "muted"}

// OverlayKinds and OverlaySides enumerate overlay's kind= and side= values.
var (
	OverlayKinds = []string{"sheet", "dialog", "popover", "drawer", "toast"}
	OverlaySides = []string{"bottom", "left", "right", "top", "center"}
)

// ControlKinds are the interactive client control element kinds.
var ControlKinds = []string{
	"switch", "slider", "input", "select", "checkbox",
	"radio", "segmented", "progress", "avatar",
}

// primitiveAttrs lists the new element attributes introduced here that are
// not already defined in commonAttrs, useAttrs, modelAttrs, or media specs
// (so src, key, mode, variant, and grid keep their existing reservation rules).
var primitiveAttrs = []string{
	"axis", "snap", "scrollbar", "sticky",
	"type", "data", "x", "y", "series", "legend", "axes", "tooltip", "smooth", "inner", "colors",
	"columns", "rows", "striped", "sortable", "selectable", "pinLeft", "pinRight",
	"selected", "months", "weekStart",
	"center", "zoom", "pins", "route", "theme",
	"kind", "open", "side", "trigger",
	"label", "placeholder", "value", "options", "min", "max", "step", "checked", "disabled", "multiline", "ring",
}

// IsControlKind reports whether kind is an interactive client control element.
func IsControlKind(kind string) bool {
	return slices.Contains(ControlKinds, kind)
}

// IsContainerKind reports whether kind holds child elements up to its end line.
func IsContainerKind(kind string) bool {
	spec, ok := Spec(kind)
	return ok && spec.Holds
}

// ParseOptions splits an options or list attribute into trimmed entries.
// It accepts a JSON string array, a pipe-separated list, or a comma-separated list.
func ParseOptions(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "[") {
		var items []string
		if err := json.Unmarshal([]byte(s), &items); err == nil {
			out := make([]string, 0, len(items))
			for _, item := range items {
				if trimmed := strings.TrimSpace(item); trimmed != "" {
					out = append(out, trimmed)
				}
			}
			return out
		}
	}
	sep := ","
	if strings.Contains(s, "|") {
		sep = "|"
	}
	parts := strings.Split(s, sep)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// ChartPoint is one row of parsed chart data keyed by column name.
type ChartPoint struct {
	Fields  map[string]string
	Numeric map[string]float64
}

// ChartSeries is a named numeric sequence aligned with ChartSpec.Labels.
type ChartSeries struct {
	Name   string
	Values []float64
}

// ChartSpec is the parsed representation of a chart element.
type ChartSpec struct {
	Type    string
	Src     string
	XField  string
	YFields []string
	Series  string
	Legend  string
	Grid    *bool
	Axes    *bool
	Tooltip *bool
	Smooth  *bool
	Inner   *float64
	Colors  []string
	Columns []string
	Labels  []string
	Rows    []ChartPoint
	Data    []ChartSeries
}

// ParseChartData parses a chart element's attributes and optional inline data.
func ParseChartData(el Element) (ChartSpec, error) {
	if el.Kind != "chart" {
		return ChartSpec{}, fmt.Errorf("element is %s, not chart", el.Kind)
	}
	spec := ChartSpec{
		Type:   el.Attr("type"),
		Src:    el.Attr("src"),
		XField: strings.TrimSpace(el.Attr("x")),
		Series: strings.TrimSpace(el.Attr("series")),
		Legend: el.Attr("legend"),
	}
	if spec.Type != "" && !slices.Contains(ChartTypes, spec.Type) {
		return ChartSpec{}, fmt.Errorf("unknown chart type %q; use one of %s", spec.Type, strings.Join(ChartTypes, ", "))
	}
	if spec.Legend != "" && !slices.Contains(ChartLegends, spec.Legend) {
		return ChartSpec{}, fmt.Errorf("unknown legend %q; use one of %s", spec.Legend, strings.Join(ChartLegends, ", "))
	}
	if y := el.Attr("y"); strings.TrimSpace(y) != "" {
		spec.YFields = ParseOptions(y)
	}
	if c := el.Attr("colors"); strings.TrimSpace(c) != "" {
		spec.Colors = ParseOptions(c)
	}
	for _, entry := range []struct {
		name string
		dst  **bool
	}{
		{"grid", &spec.Grid},
		{"axes", &spec.Axes},
		{"tooltip", &spec.Tooltip},
		{"smooth", &spec.Smooth},
	} {
		if raw, ok := el.Attrs[entry.name]; ok {
			b, err := parseBoolAttr(entry.name, raw)
			if err != nil {
				return ChartSpec{}, err
			}
			*entry.dst = &b
		}
	}
	if raw, ok := el.Attrs["inner"]; ok {
		ratio, err := parseInnerRatio(raw)
		if err != nil {
			return ChartSpec{}, err
		}
		spec.Inner = &ratio
	}
	raw := strings.TrimSpace(el.Attr("data"))
	if raw == "" {
		return spec, nil
	}
	cols, rows, err := parseTabularData(raw, true)
	if err != nil {
		return ChartSpec{}, fmt.Errorf("chart data: %w", err)
	}
	spec.Columns = cols
	spec.Rows = make([]ChartPoint, 0, len(rows))
	numericCount := make(map[string]int, len(cols))
	for _, row := range rows {
		pt := ChartPoint{
			Fields:  make(map[string]string, len(cols)),
			Numeric: make(map[string]float64),
		}
		for i, col := range cols {
			val := ""
			if i < len(row) {
				val = strings.TrimSpace(row[i])
			}
			pt.Fields[col] = val
			if n, err := parseFiniteFloat(val); err == nil {
				pt.Numeric[col] = n
				numericCount[col]++
			}
		}
		spec.Rows = append(spec.Rows, pt)
	}
	if spec.XField == "" && len(cols) > 0 && len(spec.Rows) > 0 {
		if numericCount[cols[0]] < len(spec.Rows) {
			spec.XField = cols[0]
		}
	}
	if len(spec.YFields) == 0 {
		for _, col := range cols {
			if col == spec.XField || col == spec.Series {
				continue
			}
			if numericCount[col] > 0 {
				spec.YFields = append(spec.YFields, col)
			}
		}
	}
	if spec.Series != "" && len(spec.YFields) == 1 {
		yField := spec.YFields[0]
		labelIdx := map[string]int{}
		seriesIdx := map[string]int{}
		for i, pt := range spec.Rows {
			label := strconv.Itoa(i + 1)
			if spec.XField != "" {
				label = pt.Fields[spec.XField]
			}
			if _, seen := labelIdx[label]; !seen {
				labelIdx[label] = len(spec.Labels)
				spec.Labels = append(spec.Labels, label)
			}
			sName := pt.Fields[spec.Series]
			if _, seen := seriesIdx[sName]; !seen {
				seriesIdx[sName] = len(spec.Data)
				spec.Data = append(spec.Data, ChartSeries{Name: sName})
			}
		}
		for i := range spec.Data {
			vals := make([]float64, len(spec.Labels))
			for j := range vals {
				vals[j] = math.NaN()
			}
			spec.Data[i].Values = vals
		}
		for i, pt := range spec.Rows {
			label := strconv.Itoa(i + 1)
			if spec.XField != "" {
				label = pt.Fields[spec.XField]
			}
			li := labelIdx[label]
			si := seriesIdx[pt.Fields[spec.Series]]
			if v, ok := pt.Numeric[yField]; ok {
				spec.Data[si].Values[li] = v
			}
		}
		return spec, nil
	}
	spec.Labels = make([]string, len(spec.Rows))
	for i, pt := range spec.Rows {
		if spec.XField != "" {
			spec.Labels[i] = pt.Fields[spec.XField]
		} else {
			spec.Labels[i] = strconv.Itoa(i + 1)
		}
	}
	spec.Data = make([]ChartSeries, 0, len(spec.YFields))
	for _, yf := range spec.YFields {
		vals := make([]float64, len(spec.Rows))
		for i, pt := range spec.Rows {
			if v, ok := pt.Numeric[yf]; ok {
				vals[i] = v
			} else {
				vals[i] = math.NaN()
			}
		}
		spec.Data = append(spec.Data, ChartSeries{Name: yf, Values: vals})
	}
	return spec, nil
}

// TableColumn describes one column of a table element.
type TableColumn struct {
	Key   string
	Label string
	Align string
	Width string
}

// TableSpec is the parsed representation of a table element.
type TableSpec struct {
	Columns    []TableColumn
	Rows       [][]string
	Src        string
	Striped    bool
	Sortable   bool
	Selectable string
	PinLeft    int
	PinRight   int
}

// ParseTableData parses a table element's attributes and optional inline columns/rows.
func ParseTableData(el Element) (TableSpec, error) {
	if el.Kind != "table" {
		return TableSpec{}, fmt.Errorf("element is %s, not table", el.Kind)
	}
	spec := TableSpec{
		Src:        el.Attr("src"),
		Selectable: el.Attr("selectable"),
	}
	if spec.Selectable != "" && !slices.Contains(TableSelectables, spec.Selectable) {
		return TableSpec{}, fmt.Errorf("unknown selectable %q; use one of %s", spec.Selectable, strings.Join(TableSelectables, ", "))
	}
	if raw, ok := el.Attrs["striped"]; ok {
		b, err := parseBoolAttr("striped", raw)
		if err != nil {
			return TableSpec{}, err
		}
		spec.Striped = b
	}
	if raw, ok := el.Attrs["sortable"]; ok {
		b, err := parseBoolAttr("sortable", raw)
		if err != nil {
			return TableSpec{}, err
		}
		spec.Sortable = b
	}
	if raw, ok := el.Attrs["pinLeft"]; ok {
		n, err := parseNonNegInt("pinLeft", raw)
		if err != nil {
			return TableSpec{}, err
		}
		spec.PinLeft = n
	}
	if raw, ok := el.Attrs["pinRight"]; ok {
		n, err := parseNonNegInt("pinRight", raw)
		if err != nil {
			return TableSpec{}, err
		}
		spec.PinRight = n
	}
	if raw := strings.TrimSpace(el.Attr("columns")); raw != "" {
		cols, err := parseTableColumns(raw)
		if err != nil {
			return TableSpec{}, fmt.Errorf("table columns: %w", err)
		}
		spec.Columns = cols
	}
	if raw := strings.TrimSpace(el.Attr("rows")); raw != "" {
		if len(spec.Columns) > 0 {
			rows, err := parseTableRowsWithColumns(raw, spec.Columns)
			if err != nil {
				return TableSpec{}, fmt.Errorf("table rows: %w", err)
			}
			spec.Rows = rows
		} else {
			cols, rows, err := parseTabularData(raw, false)
			if err != nil {
				return TableSpec{}, fmt.Errorf("table rows: %w", err)
			}
			if len(cols) > 0 {
				spec.Columns = make([]TableColumn, len(cols))
				for i, c := range cols {
					spec.Columns[i] = TableColumn{Key: c, Label: c}
				}
			}
			spec.Rows = rows
		}
	}
	return spec, nil
}

// MapCoord is a latitude/longitude coordinate in decimal degrees.
type MapCoord struct {
	Lat float64
	Lng float64
}

// MapPin is a marker on a map element.
type MapPin struct {
	Lat   float64
	Lng   float64
	Label string
}

// MapSpec is the parsed representation of a map element.
type MapSpec struct {
	Center    MapCoord
	HasCenter bool
	Zoom      float64
	HasZoom   bool
	Pins      []MapPin
	Route     []MapCoord
	Theme     string
}

// ParseMapSpec parses a map element's center, zoom, pins, route, and theme attributes.
func ParseMapSpec(el Element) (MapSpec, error) {
	if el.Kind != "map" {
		return MapSpec{}, fmt.Errorf("element is %s, not map", el.Kind)
	}
	spec := MapSpec{
		Theme: el.Attr("theme"),
	}
	if spec.Theme != "" && !slices.Contains(MapThemes, spec.Theme) {
		return MapSpec{}, fmt.Errorf("unknown map theme %q; use one of %s", spec.Theme, strings.Join(MapThemes, ", "))
	}
	if raw, ok := el.Attrs["center"]; ok {
		c, err := parseMapCoord(raw)
		if err != nil {
			return MapSpec{}, fmt.Errorf("center=%q: %w", raw, err)
		}
		spec.Center = c
		spec.HasCenter = true
	}
	if raw, ok := el.Attrs["zoom"]; ok {
		z, err := parseMapZoom(raw)
		if err != nil {
			return MapSpec{}, err
		}
		spec.Zoom = z
		spec.HasZoom = true
	}
	if raw := strings.TrimSpace(el.Attr("pins")); raw != "" {
		pins, err := parseMapPins(raw)
		if err != nil {
			return MapSpec{}, fmt.Errorf("pins: %w", err)
		}
		spec.Pins = pins
	}
	if raw := strings.TrimSpace(el.Attr("route")); raw != "" {
		route, err := parseMapRoute(raw)
		if err != nil {
			return MapSpec{}, fmt.Errorf("route: %w", err)
		}
		spec.Route = route
	}
	return spec, nil
}

// checkPrimitiveAttrValue validates attributes whose constraints do not depend on sibling attrs or element kind.
func checkPrimitiveAttrValue(attr, value string) string {
	var err error
	switch attr {
	case "axis":
		err = checkEnum(attr, value, ScrollAxes)
	case "snap":
		err = checkEnum(attr, value, ScrollSnaps)
	case "scrollbar":
		err = checkEnum(attr, value, Scrollbars)
	case "sticky", "axes", "tooltip", "smooth", "striped", "sortable", "open", "checked", "disabled", "multiline", "ring":
		_, err = parseBoolAttr(attr, value)
	case "type":
		err = checkEnum("chart type", value, ChartTypes)
	case "legend":
		err = checkEnum(attr, value, ChartLegends)
	case "inner":
		_, err = parseInnerRatio(value)
	case "selectable":
		err = checkEnum(attr, value, TableSelectables)
	case "pinLeft", "pinRight":
		_, err = parseNonNegInt(attr, value)
	case "selected":
		err = checkCalendarSelected(value)
	case "months":
		err = checkCalendarMonths(value)
	case "weekStart":
		err = checkEnum(attr, value, CalendarWeekStarts)
	case "center":
		if _, e := parseMapCoord(value); e != nil {
			err = fmt.Errorf("center=%q: %w", value, e)
		}
	case "zoom":
		_, err = parseMapZoom(value)
	case "theme":
		err = checkEnum("map theme", value, MapThemes)
	case "kind":
		err = checkEnum("overlay kind", value, OverlayKinds)
	case "side":
		err = checkEnum("overlay side", value, OverlaySides)
	case "trigger":
		if !ValidID(value) {
			err = fmt.Errorf("trigger %q is not a name of letters, digits, _, - or .", value)
		}
	case "min", "max":
		if _, e := parseFiniteFloat(value); e != nil {
			err = fmt.Errorf("%s=%q is not a number", attr, value)
		}
	case "step":
		n, e := parseFiniteFloat(value)
		if e != nil || n <= 0 {
			err = fmt.Errorf("step=%q must be a positive number", value)
		}
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// checkPrimitiveElement runs full validation for the client primitive element kinds.
func checkPrimitiveElement(el Element) string {
	switch el.Kind {
	case "box":
		if v, ok := el.Attrs["sticky"]; ok {
			if msg := checkPrimitiveAttrValue("sticky", v); msg != "" {
				return msg
			}
		}
	case "scroll":
		for _, attr := range []string{"axis", "snap", "scrollbar", "sticky"} {
			if v, ok := el.Attrs[attr]; ok {
				if msg := checkPrimitiveAttrValue(attr, v); msg != "" {
					return msg
				}
			}
		}
	case "chart":
		if _, err := ParseChartData(el); err != nil {
			return err.Error()
		}
	case "table":
		if _, err := ParseTableData(el); err != nil {
			return err.Error()
		}
	case "calendar":
		if mode, ok := el.Attrs["mode"]; ok {
			if err := checkEnum("calendar mode", mode, CalendarModes); err != nil {
				return err.Error()
			}
		}
		for _, attr := range []string{"selected", "months", "weekStart"} {
			if v, ok := el.Attrs[attr]; ok {
				if msg := checkPrimitiveAttrValue(attr, v); msg != "" {
					return msg
				}
			}
		}
	case "map":
		if _, err := ParseMapSpec(el); err != nil {
			return err.Error()
		}
	case "overlay":
		for _, attr := range []string{"kind", "open", "side", "trigger"} {
			if v, ok := el.Attrs[attr]; ok {
				if msg := checkPrimitiveAttrValue(attr, v); msg != "" {
					return msg
				}
			}
		}
	default:
		if !IsControlKind(el.Kind) {
			return ""
		}
		for _, attr := range []string{"checked", "disabled", "multiline", "ring", "min", "max", "step"} {
			if v, ok := el.Attrs[attr]; ok {
				if msg := checkPrimitiveAttrValue(attr, v); msg != "" {
					return msg
				}
			}
		}
		if v, ok := el.Attrs["variant"]; ok && !ValidID(v) {
			return fmt.Sprintf("variant %q is not an ID of letters, digits, _, - or .", v)
		}
		if el.Kind == "avatar" {
			if src, ok := el.Attrs["src"]; ok {
				if namesVideo(src) {
					return fmt.Sprintf("avatar src %q is a video; name a picture", src)
				}
				if namesModel(src) {
					return fmt.Sprintf("avatar src %q is a 3D model; name a picture", src)
				}
			}
		}
		if el.Kind == "slider" || el.Kind == "progress" {
			if raw, ok := el.Attrs["value"]; ok {
				if _, err := parseFiniteFloat(raw); err != nil {
					return fmt.Sprintf("%s value=%q is not a number", el.Kind, raw)
				}
			}
			minRaw, hasMin := el.Attrs["min"]
			maxRaw, hasMax := el.Attrs["max"]
			if hasMin && hasMax {
				minVal, _ := parseFiniteFloat(minRaw)
				maxVal, _ := parseFiniteFloat(maxRaw)
				if el.Kind == "slider" && minVal >= maxVal {
					return fmt.Sprintf("slider min=%q must be less than max=%q", minRaw, maxRaw)
				}
				if el.Kind == "progress" && minVal > maxVal {
					return fmt.Sprintf("progress min=%q must not exceed max=%q", minRaw, maxRaw)
				}
			}
		}
	}
	return ""
}

func checkEnum(name, value string, allowed []string) error {
	if !slices.Contains(allowed, value) {
		return fmt.Errorf("unknown %s %q; use one of %s", name, value, strings.Join(allowed, ", "))
	}
	return nil
}

func parseBoolAttr(name, raw string) (bool, error) {
	switch raw {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("%s=%q is not a boolean; use true or false", name, raw)
}

func parseFiniteFloat(raw string) (float64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("empty number")
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, fmt.Errorf("invalid number %q", raw)
	}
	return n, nil
}

func parseNonNegInt(name, raw string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s=%q must be a non-negative integer", name, raw)
	}
	return n, nil
}

func parseInnerRatio(raw string) (float64, error) {
	s := strings.TrimSpace(raw)
	if strings.HasSuffix(s, "%") {
		pct, err := parseFiniteFloat(strings.TrimSuffix(s, "%"))
		if err != nil || pct < 0 || pct > 100 {
			return 0, fmt.Errorf("inner=%q must be a ratio from 0 to 1 or percentage from 0%% to 100%%", raw)
		}
		return pct / 100, nil
	}
	n, err := parseFiniteFloat(s)
	if err != nil || n < 0 || n > 1 {
		return 0, fmt.Errorf("inner=%q must be a ratio from 0 to 1 or percentage from 0%% to 100%%", raw)
	}
	return n, nil
}

func checkCalendarMonths(raw string) error {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 || n > 12 {
		return fmt.Errorf("months=%q must be a whole number from 1 to 12", raw)
	}
	return nil
}

func checkCalendarSelected(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return errors.New("selected= must not be empty")
	}
	for _, sep := range []string{"..", ",", "/"} {
		if a, b, ok := strings.Cut(s, sep); ok {
			if isDateOrMonth(strings.TrimSpace(a)) && isDateOrMonth(strings.TrimSpace(b)) {
				return nil
			}
			return fmt.Errorf("selected=%q is not a valid date range; use YYYY-MM-DD..YYYY-MM-DD", raw)
		}
	}
	if isDateOrMonth(s) {
		return nil
	}
	return fmt.Errorf("selected=%q is not a valid date; use YYYY-MM-DD, YYYY-MM or YYYY-MM-DD..YYYY-MM-DD", raw)
}

func isDateOrMonth(s string) bool {
	if len(s) == 7 && s[4] == '-' {
		y, err1 := strconv.Atoi(s[:4])
		m, err2 := strconv.Atoi(s[5:7])
		return err1 == nil && err2 == nil && y >= 1 && m >= 1 && m <= 12
	}
	if len(s) == 10 && s[4] == '-' && s[7] == '-' {
		y, err1 := strconv.Atoi(s[:4])
		m, err2 := strconv.Atoi(s[5:7])
		d, err3 := strconv.Atoi(s[8:10])
		return err1 == nil && err2 == nil && err3 == nil && y >= 1 && m >= 1 && m <= 12 && d >= 1 && d <= 31
	}
	return false
}

func parseTableColumns(raw string) ([]TableColumn, error) {
	if strings.HasPrefix(raw, "[") {
		var items []json.RawMessage
		if err := json.Unmarshal([]byte(raw), &items); err != nil {
			return nil, err
		}
		out := make([]TableColumn, 0, len(items))
		for _, item := range items {
			trimmed := bytes.TrimSpace(item)
			if len(trimmed) > 0 && trimmed[0] == '"' {
				var s string
				if err := json.Unmarshal(trimmed, &s); err != nil {
					return nil, err
				}
				s = strings.TrimSpace(s)
				if s == "" {
					continue
				}
				out = append(out, TableColumn{Key: s, Label: s})
				continue
			}
			var obj struct {
				Key   string `json:"key"`
				Label string `json:"label"`
				Align string `json:"align"`
				Width string `json:"width"`
			}
			if err := json.Unmarshal(trimmed, &obj); err != nil {
				return nil, err
			}
			if obj.Key == "" {
				obj.Key = obj.Label
			}
			if obj.Label == "" {
				obj.Label = obj.Key
			}
			if obj.Key == "" {
				return nil, errors.New("column object requires key or label")
			}
			out = append(out, TableColumn{Key: obj.Key, Label: obj.Label, Align: obj.Align, Width: obj.Width})
		}
		return out, nil
	}
	names := ParseOptions(raw)
	out := make([]TableColumn, len(names))
	for i, n := range names {
		out[i] = TableColumn{Key: n, Label: n}
	}
	return out, nil
}

func parseTableRowsWithColumns(raw string, cols []TableColumn) ([][]string, error) {
	if strings.HasPrefix(raw, "[") {
		var items []json.RawMessage
		if err := json.Unmarshal([]byte(raw), &items); err != nil {
			return nil, err
		}
		if len(items) == 0 {
			return nil, nil
		}
		first := bytes.TrimSpace(items[0])
		if len(first) > 0 && first[0] == '{' {
			out := make([][]string, 0, len(items))
			for _, item := range items {
				var m map[string]any
				if err := json.Unmarshal(item, &m); err != nil {
					return nil, err
				}
				row := make([]string, len(cols))
				for i, c := range cols {
					if v, ok := m[c.Key]; ok {
						row[i] = formatJSONScalar(v)
					} else if v, ok := m[c.Label]; ok {
						row[i] = formatJSONScalar(v)
					}
				}
				out = append(out, row)
			}
			return out, nil
		}
		out := make([][]string, 0, len(items))
		for _, item := range items {
			var arr []any
			if err := json.Unmarshal(item, &arr); err != nil {
				return nil, err
			}
			row := make([]string, len(arr))
			for i, v := range arr {
				row[i] = formatJSONScalar(v)
			}
			out = append(out, row)
		}
		return out, nil
	}
	return parseCSVRecords(raw)
}

func parseTabularData(raw string, allowNumberList bool) (cols []string, rows [][]string, err error) {
	if strings.HasPrefix(raw, "[") {
		var items []json.RawMessage
		if err := json.Unmarshal([]byte(raw), &items); err != nil {
			return nil, nil, err
		}
		if len(items) == 0 {
			return nil, nil, nil
		}
		first := bytes.TrimSpace(items[0])
		switch {
		case len(first) > 0 && first[0] == '{':
			var maps []map[string]any
			if err := json.Unmarshal([]byte(raw), &maps); err != nil {
				return nil, nil, err
			}
			cols, err = orderedObjectKeys(raw)
			if err != nil {
				return nil, nil, err
			}
			rows = make([][]string, 0, len(maps))
			for _, m := range maps {
				row := make([]string, len(cols))
				for i, c := range cols {
					if v, ok := m[c]; ok {
						row[i] = formatJSONScalar(v)
					}
				}
				rows = append(rows, row)
			}
			return cols, rows, nil
		case len(first) > 0 && first[0] == '[':
			var matrix [][]any
			if err := json.Unmarshal([]byte(raw), &matrix); err != nil {
				return nil, nil, err
			}
			if len(matrix) == 0 {
				return nil, nil, nil
			}
			cols = make([]string, len(matrix[0]))
			for i, v := range matrix[0] {
				cols[i] = formatJSONScalar(v)
			}
			rows = make([][]string, 0, len(matrix)-1)
			for _, r := range matrix[1:] {
				row := make([]string, len(r))
				for i, v := range r {
					row[i] = formatJSONScalar(v)
				}
				rows = append(rows, row)
			}
			return cols, rows, nil
		case allowNumberList:
			var nums []float64
			if err := json.Unmarshal([]byte(raw), &nums); err != nil {
				return nil, nil, err
			}
			rows = make([][]string, len(nums))
			for i, n := range nums {
				if math.IsNaN(n) || math.IsInf(n, 0) {
					return nil, nil, errors.New("non-finite number")
				}
				rows[i] = []string{strconv.FormatFloat(n, 'f', -1, 64)}
			}
			return []string{"value"}, rows, nil
		default:
			return nil, nil, errors.New("expected JSON array of objects or arrays")
		}
	}
	if strings.HasPrefix(raw, "{") {
		return nil, nil, errors.New("expected JSON array or CSV rows")
	}
	recs, err := parseCSVRecords(raw)
	if err != nil {
		return nil, nil, err
	}
	if len(recs) == 0 {
		return nil, nil, nil
	}
	return recs[0], recs[1:], nil
}

// orderedObjectKeys returns all unique keys across a JSON array of objects in first-seen order.
func orderedObjectKeys(raw string) ([]string, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('[') {
		return nil, errors.New("expected JSON array")
	}
	var keys []string
	seen := map[string]bool{}
	for dec.More() {
		tok, err = dec.Token()
		if err != nil || tok != json.Delim('{') {
			return nil, errors.New("expected JSON object element")
		}
		for dec.More() {
			kTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := kTok.(string)
			if !ok {
				return nil, errors.New("expected string key")
			}
			if !seen[key] {
				seen[key] = true
				keys = append(keys, key)
			}
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, err
			}
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
	}
	if _, err := dec.Token(); err != nil && err != io.EOF {
		return nil, err
	}
	return keys, nil
}

func formatJSONScalar(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return fmt.Sprint(t)
		}
		return string(b)
	}
}

func parseCSVRecords(raw string) ([][]string, error) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.Contains(normalized, "\n") && strings.Contains(normalized, ";") {
		normalized = strings.Join(splitCSVRecords(normalized), "\n")
	}
	r := csv.NewReader(strings.NewReader(normalized))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	recs, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	out := make([][]string, 0, len(recs))
	for _, rec := range recs {
		for i := range rec {
			rec[i] = strings.TrimSpace(rec[i])
		}
		if len(rec) == 1 && rec[0] == "" {
			continue
		}
		out = append(out, rec)
	}
	return out, nil
}

func splitCSVRecords(raw string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '"' {
			inQuote = !inQuote
			cur.WriteByte(c)
			continue
		}
		if c == ';' && !inQuote {
			if s := strings.TrimSpace(cur.String()); s != "" {
				out = append(out, s)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func parseMapCoord(raw string) (MapCoord, error) {
	s := strings.TrimSpace(raw)
	var parts []string
	if strings.Contains(s, ",") {
		parts = strings.Split(s, ",")
	} else {
		parts = strings.Fields(s)
	}
	if len(parts) != 2 {
		return MapCoord{}, errors.New("use lat,lng in decimal degrees, such as 37.7749,-122.4194")
	}
	lat, err := parseFiniteFloat(parts[0])
	if err != nil || lat < -90 || lat > 90 {
		return MapCoord{}, errors.New("latitude must be between -90 and 90")
	}
	lng, err := parseFiniteFloat(parts[1])
	if err != nil || lng < -180 || lng > 180 {
		return MapCoord{}, errors.New("longitude must be between -180 and 180")
	}
	return MapCoord{Lat: lat, Lng: lng}, nil
}

func parseMapZoom(raw string) (float64, error) {
	z, err := parseFiniteFloat(raw)
	if err != nil || z < 0 || z > 22 {
		return 0, fmt.Errorf("zoom=%q must be a number from 0 to 22", raw)
	}
	return z, nil
}

func parseMapPins(raw string) ([]MapPin, error) {
	if strings.HasPrefix(raw, "[") {
		var pins []MapPin
		if err := json.Unmarshal([]byte(raw), &pins); err != nil {
			return nil, err
		}
		for i, p := range pins {
			if p.Lat < -90 || p.Lat > 90 || p.Lng < -180 || p.Lng > 180 || math.IsNaN(p.Lat) || math.IsNaN(p.Lng) || math.IsInf(p.Lat, 0) || math.IsInf(p.Lng, 0) {
				return nil, fmt.Errorf("pin %d coordinates out of range", i)
			}
		}
		return pins, nil
	}
	sep := ";"
	if !strings.Contains(raw, ";") && strings.Contains(raw, "|") {
		sep = "|"
	}
	var out []MapPin
	for _, entry := range strings.Split(raw, sep) {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		coordPart, label, _ := strings.Cut(entry, ":")
		coord, err := parseMapCoord(coordPart)
		if err != nil {
			return nil, err
		}
		out = append(out, MapPin{Lat: coord.Lat, Lng: coord.Lng, Label: strings.TrimSpace(label)})
	}
	return out, nil
}

func parseMapRoute(raw string) ([]MapCoord, error) {
	if strings.HasPrefix(raw, "[") {
		var items []json.RawMessage
		if err := json.Unmarshal([]byte(raw), &items); err != nil {
			return nil, err
		}
		out := make([]MapCoord, 0, len(items))
		for i, item := range items {
			trimmed := bytes.TrimSpace(item)
			var c MapCoord
			if len(trimmed) > 0 && trimmed[0] == '[' {
				var pair []float64
				if err := json.Unmarshal(trimmed, &pair); err != nil || len(pair) != 2 {
					return nil, fmt.Errorf("point %d must be [lat,lng]", i)
				}
				c = MapCoord{Lat: pair[0], Lng: pair[1]}
			} else {
				if err := json.Unmarshal(trimmed, &c); err != nil {
					return nil, err
				}
			}
			if c.Lat < -90 || c.Lat > 90 || c.Lng < -180 || c.Lng > 180 || math.IsNaN(c.Lat) || math.IsNaN(c.Lng) || math.IsInf(c.Lat, 0) || math.IsInf(c.Lng, 0) {
				return nil, fmt.Errorf("point %d coordinates out of range", i)
			}
			out = append(out, c)
		}
		return out, nil
	}
	sep := ";"
	if !strings.Contains(raw, ";") && strings.Contains(raw, "|") {
		sep = "|"
	}
	var out []MapCoord
	for _, entry := range strings.Split(raw, sep) {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		coord, err := parseMapCoord(entry)
		if err != nil {
			return nil, err
		}
		out = append(out, coord)
	}
	return out, nil
}

// IsValidIconAttr reports whether raw is a syntactically valid icon value:
// a built-in Lucide name or alias, an explicit lucide:<name> matching Lucide,
// or a non-lucide pack icon (such as custom:ig-heart, sf:star-fill, mat:home)
// whose pack matches [a-z0-9-]+ and whose stem is a valid ID without ".." or "/".
func IsValidIconAttr(raw string) bool {
	if _, ok := IconName(raw); ok {
		return true
	}
	pack, name := NormalizeIconName(raw)
	if pack == "" || name == "" {
		return false
	}
	if pack == "lucide" {
		_, ok := IconName(name)
		return ok
	}
	return isValidIconPack(pack) && isValidIconStem(name)
}

func normalizeIconAttr(raw string) string {
	pack, name := NormalizeIconName(raw)
	if pack == "lucide" {
		if canon, ok := IconName(name); ok {
			return "lucide:" + canon
		}
		return raw
	}
	if pack != "" {
		if strings.Contains(raw, ":") {
			return pack + ":" + name
		}
		return raw
	}
	canon, _ := IconName(raw)
	return canon
}

func isValidIconPack(pack string) bool {
	if pack == "" || pack[0] == '-' || pack[len(pack)-1] == '-' {
		return false
	}
	for i := 0; i < len(pack); i++ {
		c := pack[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

func isValidIconStem(name string) bool {
	if name == "" || name == "." || strings.Contains(name, "..") || strings.ContainsAny(name, "/\\:") {
		return false
	}
	return ValidID(name)
}
