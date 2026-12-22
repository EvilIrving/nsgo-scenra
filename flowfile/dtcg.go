package flowfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// errSkipDTCGToken signals that a token uses an unsupported type or color space
// and has already emitted a non-fatal warning.
var errSkipDTCGToken = errors.New("skip unsupported DTCG token")

var dtcgFontWeights = map[string]float64{
	"thin":        100,
	"hairline":    100,
	"extra-light": 200,
	"extralight":  200,
	"ultra-light": 200,
	"ultralight":  200,
	"light":       300,
	"normal":      400,
	"regular":     400,
	"book":        400,
	"medium":      500,
	"semi-bold":   600,
	"semibold":    600,
	"demi-bold":   600,
	"demibold":    600,
	"bold":        700,
	"extra-bold":  800,
	"extrabold":   800,
	"ultra-bold":  800,
	"ultrabold":   800,
	"black":       900,
	"heavy":       900,
	"extra-black": 950,
	"extrablack":  950,
	"ultra-black": 950,
	"ultrablack":  950,
}

var dtcgTypographyFields = []string{
	"fontFamily",
	"fontSize",
	"fontWeight",
	"letterSpacing",
	"lineHeight",
}

var dtcgTypographySuffix = map[string]string{
	"fontFamily":    "font-family",
	"fontSize":      "font-size",
	"fontWeight":    "font-weight",
	"letterSpacing": "letter-spacing",
	"lineHeight":    "line-height",
}

type dtcgRawToken struct {
	path          string
	varName       string
	group         string
	declaredType  string
	effectiveType string
	rawValue      json.RawMessage
	modes         map[string]json.RawMessage
	aliasTarget   string
	isAlias       bool
	isComposite   bool
}

type dtcgParser struct {
	vars     *Variables
	tokens   map[string]*dtcgRawToken
	order    []string
	byVar    map[string]string
	warnings []string
	seenMode map[string]string
}

// ParseDTCG parses a W3C DTCG 2025.10 tokens.json document into *Variables.
// Non-fatal warnings are returned for unsupported token types, color spaces, or
// unknown $extensions keys. Invalid JSON, malformed token syntax, unresolved
// aliases, and alias cycles return an error.
func ParseDTCG(data []byte) (*Variables, []string, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, nil, fmt.Errorf("invalid DTCG JSON: %w", err)
	}
	if root == nil {
		return nil, nil, errors.New("DTCG document must be a JSON object")
	}

	p := &dtcgParser{
		vars: &Variables{
			defs:   map[string]*varNode{},
			groups: map[string]string{},
		},
		tokens:   map[string]*dtcgRawToken{},
		byVar:    map[string]string{},
		seenMode: map[string]string{"light": Appearance, "dark": Appearance},
	}

	if err := p.readRootExtensions(root["$extensions"]); err != nil {
		return nil, nil, err
	}

	if err := p.walkGroup(nil, root, "", true); err != nil {
		return nil, nil, err
	}

	if err := p.inferUndeclaredModes(); err != nil {
		return nil, nil, err
	}

	if err := p.resolveTypesAndCheckCycles(); err != nil {
		return nil, nil, err
	}

	for _, tokPath := range p.order {
		tok := p.tokens[tokPath]
		if err := p.emitToken(tok); err != nil {
			if errors.Is(err, errSkipDTCGToken) {
				continue
			}
			return nil, nil, err
		}
	}

	return p.vars, p.warnings, nil
}

func (p *dtcgParser) readRootExtensions(raw json.RawMessage) error {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return nil
	}
	var ext map[string]json.RawMessage
	if err := json.Unmarshal(raw, &ext); err != nil {
		return fmt.Errorf("root $extensions must be an object: %w", err)
	}
	for _, k := range slices.Sorted(maps.Keys(ext)) {
		if k != "com.scenra.modes" {
			p.warnings = append(p.warnings, fmt.Sprintf("root: unsupported $extensions key %q ignored", k))
			continue
		}
		var axes map[string][]string
		if err := json.Unmarshal(ext[k], &axes); err != nil {
			return fmt.Errorf("root $extensions.com.scenra.modes must map axes to mode arrays: %w", err)
		}
		for _, axis := range slices.Sorted(maps.Keys(axes)) {
			if !ValidName(axis) || axis == Appearance {
				return fmt.Errorf("root $extensions.com.scenra.modes: %q is not a valid axis name", axis)
			}
			modes := axes[axis]
			if len(modes) == 0 {
				return fmt.Errorf("root $extensions.com.scenra.modes: axis %q must list at least one mode", axis)
			}
			ax := Axis{Name: axis}
			for _, m := range modes {
				if !ValidName(m) {
					return fmt.Errorf("root $extensions.com.scenra.modes: %q is not a valid mode name", m)
				}
				if m == "default" {
					return fmt.Errorf("root $extensions.com.scenra.modes: mode %q is reserved", m)
				}
				if existing, ok := p.seenMode[m]; ok {
					return fmt.Errorf("root $extensions.com.scenra.modes: mode %q already belongs to axis %q", m, existing)
				}
				p.seenMode[m] = axis
				ax.Modes = append(ax.Modes, m)
			}
			p.vars.Axes = append(p.vars.Axes, ax)
		}
	}
	return nil
}

func (p *dtcgParser) walkGroup(groups []string, obj map[string]json.RawMessage, inheritedType string, isRoot bool) error {
	groupType := inheritedType
	if rawType, ok := obj["$type"]; ok {
		var t string
		if err := json.Unmarshal(rawType, &t); err != nil {
			return fmt.Errorf("group %q: $type must be a string", strings.Join(groups, "."))
		}
		groupType = t
	}
	if rawDesc, ok := obj["$description"]; ok {
		var desc string
		if err := json.Unmarshal(rawDesc, &desc); err != nil {
			return fmt.Errorf("group %q: $description must be a string", strings.Join(groups, "."))
		}
	}

	keys := slices.Sorted(maps.Keys(obj))
	for _, k := range keys {
		raw := obj[k]
		if strings.HasPrefix(k, "$") {
			switch k {
			case "$type", "$description", "$deprecated":
			case "$schema":
				if !isRoot {
					p.warnings = append(p.warnings, fmt.Sprintf("group %q: unexpected $schema ignored", strings.Join(groups, ".")))
				}
			case "$extensions":
				if !isRoot {
					p.warnings = append(p.warnings, fmt.Sprintf("group %q: group-level $extensions ignored", strings.Join(groups, ".")))
				}
			case "$extends":
				p.warnings = append(p.warnings, fmt.Sprintf("group %q: unsupported $extends ignored", strings.Join(groups, ".")))
			case "$root":
				if isRoot {
					return errors.New("root object cannot declare $root")
				}
				var tokObj map[string]json.RawMessage
				if err := json.Unmarshal(raw, &tokObj); err != nil || tokObj == nil {
					return fmt.Errorf("group %q: $root must be a token object", strings.Join(groups, "."))
				}
				if _, hasVal := tokObj["$value"]; !hasVal {
					return fmt.Errorf("group %q: $root must define $value", strings.Join(groups, "."))
				}
				if err := p.addToken(groups, "$root", tokObj, groupType); err != nil {
					return err
				}
			case "$value":
				return fmt.Errorf("group %q: unexpected $value on group object", strings.Join(groups, "."))
			default:
				p.warnings = append(p.warnings, fmt.Sprintf("group %q: unknown reserved key %q ignored", strings.Join(groups, "."), k))
			}
			continue
		}

		if k == "" || strings.ContainsAny(k, "{}.") {
			return fmt.Errorf("invalid token or group name %q", k)
		}
		var child map[string]json.RawMessage
		if err := json.Unmarshal(raw, &child); err != nil || child == nil {
			return fmt.Errorf("entry %q: must be a JSON object", joinDTCGPath(groups, k))
		}
		if _, isToken := child["$value"]; isToken {
			if err := p.addToken(groups, k, child, groupType); err != nil {
				return err
			}
		} else {
			nextGroups := append(slices.Clone(groups), k)
			if err := p.walkGroup(nextGroups, child, groupType, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *dtcgParser) addToken(groups []string, key string, obj map[string]json.RawMessage, inheritedType string) error {
	tokPath := joinDTCGPath(groups, key)
	tokType := inheritedType

	for _, k := range slices.Sorted(maps.Keys(obj)) {
		switch k {
		case "$value":
		case "$type":
			var t string
			if err := json.Unmarshal(obj[k], &t); err != nil {
				return fmt.Errorf("token %q: $type must be a string", tokPath)
			}
			tokType = t
		case "$description":
			var desc string
			if err := json.Unmarshal(obj[k], &desc); err != nil {
				return fmt.Errorf("token %q: $description must be a string", tokPath)
			}
		case "$deprecated":
		case "$extensions":
		default:
			if strings.HasPrefix(k, "$") {
				p.warnings = append(p.warnings, fmt.Sprintf("token %q: unknown reserved key %q ignored", tokPath, k))
			} else {
				return fmt.Errorf("token %q: unexpected child property %q inside token object", tokPath, k)
			}
		}
	}

	var varSegs []string
	var groupSegs []string
	if key == "$root" {
		varSegs = slices.Clone(groups)
		if len(groups) > 1 {
			groupSegs = slices.Clone(groups[:len(groups)-1])
		}
	} else {
		varSegs = append(slices.Clone(groups), key)
		groupSegs = slices.Clone(groups)
	}
	varName, sanitized := sanitizeDTCGVarName(strings.Join(varSegs, "-"))
	if sanitized {
		p.warnings = append(p.warnings, fmt.Sprintf("token %q: renamed to variable --%s", tokPath, varName))
	}
	groupName := ""
	if len(groupSegs) > 0 {
		groupName, _ = sanitizeDTCGVarName(strings.Join(groupSegs, "-"))
	}
	if prev, taken := p.byVar[varName]; taken {
		return fmt.Errorf("token %q collides with %q on variable name %q", tokPath, prev, varName)
	}
	p.byVar[varName] = tokPath

	modes, extWarnings, err := extractDTCGModes(tokPath, obj["$extensions"])
	if err != nil {
		return err
	}
	p.warnings = append(p.warnings, extWarnings...)

	rawVal := obj["$value"]
	aliasTarget, isAlias, err := parseDTCGAliasJSON(rawVal)
	if err != nil {
		return fmt.Errorf("token %q: %w", tokPath, err)
	}

	tok := &dtcgRawToken{
		path:         tokPath,
		varName:      varName,
		group:        groupName,
		declaredType: tokType,
		rawValue:     rawVal,
		modes:        modes,
		aliasTarget:  aliasTarget,
		isAlias:      isAlias,
	}
	p.tokens[tokPath] = tok
	p.order = append(p.order, tokPath)
	return nil
}

func extractDTCGModes(tokPath string, rawExt json.RawMessage) (map[string]json.RawMessage, []string, error) {
	if len(rawExt) == 0 || strings.TrimSpace(string(rawExt)) == "null" {
		return nil, nil, nil
	}
	var ext map[string]json.RawMessage
	if err := json.Unmarshal(rawExt, &ext); err != nil {
		return nil, nil, fmt.Errorf("token %q: $extensions must be an object: %w", tokPath, err)
	}
	var warns []string
	var modes map[string]json.RawMessage
	merge := func(src map[string]json.RawMessage, overwrite bool) {
		if len(src) == 0 {
			return
		}
		if modes == nil {
			modes = map[string]json.RawMessage{}
		}
		for k, v := range src {
			if _, exists := modes[k]; !exists || overwrite {
				modes[k] = v
			}
		}
	}

	for _, k := range slices.Sorted(maps.Keys(ext)) {
		switch k {
		case "com.scenra.modes":
			var m map[string]json.RawMessage
			if err := json.Unmarshal(ext[k], &m); err != nil {
				return nil, nil, fmt.Errorf("token %q: $extensions.%s must be an object: %w", tokPath, k, err)
			}
			merge(m, true)
		case "mode", "com.penpot.modes", "org.penpot.modes", "com.tokens.studio.modes":
			var m map[string]json.RawMessage
			if err := json.Unmarshal(ext[k], &m); err != nil {
				return nil, nil, fmt.Errorf("token %q: $extensions.%s must be an object: %w", tokPath, k, err)
			}
			merge(m, false)
		case "penpot", "studio.tokens", "com.tokens.studio":
			var sub map[string]json.RawMessage
			if err := json.Unmarshal(ext[k], &sub); err != nil {
				warns = append(warns, fmt.Sprintf("token %q: unsupported $extensions key %q ignored", tokPath, k))
				continue
			}
			rawModes, ok := sub["modes"]
			if !ok {
				warns = append(warns, fmt.Sprintf("token %q: unsupported $extensions key %q ignored", tokPath, k))
				continue
			}
			var m map[string]json.RawMessage
			if err := json.Unmarshal(rawModes, &m); err != nil {
				return nil, nil, fmt.Errorf("token %q: $extensions.%s.modes must be an object: %w", tokPath, k, err)
			}
			merge(m, false)
		default:
			warns = append(warns, fmt.Sprintf("token %q: unsupported $extensions key %q ignored", tokPath, k))
		}
	}
	return modes, warns, nil
}

func (p *dtcgParser) inferUndeclaredModes() error {
	var extra []string
	extraSet := map[string]bool{}
	for _, tokPath := range p.order {
		tok := p.tokens[tokPath]
		for _, modeKey := range slices.Sorted(maps.Keys(tok.modes)) {
			words := strings.Fields(modeKey)
			if len(words) == 0 {
				return fmt.Errorf("token %q: empty mode key in $extensions", tokPath)
			}
			for _, w := range words {
				if w == "default" {
					if len(words) != 1 {
						return fmt.Errorf("token %q: mode key %q cannot combine default with other modes", tokPath, modeKey)
					}
					continue
				}
				if !ValidName(w) {
					return fmt.Errorf("token %q: %q is not a valid mode name", tokPath, w)
				}
				if _, known := p.seenMode[w]; !known && !extraSet[w] {
					extraSet[w] = true
					extra = append(extra, w)
				}
			}
		}
	}
	if len(extra) > 0 {
		slices.Sort(extra)
		axisName := "theme"
		for i := 2; slices.ContainsFunc(p.vars.Axes, func(a Axis) bool { return a.Name == axisName }); i++ {
			axisName = fmt.Sprintf("theme-%d", i)
		}
		p.vars.Axes = append(p.vars.Axes, Axis{Name: axisName, Modes: extra})
		for _, m := range extra {
			p.seenMode[m] = axisName
		}
	}
	for _, tokPath := range p.order {
		tok := p.tokens[tokPath]
		for _, modeKey := range slices.Sorted(maps.Keys(tok.modes)) {
			if modeKey == "default" {
				continue
			}
			words := strings.Fields(modeKey)
			if axis := p.vars.twoOfAxis(words); axis != "" {
				return fmt.Errorf("token %q: mode key %q names two modes of axis %q", tokPath, modeKey, axis)
			}
		}
	}
	return nil
}

func (p *dtcgParser) resolveTypesAndCheckCycles() error {
	state := map[string]int{}
	var visit func(tokPath string, stack []string) (string, error)
	visit = func(tokPath string, stack []string) (string, error) {
		tok, ok := p.tokens[tokPath]
		if !ok {
			return "", fmt.Errorf("unresolved alias {%s}", tokPath)
		}
		switch state[tokPath] {
		case 2:
			return tok.effectiveType, nil
		case 1:
			idx := slices.Index(stack, tokPath)
			cycle := append(slices.Clone(stack[idx:]), tokPath)
			return "", fmt.Errorf("alias cycle detected: %s", strings.Join(cycle, " -> "))
		}
		state[tokPath] = 1
		nextStack := append(stack, tokPath)

		effType := tok.declaredType
		if tok.isAlias {
			targetType, err := visit(tok.aliasTarget, nextStack)
			if err != nil {
				return "", fmt.Errorf("token %q: %w", tokPath, err)
			}
			if effType == "" {
				effType = targetType
			}
		} else if effType == "" {
			if inferred, ok := inferDTCGType(tok.rawValue); ok {
				effType = inferred
			}
		}

		if effType == "typography" {
			tok.isComposite = true
			if !tok.isAlias {
				if err := p.checkNestedAliases(tokPath, tok.rawValue, nextStack, visit); err != nil {
					return "", err
				}
			}
		} else if effType == "shadow" && !tok.isAlias {
			if err := p.checkNestedAliases(tokPath, tok.rawValue, nextStack, visit); err != nil {
				return "", err
			}
		}

		for _, modeKey := range slices.Sorted(maps.Keys(tok.modes)) {
			modeRaw := tok.modes[modeKey]
			target, isAlias, err := parseDTCGAliasJSON(modeRaw)
			if err != nil {
				return "", fmt.Errorf("token %q mode %q: %w", tokPath, modeKey, err)
			}
			if isAlias {
				if _, err := visit(target, nextStack); err != nil {
					return "", fmt.Errorf("token %q mode %q: %w", tokPath, modeKey, err)
				}
			} else if effType == "typography" || effType == "shadow" {
				if err := p.checkNestedAliases(fmt.Sprintf("%s[%s]", tokPath, modeKey), modeRaw, nextStack, visit); err != nil {
					return "", err
				}
			}
		}

		tok.effectiveType = effType
		state[tokPath] = 2
		return effType, nil
	}

	for _, tokPath := range p.order {
		if _, err := visit(tokPath, nil); err != nil {
			return err
		}
	}
	return nil
}

func (p *dtcgParser) checkNestedAliases(owner string, raw json.RawMessage, stack []string, visit func(string, []string) (string, error)) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil && obj != nil {
		for _, k := range slices.Sorted(maps.Keys(obj)) {
			target, isAlias, err := parseDTCGAliasJSON(obj[k])
			if err != nil {
				return fmt.Errorf("token %q field %q: %w", owner, k, err)
			}
			if isAlias {
				if _, err := visit(target, stack); err != nil {
					return fmt.Errorf("token %q field %q: %w", owner, k, err)
				}
			}
		}
		return nil
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err == nil {
		for i, item := range arr {
			if err := p.checkNestedAliases(fmt.Sprintf("%s[%d]", owner, i), item, stack, visit); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *dtcgParser) emitToken(tok *dtcgRawToken) error {
	switch tok.effectiveType {
	case "color", "dimension", "fontFamily", "fontWeight", "number", "duration", "cubicBezier", "shadow":
		return p.emitScalarToken(tok)
	case "typography":
		return p.emitTypographyToken(tok)
	case "":
		p.warnings = append(p.warnings, fmt.Sprintf("token %q: missing $type skipped", tok.path))
		return errSkipDTCGToken
	default:
		p.warnings = append(p.warnings, fmt.Sprintf("token %q: unsupported $type %q skipped", tok.path, tok.effectiveType))
		return errSkipDTCGToken
	}
}

func (p *dtcgParser) emitScalarToken(tok *dtcgRawToken) error {
	baseExpr, warns, err := p.convertValue(tok.effectiveType, tok.rawValue, nil)
	p.warnings = append(p.warnings, warns...)
	if err != nil {
		if errors.Is(err, errSkipDTCGToken) {
			return err
		}
		return fmt.Errorf("token %q: %w", tok.path, err)
	}

	if len(tok.modes) == 0 {
		p.setVar(tok.varName, tok.group, &varNode{expr: baseExpr})
		return nil
	}

	node := &varNode{}
	hasDefault := false
	hasLight, hasDark := false, false
	for _, modeKey := range slices.Sorted(maps.Keys(tok.modes)) {
		expr, mWarns, err := p.convertValue(tok.effectiveType, tok.modes[modeKey], nil)
		p.warnings = append(p.warnings, mWarns...)
		if err != nil {
			if errors.Is(err, errSkipDTCGToken) {
				continue
			}
			return fmt.Errorf("token %q mode %q: %w", tok.path, modeKey, err)
		}
		if modeKey == "default" {
			hasDefault = true
			node.cases = append(node.cases, varCase{node: &varNode{expr: expr}})
			continue
		}
		if modeKey == "light" {
			hasLight = true
		} else if modeKey == "dark" {
			hasDark = true
		}
		node.cases = append(node.cases, varCase{
			modes: strings.Fields(modeKey),
			node:  &varNode{expr: expr},
		})
	}
	if len(node.cases) == 0 {
		p.setVar(tok.varName, tok.group, &varNode{expr: baseExpr})
		return nil
	}
	if !hasDefault && !(hasLight && hasDark) {
		node.cases = append(node.cases, varCase{node: &varNode{expr: baseExpr}})
	}
	p.setVar(tok.varName, tok.group, node)
	return nil
}

func (p *dtcgParser) emitTypographyToken(tok *dtcgRawToken) error {
	baseFields, err := p.resolveTypographyObject(tok, nil)
	if err != nil {
		return fmt.Errorf("token %q: %w", tok.path, err)
	}
	modeFields := map[string]map[string]string{}
	for _, modeKey := range slices.Sorted(maps.Keys(tok.modes)) {
		fields, err := p.resolveTypographyRaw(tok.path, tok.modes[modeKey], nil)
		if err != nil {
			return fmt.Errorf("token %q mode %q: %w", tok.path, modeKey, err)
		}
		modeFields[modeKey] = fields
	}

	for _, field := range dtcgTypographyFields {
		baseExpr, hasBase := baseFields[field]
		var cases []varCase
		hasDefault, hasLight, hasDark := false, false, false
		for _, modeKey := range slices.Sorted(maps.Keys(modeFields)) {
			expr, ok := modeFields[modeKey][field]
			if !ok {
				continue
			}
			if modeKey == "default" {
				hasDefault = true
				cases = append(cases, varCase{node: &varNode{expr: expr}})
				continue
			}
			if modeKey == "light" {
				hasLight = true
			} else if modeKey == "dark" {
				hasDark = true
			}
			cases = append(cases, varCase{modes: strings.Fields(modeKey), node: &varNode{expr: expr}})
		}
		if !hasBase && len(cases) == 0 {
			continue
		}
		childName := tok.varName + "-" + dtcgTypographySuffix[field]
		if _, taken := p.vars.defs[childName]; taken {
			return fmt.Errorf("token %q: expanded typography variable %q collides with existing variable", tok.path, childName)
		}
		if len(cases) == 0 {
			p.setVar(childName, tok.varName, &varNode{expr: baseExpr})
			continue
		}
		if hasBase && !hasDefault && !(hasLight && hasDark) {
			cases = append(cases, varCase{node: &varNode{expr: baseExpr}})
		}
		p.setVar(childName, tok.varName, &varNode{cases: cases})
	}
	return nil
}

func (p *dtcgParser) resolveTypographyObject(tok *dtcgRawToken, seen []string) (map[string]string, error) {
	if tok.isAlias {
		target, ok := p.tokens[tok.aliasTarget]
		if !ok {
			return nil, fmt.Errorf("unresolved alias {%s}", tok.aliasTarget)
		}
		if slices.Contains(seen, target.path) {
			return nil, fmt.Errorf("alias cycle involving {%s}", target.path)
		}
		base, err := p.resolveTypographyObject(target, append(seen, tok.path))
		if err != nil {
			return nil, err
		}
		out := make(map[string]string, len(base))
		for field := range base {
			out[field] = "var(--" + target.varName + "-" + dtcgTypographySuffix[field] + ")"
		}
		return out, nil
	}
	return p.resolveTypographyRaw(tok.path, tok.rawValue, seen)
}

func (p *dtcgParser) resolveTypographyRaw(owner string, raw json.RawMessage, seen []string) (map[string]string, error) {
	if target, isAlias, err := parseDTCGAliasJSON(raw); err != nil {
		return nil, err
	} else if isAlias {
		tok, ok := p.tokens[target]
		if !ok {
			return nil, fmt.Errorf("unresolved alias {%s}", target)
		}
		return p.resolveTypographyObject(tok, seen)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, errors.New("typography value must be an object")
	}
	out := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(obj)) {
		fieldRaw := obj[k]
		var expr string
		var warns []string
		var err error
		switch k {
		case "fontFamily", "fontWeight":
			expr, warns, err = p.convertValue(k, fieldRaw, seen)
		case "fontSize", "letterSpacing":
			expr, warns, err = p.convertValue("dimension", fieldRaw, seen)
		case "lineHeight":
			if _, isAlias, aerr := parseDTCGAliasJSON(fieldRaw); aerr != nil {
				err = aerr
			} else if isAlias {
				expr, warns, err = p.convertValue("number", fieldRaw, seen)
			} else {
				var n float64
				if json.Unmarshal(fieldRaw, &n) == nil {
					if !isFinite(n) {
						err = errors.New("lineHeight must be finite")
					} else {
						expr = formatDTCGNum(n)
					}
				} else {
					expr, warns, err = p.convertValue("dimension", fieldRaw, seen)
				}
			}
		default:
			p.warnings = append(p.warnings, fmt.Sprintf("token %q: unknown typography field %q ignored", owner, k))
			continue
		}
		p.warnings = append(p.warnings, warns...)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", k, err)
		}
		out[k] = expr
	}
	return out, nil
}

func (p *dtcgParser) convertValue(typ string, raw json.RawMessage, seen []string) (string, []string, error) {
	if target, isAlias, err := parseDTCGAliasJSON(raw); err != nil {
		return "", nil, err
	} else if isAlias {
		tok, ok := p.tokens[target]
		if !ok {
			return "", nil, fmt.Errorf("unresolved alias {%s}", target)
		}
		if tok.isComposite {
			return "", nil, fmt.Errorf("composite token {%s} cannot be referenced as %s", target, typ)
		}
		if !isSupportedScalarType(tok.effectiveType) {
			return "", []string{fmt.Sprintf("alias {%s} points to unsupported token type %q", target, tok.effectiveType)}, errSkipDTCGToken
		}
		return "var(--" + tok.varName + ")", nil, nil
	}

	switch typ {
	case "color":
		return parseDTCGColor(raw)
	case "dimension":
		s, err := parseDTCGDimension(raw)
		return s, nil, err
	case "fontFamily":
		s, err := parseDTCGFontFamily(raw)
		return s, nil, err
	case "fontWeight":
		s, err := parseDTCGFontWeight(raw)
		return s, nil, err
	case "number":
		var n float64
		if err := json.Unmarshal(raw, &n); err != nil || !isFinite(n) {
			return "", nil, errors.New("number value must be a finite JSON number")
		}
		return formatDTCGNum(n), nil, nil
	case "duration":
		s, err := parseDTCGDuration(raw)
		return s, nil, err
	case "cubicBezier":
		s, err := parseDTCGCubicBezier(raw)
		return s, nil, err
	case "shadow":
		return p.parseDTCGShadow(raw, seen)
	default:
		return "", nil, errSkipDTCGToken
	}
}

func (p *dtcgParser) resolveConcreteValue(typ string, raw json.RawMessage, seen []string) (string, []string, error) {
	if target, isAlias, err := parseDTCGAliasJSON(raw); err != nil {
		return "", nil, err
	} else if isAlias {
		if slices.Contains(seen, target) {
			return "", nil, fmt.Errorf("alias cycle detected through {%s}", target)
		}
		tok, ok := p.tokens[target]
		if !ok {
			return "", nil, fmt.Errorf("unresolved alias {%s}", target)
		}
		return p.resolveConcreteValue(typ, tok.rawValue, append(seen, target))
	}
	return p.convertValue(typ, raw, seen)
}

func (p *dtcgParser) parseDTCGShadow(raw json.RawMessage, seen []string) (string, []string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return "", nil, fmt.Errorf("invalid shadow array: %w", err)
		}
		if len(items) == 0 {
			return "", nil, errors.New("shadow array must not be empty")
		}
		var out []string
		var warns []string
		for i, item := range items {
			s, w, err := p.parseOneDTCGShadow(item, seen)
			warns = append(warns, w...)
			if err != nil {
				return "", warns, fmt.Errorf("shadow[%d]: %w", i, err)
			}
			out = append(out, s)
		}
		return strings.Join(out, ", "), warns, nil
	}
	return p.parseOneDTCGShadow(raw, seen)
}

func (p *dtcgParser) parseOneDTCGShadow(raw json.RawMessage, seen []string) (string, []string, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return "", nil, errors.New("shadow value must be an object or array of objects")
	}
	var warns []string
	req := func(field, typ string) (string, error) {
		val, ok := obj[field]
		if !ok {
			return "", fmt.Errorf("shadow missing %q", field)
		}
		s, w, err := p.resolveConcreteValue(typ, val, seen)
		warns = append(warns, w...)
		if err != nil {
			return "", fmt.Errorf("shadow %q: %w", field, err)
		}
		return s, nil
	}
	colorStr, err := req("color", "color")
	if err != nil {
		return "", warns, err
	}
	offsetX, err := req("offsetX", "dimension")
	if err != nil {
		return "", warns, err
	}
	offsetY, err := req("offsetY", "dimension")
	if err != nil {
		return "", warns, err
	}
	blur, err := req("blur", "dimension")
	if err != nil {
		return "", warns, err
	}
	spread := "0px"
	if rawSpread, ok := obj["spread"]; ok {
		var sw []string
		spread, sw, err = p.resolveConcreteValue("dimension", rawSpread, seen)
		warns = append(warns, sw...)
		if err != nil {
			return "", warns, fmt.Errorf("shadow \"spread\": %w", err)
		}
	}
	inset := false
	if rawInset, ok := obj["inset"]; ok {
		if err := json.Unmarshal(rawInset, &inset); err != nil {
			return "", warns, errors.New("shadow \"inset\" must be a boolean")
		}
	}
	parts := make([]string, 0, 6)
	if inset {
		parts = append(parts, "inset")
	}
	parts = append(parts, offsetX, offsetY, blur, spread, colorStr)
	return strings.Join(parts, " "), warns, nil
}

func (p *dtcgParser) setVar(name, group string, node *varNode) {
	p.vars.defs[name] = node
	p.vars.Names = append(p.vars.Names, name)
	if group != "" {
		p.vars.groups[name] = group
	}
}

func parseDTCGColor(raw json.RawMessage) (string, []string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "#") {
			c, ok := hexColor(s[1:])
			if !ok {
				return "", nil, fmt.Errorf("invalid hex color %q", s)
			}
			return c.String(), nil, nil
		}
		if c, ok := namedColor(s); ok {
			return c.String(), nil, nil
		}
		val, evalErr := evalExpr(s, &exprEnv{})
		if evalErr == nil && val.Kind == ColorValue {
			return val.Color.String(), nil, nil
		}
		return "", nil, fmt.Errorf("invalid color value %q", s)
	}

	var obj struct {
		ColorSpace string            `json:"colorSpace"`
		Components []json.RawMessage `json:"components"`
		Alpha      *float64          `json:"alpha"`
		Hex        string            `json:"hex"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", nil, fmt.Errorf("color must be a hex string or DTCG color object: %w", err)
	}
	space := strings.ToLower(strings.TrimSpace(obj.ColorSpace))
	if space == "" {
		return "", nil, errors.New("color object missing colorSpace")
	}
	alpha := 1.0
	if obj.Alpha != nil {
		if !isFinite(*obj.Alpha) || *obj.Alpha < 0 || *obj.Alpha > 1 {
			return "", nil, fmt.Errorf("color alpha %v must be in [0, 1]", *obj.Alpha)
		}
		alpha = *obj.Alpha
	}
	var fallbackHex Color
	hasHex := false
	if obj.Hex != "" {
		c, ok := hexColor(strings.TrimPrefix(strings.TrimSpace(obj.Hex), "#"))
		if !ok {
			return "", nil, fmt.Errorf("invalid color hex fallback %q", obj.Hex)
		}
		fallbackHex = c
		fallbackHex.A = alpha
		hasHex = true
	}

	var comps [3]float64
	hasComps := len(obj.Components) == 3
	if len(obj.Components) != 0 && len(obj.Components) != 3 {
		return "", nil, fmt.Errorf("color components must have 3 entries, got %d", len(obj.Components))
	}
	if hasComps {
		for i, rc := range obj.Components {
			var noneStr string
			if json.Unmarshal(rc, &noneStr) == nil {
				if noneStr != "none" {
					return "", nil, fmt.Errorf("color component %d: invalid keyword %q", i, noneStr)
				}
				comps[i] = 0
				continue
			}
			var n float64
			if err := json.Unmarshal(rc, &n); err != nil || !isFinite(n) {
				return "", nil, fmt.Errorf("color component %d must be a finite number or \"none\"", i)
			}
			comps[i] = n
		}
	}

	if !hasComps {
		if hasHex {
			return fallbackHex.String(), nil, nil
		}
		return "", nil, errors.New("color object requires components or hex")
	}

	var c Color
	switch space {
	case "srgb":
		c = Color{R: comps[0], G: comps[1], B: comps[2], A: alpha}
	case "srgb-linear":
		c = Color{R: fromLinear(comps[0]), G: fromLinear(comps[1]), B: fromLinear(comps[2]), A: alpha}
	case "hsl":
		c = fromHSL(comps[0], comps[1]/100, comps[2]/100, alpha)
	case "oklab":
		c = fromOklab(comps[0], comps[1], comps[2], alpha)
	case "oklch":
		c = fromOklch(comps[0], math.Max(0, comps[1]), comps[2], alpha)
	case "display-p3":
		c = fromDisplayP3(comps[0], comps[1], comps[2], alpha)
	default:
		if hasHex {
			return fallbackHex.String(), []string{fmt.Sprintf("colorSpace %q converted using hex fallback", obj.ColorSpace)}, nil
		}
		return "", []string{fmt.Sprintf("unsupported colorSpace %q skipped", obj.ColorSpace)}, errSkipDTCGToken
	}
	return c.String(), nil, nil
}

// fromDisplayP3 converts Display P3 components (D65 white point) to sRGB via
// linear Display P3 -> linear sRGB matrix from CSS Color 4.
func fromDisplayP3(r, g, b, alpha float64) Color {
	lr, lg, lb := toLinear(r), toLinear(g), toLinear(b)
	sr := 1.2249401*lr - 0.2249401*lg
	sg := -0.0420569*lr + 1.0420569*lg
	sb := -0.0196376*lr - 0.0786361*lg + 1.0982737*lb
	return Color{R: fromLinear(sr), G: fromLinear(sg), B: fromLinear(sb), A: alpha}
}

func parseDTCGDimension(raw json.RawMessage) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		s = strings.TrimSpace(s)
		if s == "0" {
			return "0px", nil
		}
		for _, unit := range []string{"px", "rem", "em", "pt"} {
			if numStr, ok := strings.CutSuffix(s, unit); ok {
				n, err := strconv.ParseFloat(strings.TrimSpace(numStr), 64)
				if err != nil || !isFinite(n) {
					return "", fmt.Errorf("invalid dimension %q", s)
				}
				return formatDTCGNum(n) + unit, nil
			}
		}
		return "", fmt.Errorf("invalid dimension %q; expected px or rem", s)
	}
	var obj struct {
		Value *float64 `json:"value"`
		Unit  string   `json:"unit"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", fmt.Errorf("dimension must be a string or {value, unit} object: %w", err)
	}
	if obj.Value == nil || !isFinite(*obj.Value) {
		return "", errors.New("dimension object missing finite value")
	}
	switch obj.Unit {
	case "px", "rem":
		return formatDTCGNum(*obj.Value) + obj.Unit, nil
	default:
		return "", fmt.Errorf("invalid dimension unit %q; expected px or rem", obj.Unit)
	}
}

func parseDTCGFontFamily(raw json.RawMessage) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		s = strings.TrimSpace(s)
		if s == "" {
			return "", errors.New("fontFamily string must not be empty")
		}
		return s, nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		if len(list) == 0 {
			return "", errors.New("fontFamily array must not be empty")
		}
		out := make([]string, 0, len(list))
		for _, item := range list {
			item = strings.TrimSpace(item)
			if item == "" {
				return "", errors.New("fontFamily array entries must not be empty")
			}
			out = append(out, item)
		}
		return strings.Join(out, ", "), nil
	}
	return "", errors.New("fontFamily must be a string or array of strings")
}

func parseDTCGFontWeight(raw json.RawMessage) (string, error) {
	var n float64
	if err := json.Unmarshal(raw, &n); err == nil {
		if !isFinite(n) || n < 1 || n > 1000 {
			return "", fmt.Errorf("fontWeight %v must be in [1, 1000]", n)
		}
		return formatDTCGNum(n), nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		key := strings.ToLower(strings.TrimSpace(s))
		if w, ok := dtcgFontWeights[key]; ok {
			return formatDTCGNum(w), nil
		}
		if parsed, err := strconv.ParseFloat(key, 64); err == nil && isFinite(parsed) && parsed >= 1 && parsed <= 1000 {
			return formatDTCGNum(parsed), nil
		}
		return "", fmt.Errorf("invalid fontWeight %q", s)
	}
	return "", errors.New("fontWeight must be a number or named weight")
}

func parseDTCGDuration(raw json.RawMessage) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		s = strings.TrimSpace(s)
		for _, unit := range []string{"ms", "s"} {
			if numStr, ok := strings.CutSuffix(s, unit); ok {
				n, err := strconv.ParseFloat(strings.TrimSpace(numStr), 64)
				if err != nil || !isFinite(n) || n < 0 {
					return "", fmt.Errorf("invalid duration %q", s)
				}
				return formatDTCGNum(n) + unit, nil
			}
		}
		return "", fmt.Errorf("invalid duration %q; expected ms or s", s)
	}
	var obj struct {
		Value *float64 `json:"value"`
		Unit  string   `json:"unit"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", fmt.Errorf("duration must be a string or {value, unit} object: %w", err)
	}
	if obj.Value == nil || !isFinite(*obj.Value) || *obj.Value < 0 {
		return "", errors.New("duration object missing non-negative finite value")
	}
	switch obj.Unit {
	case "ms", "s":
		return formatDTCGNum(*obj.Value) + obj.Unit, nil
	default:
		return "", fmt.Errorf("invalid duration unit %q; expected ms or s", obj.Unit)
	}
}

func parseDTCGCubicBezier(raw json.RawMessage) (string, error) {
	var vals []float64
	if err := json.Unmarshal(raw, &vals); err != nil {
		return "", fmt.Errorf("cubicBezier must be an array of 4 numbers: %w", err)
	}
	if len(vals) != 4 {
		return "", fmt.Errorf("cubicBezier must contain 4 numbers, got %d", len(vals))
	}
	for i, v := range vals {
		if !isFinite(v) {
			return "", fmt.Errorf("cubicBezier[%d] must be finite", i)
		}
	}
	if vals[0] < 0 || vals[0] > 1 || vals[2] < 0 || vals[2] > 1 {
		return "", fmt.Errorf("cubicBezier x control points must be in [0, 1], got [%v, %v]", vals[0], vals[2])
	}
	return fmt.Sprintf("%s, %s, %s, %s",
		formatDTCGNum(vals[0]),
		formatDTCGNum(vals[1]),
		formatDTCGNum(vals[2]),
		formatDTCGNum(vals[3]),
	), nil
}

func parseDTCGAliasJSON(raw json.RawMessage) (string, bool, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false, nil
	}
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "{") {
		return "", false, nil
	}
	if !strings.HasSuffix(s, "}") {
		return "", false, fmt.Errorf("invalid alias syntax %q", s)
	}
	target := strings.TrimSpace(s[1 : len(s)-1])
	if target == "" || strings.ContainsAny(target, "{} \t\n") || strings.HasPrefix(target, ".") || strings.HasSuffix(target, ".") || strings.Contains(target, "..") {
		return "", false, fmt.Errorf("invalid alias target %q", s)
	}
	return target, true, nil
}

func inferDTCGType(raw json.RawMessage) (string, bool) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "#") {
			if _, ok := hexColor(s[1:]); ok {
				return "color", true
			}
		}
		if _, unit, ok := parseDurationString(s); ok && unit != "" {
			return "duration", true
		}
		if _, ok := parseLiteralDimension(s); ok {
			return "dimension", true
		}
		return "", false
	}
	var n float64
	if err := json.Unmarshal(raw, &n); err == nil && isFinite(n) {
		return "number", true
	}
	var arr []float64
	if err := json.Unmarshal(raw, &arr); err == nil && len(arr) == 4 {
		return "cubicBezier", true
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil && obj != nil {
		if _, hasCS := obj["colorSpace"]; hasCS {
			return "color", true
		}
		if rawUnit, hasUnit := obj["unit"]; hasUnit {
			var u string
			if json.Unmarshal(rawUnit, &u) == nil {
				switch u {
				case "px", "rem":
					return "dimension", true
				case "ms", "s":
					return "duration", true
				}
			}
		}
		if _, hasOX := obj["offsetX"]; hasOX {
			return "shadow", true
		}
		if _, hasFF := obj["fontFamily"]; hasFF {
			if _, hasFS := obj["fontSize"]; hasFS {
				return "typography", true
			}
		}
	}
	return "", false
}

func isSupportedScalarType(t string) bool {
	switch t {
	case "color", "dimension", "fontFamily", "fontWeight", "number", "duration", "cubicBezier", "shadow":
		return true
	}
	return false
}

func joinDTCGPath(groups []string, key string) string {
	if len(groups) == 0 {
		return key
	}
	return strings.Join(groups, ".") + "." + key
}

func sanitizeDTCGVarName(raw string) (string, bool) {
	if validVarName(raw) {
		return raw, false
	}
	var b strings.Builder
	b.Grow(len(raw) + 2)
	for i := range len(raw) {
		c := raw[i]
		if isNameByte(c) {
			b.WriteByte(c)
		} else {
			b.WriteByte('-')
		}
	}
	out := b.String()
	if out == "" || !isNameStart(out[0]) || out[0] == '_' {
		out = "t-" + out
	}
	return out, true
}

func formatDTCGNum(f float64) string {
	if f == 0 {
		return "0"
	}
	return strconv.FormatFloat(roundFloat(f, 6), 'f', -1, 64)
}

// ExportDTCG converts vars into a deterministic, pretty-printed W3C DTCG
// 2025.10 tokens.json document. Mode axes and per-mode overrides are exported
// under $extensions["com.scenra.modes"].
func ExportDTCG(vars *Variables) ([]byte, error) {
	if vars == nil || len(vars.Names) == 0 {
		return []byte("{}\n"), nil
	}

	rawSegs := make(map[string][]string, len(vars.Names))
	dirUsed := map[string]bool{}
	for _, name := range vars.Names {
		segs := dtcgExportSegments(name, vars.groups[name])
		rawSegs[name] = segs
		for i := 1; i < len(segs); i++ {
			dirUsed[strings.Join(segs[:i], ".")] = true
		}
	}

	effectiveSegs := make(map[string][]string, len(vars.Names))
	aliasPaths := make(map[string]string, len(vars.Names))
	for _, name := range vars.Names {
		segs := rawSegs[name]
		if dirUsed[strings.Join(segs, ".")] {
			segs = append(slices.Clone(segs), "$root")
		}
		effectiveSegs[name] = segs
		aliasPaths[name] = strings.Join(segs, ".")
	}

	root := map[string]any{}
	if len(vars.Axes) > 0 {
		axesMap := make(map[string][]string, len(vars.Axes))
		for _, ax := range vars.Axes {
			axesMap[ax.Name] = slices.Clone(ax.Modes)
		}
		root["$extensions"] = map[string]any{
			"com.scenra.modes": axesMap,
		}
	}

	defaultModes := append([]string{"light"}, vars.Defaults()...)
	resolvedCache := map[string]Resolved{
		strings.Join(defaultModes, " "): vars.Resolve(defaultModes, nil),
	}
	resolveCached := func(modes []string) Resolved {
		key := strings.Join(modes, " ")
		if r, ok := resolvedCache[key]; ok {
			return r
		}
		r := vars.Resolve(modes, nil)
		resolvedCache[key] = r
		return r
	}

	for _, name := range vars.Names {
		node := vars.defs[name]
		if node == nil {
			continue
		}
		entry := dtcgExportToken(name, node, vars, aliasPaths, defaultModes, resolveCached)
		insertDTCGEntry(root, effectiveSegs[name], entry)
	}

	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func dtcgExportSegments(name, group string) []string {
	if group == "" {
		return []string{name}
	}
	leaf := strings.TrimPrefix(name, group+"-")
	if leaf == "" {
		leaf = name
	}
	var segs []string
	for _, part := range strings.Split(group, "-") {
		if part != "" {
			segs = append(segs, part)
		}
	}
	return append(segs, leaf)
}

func insertDTCGEntry(root map[string]any, segs []string, entry map[string]any) {
	cur := root
	for _, seg := range segs[:len(segs)-1] {
		next, ok := cur[seg].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[seg] = next
		}
		cur = next
	}
	cur[segs[len(segs)-1]] = entry
}

type dtcgFlatCase struct {
	key   string
	modes []string
	expr  string
}

func flattenVarNode(n *varNode, prefix []string) []dtcgFlatCase {
	if n.cases == nil {
		key := "default"
		if len(prefix) > 0 {
			key = strings.Join(prefix, " ")
		}
		return []dtcgFlatCase{{key: key, modes: slices.Clone(prefix), expr: n.expr}}
	}
	var out []dtcgFlatCase
	for _, c := range n.cases {
		next := append(slices.Clone(prefix), c.modes...)
		out = append(out, flattenVarNode(c.node, next)...)
	}
	return out
}

func dtcgExportToken(name string, node *varNode, vars *Variables, aliasPaths map[string]string, defaultModes []string, resolveCached func([]string) Resolved) map[string]any {
	defaultExpr := ""
	if leaf, err := node.pick(defaultModes); err == nil {
		defaultExpr = leaf.expr
	} else if flat := flattenVarNode(node, nil); len(flat) > 0 {
		defaultExpr = flat[0].expr
	}

	tokType, baseVal := dtcgExportExpr(name, defaultExpr, defaultModes, vars, aliasPaths, resolveCached(defaultModes))
	entry := map[string]any{
		"$value": baseVal,
	}
	if tokType != "" {
		entry["$type"] = tokType
	}

	if node.cases != nil {
		flat := flattenVarNode(node, nil)
		modeMap := make(map[string]any, len(flat))
		for _, fc := range flat {
			evalModes := defaultModes
			if len(fc.modes) > 0 {
				evalModes = vars.WithModes(defaultModes, fc.key)
			}
			_, mv := dtcgExportExpr(name, fc.expr, evalModes, vars, aliasPaths, resolveCached(evalModes))
			modeMap[fc.key] = mv
		}
		entry["$extensions"] = map[string]any{
			"com.scenra.modes": modeMap,
		}
	}
	return entry
}

func dtcgExportExpr(name, expr string, modes []string, vars *Variables, aliasPaths map[string]string, resolved Resolved) (string, any) {
	if ref, ok := parsePureVarRef(expr); ok {
		tokType := ""
		if val, ok := resolved.Values[name]; ok {
			tokType, _ = dtcgTypeAndValue(name, expr, val)
		} else if val, ok := resolved.Values[ref]; ok {
			tokType, _ = dtcgTypeAndValue(ref, expr, val)
		}
		if tp, ok := aliasPaths[ref]; ok {
			return tokType, "{" + tp + "}"
		}
		return tokType, "{" + ref + "}"
	}

	if val, ok := resolved.Values[name]; ok {
		if leaf, err := vars.defs[name].pick(modes); err == nil && leaf.expr == expr {
			return dtcgTypeAndValue(name, expr, val)
		}
	}
	val, err := evalExpr(expr, &exprEnv{
		lookup: func(ref string) (Value, error) {
			if v, ok := resolved.Values[ref]; ok {
				return v, nil
			}
			return Value{}, fmt.Errorf("there is no variable --%s", ref)
		},
	})
	if err == nil {
		return dtcgTypeAndValue(name, expr, val)
	}
	return "", strings.TrimSpace(expr)
}

func dtcgTypeAndValue(name, expr string, v Value) (string, any) {
	switch v.Kind {
	case ColorValue:
		return "color", dtcgColorObject(v.Color)
	case LengthValue:
		if dim, ok := parseLiteralDimension(expr); ok {
			return "dimension", dim
		}
		return "dimension", map[string]any{
			"value": roundFloat(v.Num, 6),
			"unit":  "px",
		}
	case NumberValue:
		if v.Unit == "" {
			if strings.Contains(strings.ToLower(name), "weight") && v.Num >= 1 && v.Num <= 1000 {
				return "fontWeight", roundFloat(v.Num, 6)
			}
			return "number", roundFloat(v.Num, 6)
		}
		return "", v.String()
	default:
		s := strings.TrimSpace(v.Str)
		if num, unit, ok := parseDurationString(s); ok {
			return "duration", map[string]any{"value": roundFloat(num, 6), "unit": unit}
		}
		if bezier, ok := parseCubicBezierString(s); ok {
			return "cubicBezier", bezier
		}
		if shadowVal, ok := parseShadowString(s); ok {
			return "shadow", shadowVal
		}
		if strings.Contains(strings.ToLower(name), "font") {
			if strings.Contains(s, ",") {
				parts := strings.Split(s, ",")
				out := make([]string, 0, len(parts))
				for _, part := range parts {
					if t := strings.TrimSpace(part); t != "" {
						out = append(out, t)
					}
				}
				if len(out) > 0 {
					return "fontFamily", out
				}
			}
			return "fontFamily", s
		}
		return "", s
	}
}

func dtcgColorObject(c Color) map[string]any {
	obj := map[string]any{
		"colorSpace": "srgb",
		"components": []float64{
			roundFloat(clamp01(c.R), 6),
			roundFloat(clamp01(c.G), 6),
			roundFloat(clamp01(c.B), 6),
		},
		"hex": fmt.Sprintf("#%06x", c.RGBA()>>8),
	}
	if a := roundFloat(clamp01(c.A), 4); a < 1 {
		obj["alpha"] = a
	}
	return obj
}

func parsePureVarRef(expr string) (string, bool) {
	s := strings.TrimSpace(expr)
	inner, ok := strings.CutPrefix(s, "var(--")
	if !ok || !strings.HasSuffix(inner, ")") {
		return "", false
	}
	ref := strings.TrimSuffix(inner, ")")
	if !validVarName(ref) {
		return "", false
	}
	return ref, true
}

func parseLiteralDimension(s string) (map[string]any, bool) {
	s = strings.TrimSpace(s)
	for _, unit := range []string{"px", "rem"} {
		if numStr, ok := strings.CutSuffix(s, unit); ok {
			n, err := strconv.ParseFloat(strings.TrimSpace(numStr), 64)
			if err == nil && isFinite(n) {
				return map[string]any{"value": roundFloat(n, 6), "unit": unit}, true
			}
		}
	}
	return nil, false
}

func parseDurationString(s string) (float64, string, bool) {
	s = strings.TrimSpace(s)
	for _, unit := range []string{"ms", "s"} {
		if numStr, ok := strings.CutSuffix(s, unit); ok {
			n, err := strconv.ParseFloat(strings.TrimSpace(numStr), 64)
			if err == nil && isFinite(n) && n >= 0 {
				return n, unit, true
			}
		}
	}
	return 0, "", false
}

func parseCubicBezierString(s string) ([]float64, bool) {
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return nil, false
	}
	vals := make([]float64, 4)
	for i, part := range parts {
		n, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil || !isFinite(n) {
			return nil, false
		}
		vals[i] = roundFloat(n, 6)
	}
	if vals[0] < 0 || vals[0] > 1 || vals[2] < 0 || vals[2] > 1 {
		return nil, false
	}
	return vals, true
}

func parseShadowString(s string) (any, bool) {
	layers := strings.Split(s, ",")
	out := make([]map[string]any, 0, len(layers))
	for _, layer := range layers {
		fields := strings.Fields(layer)
		inset := false
		if len(fields) > 0 && fields[0] == "inset" {
			inset = true
			fields = fields[1:]
		}
		if len(fields) != 4 && len(fields) != 5 {
			return nil, false
		}
		colorField := fields[len(fields)-1]
		if !strings.HasPrefix(colorField, "#") {
			return nil, false
		}
		c, ok := hexColor(colorField[1:])
		if !ok {
			return nil, false
		}
		dims := fields[:len(fields)-1]
		parsedDims := make([]map[string]any, len(dims))
		for i, d := range dims {
			dm, ok := parseLiteralDimension(d)
			if !ok {
				return nil, false
			}
			parsedDims[i] = dm
		}
		item := map[string]any{
			"color":   dtcgColorObject(c),
			"offsetX": parsedDims[0],
			"offsetY": parsedDims[1],
			"blur":    parsedDims[2],
		}
		if len(parsedDims) == 4 {
			item["spread"] = parsedDims[3]
		} else {
			item["spread"] = map[string]any{"value": 0, "unit": "px"}
		}
		if inset {
			item["inset"] = true
		}
		out = append(out, item)
	}
	if len(out) == 1 {
		return out[0], true
	}
	return out, true
}
