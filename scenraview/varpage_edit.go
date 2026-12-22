package scenraview

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
	"go.yaml.in/yaml/v3"
	"golang.org/x/text/language"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
	"github.com/nsgo-dev/nsgo-scenra/scenraview/locales"
)

const starterVariablesYAML = `modes:
  brand: [coffee, tea]
variables:
  brand:
    light: "#d97706"
    dark: "#fbbf24"
  accent: shades(var(--brand))
  radius: 10px
  gutter: 16px
`

const (
	varStudioTabVariables = "variables"
	varStudioTabLocales   = "locales"
)

type varCaseEntry struct {
	Mode string
	Expr string
}

type varRawDef struct {
	Found       bool
	DerivedFrom string
	Single      bool
	Expr        string
	Cases       []varCaseEntry
}

type localeCellKey struct {
	lang string
	key  string
}

type varStudioState struct {
	tab    *core.Signal[string]
	picked *core.Signal[map[string]string]

	// Variables tab edit/add state.
	editingVar       *core.Signal[string]
	editSingle       *core.Signal[bool]
	editExpr         *core.Signal[string]
	editCases        *core.Signal[[]varCaseEntry]
	editCasesVer     *core.Signal[int]
	newCaseMode      *core.Signal[string]
	newCaseExpr      *core.Signal[string]
	varEditErr       *core.Signal[string]
	confirmDeleteVar *core.Signal[string]
	varPageErr       *core.Signal[string]

	showAddVar  *core.Signal[bool]
	addVarName  *core.Signal[string]
	addVarGroup *core.Signal[string]
	addVarSplit *core.Signal[bool]
	addVarExpr  *core.Signal[string]
	addVarLight *core.Signal[string]
	addVarDark  *core.Signal[string]
	addVarErr   *core.Signal[string]

	showAddMode  *core.Signal[bool]
	addAxisName  *core.Signal[string]
	addModeNames *core.Signal[string]
	addModeErr   *core.Signal[string]

	// Locales tab filter/edit/add state.
	localeSearch      *core.Signal[string]
	localeMissingOnly *core.Signal[bool]
	editingCell       *core.Signal[localeCellKey]
	editingCellVal    *core.Signal[string]
	editingCellErr    *core.Signal[string]
	confirmDeleteKey  *core.Signal[string]
	localePageErr     *core.Signal[string]

	showAddKey    *core.Signal[bool]
	addKeyName    *core.Signal[string]
	addKeyValue   *core.Signal[string]
	addKeyTargets *core.Signal[map[string]bool]
	addKeyErr     *core.Signal[string]

	showAddLang *core.Signal[bool]
	addLangTag  *core.Signal[string]
	addLangErr  *core.Signal[string]
}

func newVarStudioState(cx *core.Scope, e *Editor) *varStudioState {
	s := &varStudioState{
		tab:               core.NewSignal(cx, varStudioTabVariables),
		picked:            core.NewSignalFunc(cx, map[string]string(nil), maps.Equal[map[string]string]),
		editingVar:        core.NewSignal(cx, ""),
		editSingle:        core.NewSignal(cx, true),
		editExpr:          core.NewSignal(cx, ""),
		editCases:         core.NewSignalFunc(cx, []varCaseEntry(nil), slices.Equal),
		editCasesVer:      core.NewSignal(cx, 0),
		newCaseMode:       core.NewSignal(cx, ""),
		newCaseExpr:       core.NewSignal(cx, ""),
		varEditErr:        core.NewSignal(cx, ""),
		confirmDeleteVar:  core.NewSignal(cx, ""),
		varPageErr:        core.NewSignal(cx, ""),
		showAddVar:        core.NewSignal(cx, false),
		addVarName:        core.NewSignal(cx, ""),
		addVarGroup:       core.NewSignal(cx, ""),
		addVarSplit:       core.NewSignal(cx, false),
		addVarExpr:        core.NewSignal(cx, ""),
		addVarLight:       core.NewSignal(cx, ""),
		addVarDark:        core.NewSignal(cx, ""),
		addVarErr:         core.NewSignal(cx, ""),
		showAddMode:       core.NewSignal(cx, false),
		addAxisName:       core.NewSignal(cx, ""),
		addModeNames:      core.NewSignal(cx, ""),
		addModeErr:        core.NewSignal(cx, ""),
		localeSearch:      core.NewSignal(cx, ""),
		localeMissingOnly: core.NewSignal(cx, false),
		editingCell:       core.NewSignal(cx, localeCellKey{}),
		editingCellVal:    core.NewSignal(cx, ""),
		editingCellErr:    core.NewSignal(cx, ""),
		confirmDeleteKey:  core.NewSignal(cx, ""),
		localePageErr:     core.NewSignal(cx, ""),
		showAddKey:        core.NewSignal(cx, false),
		addKeyName:        core.NewSignal(cx, ""),
		addKeyValue:       core.NewSignal(cx, ""),
		addKeyTargets:     core.NewSignalFunc(cx, map[string]bool(nil), maps.Equal[map[string]bool]),
		addKeyErr:         core.NewSignal(cx, ""),
		showAddLang:       core.NewSignal(cx, false),
		addLangTag:        core.NewSignal(cx, ""),
		addLangErr:        core.NewSignal(cx, ""),
	}
	// Reset transient forms and inline editors when switching projects.
	root := core.NewMemo(cx, e.root.Get)
	cx.Effect(func() {
		root.Get()
		core.Untracked(cx, func() bool {
			s.clearVarTransient()
			s.clearLocaleTransient()
			return true
		})
	})
	return s
}

func (s *varStudioState) clearVarTransient() {
	s.editingVar.Set("")
	s.varEditErr.Set("")
	s.confirmDeleteVar.Set("")
	s.varPageErr.Set("")
	s.addVarErr.Set("")
	s.addModeErr.Set("")
	s.newCaseMode.Set("")
	s.newCaseExpr.Set("")
}

func (s *varStudioState) clearLocaleTransient() {
	s.editingCell.Set(localeCellKey{})
	s.editingCellVal.Set("")
	s.editingCellErr.Set("")
	s.confirmDeleteKey.Set("")
	s.localePageErr.Set("")
	s.addKeyTargets.Set(nil)
	s.addKeyErr.Set("")
	s.addLangErr.Set("")
}

func (s *varStudioState) openVarEdit(root string, vars *flowfile.Variables, name string) {
	tr := locales.In(locales.Source)
	data, ok := readProjectFileBytes(root, flowfile.VariablesFile)
	if !ok {
		s.varPageErr.Set(tr.VarInherited())
		return
	}
	def := loadVariableDef(data, vars, name)
	target := name
	if !def.Found && def.DerivedFrom != "" {
		target = def.DerivedFrom
		def = loadVariableDef(data, vars, target)
	}
	if !def.Found {
		s.varPageErr.Set(tr.VarNotFound(name))
		return
	}
	s.varPageErr.Set("")
	s.confirmDeleteVar.Set("")
	s.varEditErr.Set("")
	s.newCaseMode.Set("")
	s.newCaseExpr.Set("")
	s.editSingle.Set(def.Single)
	s.editExpr.Set(def.Expr)
	s.editCases.Set(slices.Clone(def.Cases))
	s.editCasesVer.Set(s.editCasesVer.GetUntracked() + 1)
	s.editingVar.Set(target)
}

func (s *varStudioState) saveVarEdit(e *Editor, name string) {
	tr := locales.For(e.cx)
	if e.locked() {
		s.varEditErr.Set(tr.VarLocked())
		return
	}
	root := e.studioRoot()
	data, ok := readProjectFileBytes(root, flowfile.VariablesFile)
	if !ok {
		s.varEditErr.Set(tr.VarInherited())
		return
	}
	next, err := upsertVariableYAML(data, name, "", s.editSingle.GetUntracked(), s.editExpr.GetUntracked(), s.editCases.GetUntracked())
	if err != nil {
		s.varEditErr.Set(err.Error())
		return
	}
	if _, _, err := e.writeAssetAsked(flowfile.VariablesFile, next, false); err != nil {
		s.varEditErr.Set(err.Error())
		return
	}
	s.editingVar.Set("")
	s.varEditErr.Set("")
	s.varPageErr.Set("")
}

func (s *varStudioState) deleteVar(e *Editor, name string) {
	tr := locales.For(e.cx)
	if e.locked() {
		s.varPageErr.Set(tr.VarLocked())
		return
	}
	root := e.studioRoot()
	data, ok := readProjectFileBytes(root, flowfile.VariablesFile)
	if !ok {
		s.varPageErr.Set(tr.VarInherited())
		return
	}
	next, err := deleteVariableYAML(data, name)
	if err != nil {
		s.varPageErr.Set(err.Error())
		return
	}
	if _, _, err := e.writeAssetAsked(flowfile.VariablesFile, next, false); err != nil {
		s.varPageErr.Set(err.Error())
		return
	}
	s.confirmDeleteVar.Set("")
	if s.editingVar.GetUntracked() == name {
		s.editingVar.Set("")
	}
	s.varPageErr.Set("")
}

func (s *varStudioState) submitAddVar(e *Editor) {
	tr := locales.For(e.cx)
	if e.locked() {
		s.addVarErr.Set(tr.VarLocked())
		return
	}
	root := e.studioRoot()
	data, ok := readProjectFileBytes(root, flowfile.VariablesFile)
	if !ok {
		s.addVarErr.Set(tr.VarInherited())
		return
	}
	name := strings.TrimSpace(s.addVarName.GetUntracked())
	group := strings.TrimSpace(s.addVarGroup.GetUntracked())
	split := s.addVarSplit.GetUntracked()
	var (
		expr  string
		cases []varCaseEntry
	)
	if split {
		cases = []varCaseEntry{
			{Mode: "light", Expr: strings.TrimSpace(s.addVarLight.GetUntracked())},
			{Mode: "dark", Expr: strings.TrimSpace(s.addVarDark.GetUntracked())},
		}
	} else {
		expr = strings.TrimSpace(s.addVarExpr.GetUntracked())
	}
	next, err := addVariableYAML(data, name, group, !split, expr, cases)
	if err != nil {
		s.addVarErr.Set(err.Error())
		return
	}
	if _, _, err := e.writeAssetAsked(flowfile.VariablesFile, next, false); err != nil {
		s.addVarErr.Set(err.Error())
		return
	}
	s.addVarName.Set("")
	s.addVarGroup.Set("")
	s.addVarExpr.Set("")
	s.addVarLight.Set("")
	s.addVarDark.Set("")
	s.addVarErr.Set("")
	s.showAddVar.Set(false)
	s.varPageErr.Set("")
}

func (s *varStudioState) submitAddMode(e *Editor) {
	tr := locales.For(e.cx)
	if e.locked() {
		s.addModeErr.Set(tr.VarLocked())
		return
	}
	root := e.studioRoot()
	data, ok := readProjectFileBytes(root, flowfile.VariablesFile)
	if !ok {
		s.addModeErr.Set(tr.VarInherited())
		return
	}
	next, err := addModeYAML(data, s.addAxisName.GetUntracked(), s.addModeNames.GetUntracked())
	if err != nil {
		s.addModeErr.Set(err.Error())
		return
	}
	if _, _, err := e.writeAssetAsked(flowfile.VariablesFile, next, false); err != nil {
		s.addModeErr.Set(err.Error())
		return
	}
	s.addAxisName.Set("")
	s.addModeNames.Set("")
	s.addModeErr.Set("")
	s.showAddMode.Set(false)
	s.varPageErr.Set("")
}

func (s *varStudioState) createStarterVariables(e *Editor) {
	if e.locked() {
		s.varPageErr.Set(locales.For(e.cx).VarLocked())
		return
	}
	if _, _, err := e.writeAssetAsked(flowfile.VariablesFile, []byte(starterVariablesYAML), false); err != nil {
		s.varPageErr.Set(err.Error())
		return
	}
	s.varPageErr.Set("")
}

func (s *varStudioState) copyParentVariables(e *Editor) {
	tr := locales.For(e.cx)
	if e.locked() {
		s.varPageErr.Set(tr.VarLocked())
		return
	}
	_, parentData, ok := findInheritedFile(e.studioRoot(), flowfile.VariablesFile)
	if !ok {
		s.varPageErr.Set(tr.LocaleNoParent())
		return
	}
	if _, _, err := e.writeAssetAsked(flowfile.VariablesFile, parentData, false); err != nil {
		s.varPageErr.Set(err.Error())
		return
	}
	s.varPageErr.Set("")
}

func (s *varStudioState) saveLocaleCell(e *Editor, lang, key string) {
	tr := locales.For(e.cx)
	if e.locked() {
		s.editingCellErr.Set(tr.VarLocked())
		return
	}
	root := e.studioRoot()
	rel := localePath(lang)
	data, ok := readProjectFileBytes(root, rel)
	if !ok {
		s.editingCellErr.Set(tr.LocaleCopyLocal())
		return
	}
	next, err := upsertLocaleKeyYAML(data, key, s.editingCellVal.GetUntracked())
	if err != nil {
		s.editingCellErr.Set(err.Error())
		return
	}
	if _, _, err := e.writeAssetAsked(rel, next, false); err != nil {
		s.editingCellErr.Set(err.Error())
		return
	}
	s.editingCell.Set(localeCellKey{})
	s.editingCellVal.Set("")
	s.editingCellErr.Set("")
	s.localePageErr.Set("")
}

func (s *varStudioState) submitAddLocaleKey(e *Editor, localLangs []string) {
	tr := locales.For(e.cx)
	if e.locked() {
		s.addKeyErr.Set(tr.VarLocked())
		return
	}
	key := strings.TrimSpace(s.addKeyName.GetUntracked())
	if key == "" {
		s.addKeyErr.Set(tr.LocaleNeedKey())
		return
	}
	if !flowfile.ValidKey(key) {
		s.addKeyErr.Set(tr.LocaleInvalidKey(key))
		return
	}
	if len(localLangs) == 0 {
		s.addKeyErr.Set(tr.LocaleNoCatalogs())
		return
	}
	picked := s.addKeyTargets.GetUntracked()
	var targets []string
	if len(picked) == 0 {
		targets = slices.Clone(localLangs)
	} else {
		for _, lang := range localLangs {
			if picked[lang] {
				targets = append(targets, lang)
			}
		}
	}
	if len(targets) == 0 {
		s.addKeyErr.Set(tr.LocaleNeedTarget())
		return
	}
	root := e.studioRoot()
	val := s.addKeyValue.GetUntracked()
	// Prepare and validate every target catalog before writing any file.
	staged := make(map[string][]byte, len(targets))
	for _, lang := range targets {
		rel := localePath(lang)
		data, ok := readProjectFileBytes(root, rel)
		if !ok {
			s.addKeyErr.Set(tr.LocaleBadName(rel))
			return
		}
		next, err := upsertLocaleKeyYAML(data, key, val)
		if err != nil {
			s.addKeyErr.Set(err.Error())
			return
		}
		staged[rel] = next
	}
	for _, lang := range targets {
		rel := localePath(lang)
		if _, _, err := e.writeAssetAsked(rel, staged[rel], false); err != nil {
			s.addKeyErr.Set(err.Error())
			return
		}
	}
	s.addKeyName.Set("")
	s.addKeyValue.Set("")
	s.addKeyErr.Set("")
	s.showAddKey.Set(false)
	s.localePageErr.Set("")
}

func (s *varStudioState) submitAddLanguage(e *Editor, rawTag string) {
	tr := locales.For(e.cx)
	if e.locked() {
		s.addLangErr.Set(tr.VarLocked())
		return
	}
	lang, err := normalizeLocaleTag(rawTag)
	if err != nil {
		s.addLangErr.Set(err.Error())
		return
	}
	root := e.studioRoot()
	rel := localePath(lang)
	if _, exists := readProjectFileBytes(root, rel); exists {
		s.addLangErr.Set(tr.LocaleLangExists(lang))
		return
	}
	if _, _, err := e.writeAssetAsked(rel, []byte("{}\n"), false); err != nil {
		s.addLangErr.Set(err.Error())
		return
	}
	s.addLangTag.Set("")
	s.addLangErr.Set("")
	s.showAddLang.Set(false)
	s.localePageErr.Set("")
}

func (s *varStudioState) copyParentLocale(e *Editor, lang string) {
	tr := locales.For(e.cx)
	if e.locked() {
		s.localePageErr.Set(tr.VarLocked())
		return
	}
	rel := localePath(lang)
	_, parentData, ok := findInheritedFile(e.studioRoot(), rel)
	if !ok {
		s.localePageErr.Set(tr.LocaleNoParent())
		return
	}
	if _, _, err := e.writeAssetAsked(rel, parentData, false); err != nil {
		s.localePageErr.Set(err.Error())
		return
	}
	s.localePageErr.Set("")
}

func (s *varStudioState) deleteLocaleKey(e *Editor, localLangs []string, key string) {
	if e.locked() {
		s.localePageErr.Set(locales.For(e.cx).VarLocked())
		return
	}
	root := e.studioRoot()
	staged := map[string][]byte{}
	for _, lang := range localLangs {
		rel := localePath(lang)
		data, ok := readProjectFileBytes(root, rel)
		if !ok {
			continue
		}
		next, changed, err := deleteLocaleKeyYAML(data, key)
		if err != nil {
			s.localePageErr.Set(err.Error())
			return
		}
		if changed {
			staged[rel] = next
		}
	}
	for _, lang := range localLangs {
		rel := localePath(lang)
		if data, ok := staged[rel]; ok {
			if _, _, err := e.writeAssetAsked(rel, data, false); err != nil {
				s.localePageErr.Set(err.Error())
				return
			}
		}
	}
	s.confirmDeleteKey.Set("")
	if s.editingCell.GetUntracked().key == key {
		s.editingCell.Set(localeCellKey{})
	}
	s.localePageErr.Set("")
}

func (e *Editor) studioRoot() string {
	dir := e.folder.GetUntracked()
	if dir == "" {
		return ""
	}
	return projectRoot(dir, e.project.GetUntracked())
}

func readProjectFileBytes(root, rel string) ([]byte, bool) {
	if root == "" {
		return nil, false
	}
	p := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return nil, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	return data, true
}

func findInheritedFile(root, rel string) (string, []byte, bool) {
	if root == "" {
		return "", nil, false
	}
	for up := parentProject(root); up != ""; up = parentProject(up) {
		if data, ok := readProjectFileBytes(up, rel); ok {
			return filepath.Join(up, filepath.FromSlash(rel)), data, true
		}
	}
	return "", nil, false
}

func readLocalLocaleKeys(root, lang string) (flowfile.Messages, bool) {
	data, ok := readProjectFileBytes(root, localePath(lang))
	if !ok {
		return nil, false
	}
	msgs, err := flowfile.ParseLocale(data)
	if err != nil {
		return nil, true
	}
	return msgs, true
}

// --- Pure YAML editing helpers ---

func parseYAMLDoc(data []byte) (*yaml.Node, error) {
	var doc yaml.Node
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}, nil
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}, nil
	}
	if doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("want a YAML mapping at the root")
	}
	return &doc, nil
}

func encodeYAMLDoc(doc *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		_ = enc.Close()
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func yamlScalar(val string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: val}
}

func findMapValue(m *yaml.Node, key string) (*yaml.Node, int) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, -1
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1], i
		}
	}
	return nil, -1
}

func setMapEntry(m *yaml.Node, key string, val *yaml.Node) {
	m.Style = 0
	if _, idx := findMapValue(m, key); idx >= 0 {
		m.Content[idx+1] = val
		return
	}
	m.Content = append(m.Content, yamlScalar(key), val)
}

func deleteMapEntry(m *yaml.Node, key string) bool {
	if _, idx := findMapValue(m, key); idx >= 0 {
		m.Content = append(m.Content[:idx], m.Content[idx+2:]...)
		return true
	}
	return false
}

func ensureSection(root *yaml.Node, name string, before bool) (*yaml.Node, error) {
	if v, _ := findMapValue(root, name); v != nil {
		if v.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("%s must be a YAML mapping", name)
		}
		v.Style = 0
		return v, nil
	}
	section := &yaml.Node{Kind: yaml.MappingNode}
	root.Style = 0
	if before {
		root.Content = append([]*yaml.Node{yamlScalar(name), section}, root.Content...)
	} else {
		root.Content = append(root.Content, yamlScalar(name), section)
	}
	return section, nil
}

func sortMappingNode(m *yaml.Node) {
	if m == nil || m.Kind != yaml.MappingNode || len(m.Content) < 4 {
		return
	}
	type kv struct{ k, v *yaml.Node }
	pairs := make([]kv, 0, len(m.Content)/2)
	for i := 0; i+1 < len(m.Content); i += 2 {
		pairs = append(pairs, kv{m.Content[i], m.Content[i+1]})
	}
	slices.SortStableFunc(pairs, func(a, b kv) int {
		return strings.Compare(a.k.Value, b.k.Value)
	})
	m.Content = m.Content[:0]
	for _, p := range pairs {
		m.Content = append(m.Content, p.k, p.v)
	}
}

func isModeKeyForVars(vars *flowfile.Variables, key string) bool {
	words := strings.Fields(key)
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		if _, ok := vars.AxisOf(w); !ok && !(w == "default" && len(words) == 1) {
			return false
		}
	}
	return true
}

func findVariableNode(varsMap *yaml.Node, vars *flowfile.Variables, prefix, fullName string) (chain []*yaml.Node, key string, val *yaml.Node, ok bool) {
	if varsMap == nil || varsMap.Kind != yaml.MappingNode {
		return nil, "", nil, false
	}
	for i := 0; i+1 < len(varsMap.Content); i += 2 {
		k, v := varsMap.Content[i], varsMap.Content[i+1]
		name := prefix + k.Value
		if v.Kind == yaml.MappingNode && len(v.Content) > 0 && !isModeKeyForVars(vars, v.Content[0].Value) {
			if subChain, subKey, subVal, found := findVariableNode(v, vars, name+"-", fullName); found {
				return append([]*yaml.Node{varsMap}, subChain...), subKey, subVal, true
			}
			continue
		}
		if name == fullName {
			return []*yaml.Node{varsMap}, k.Value, v, true
		}
	}
	return nil, "", nil, false
}

// inspectVariablesYAML identifies variables defined directly in variables.yaml
// and maps shade-generated variable names (such as accent-500) to their source
// variable name (accent).
func inspectVariablesYAML(data []byte, vars *flowfile.Variables) (direct map[string]bool, derivedFrom map[string]string) {
	direct = map[string]bool{}
	derivedFrom = map[string]string{}
	if vars == nil || len(data) == 0 {
		return direct, derivedFrom
	}
	doc, err := parseYAMLDoc(data)
	if err != nil {
		return direct, derivedFrom
	}
	varsMap, _ := findMapValue(doc.Content[0], "variables")
	if varsMap == nil || varsMap.Kind != yaml.MappingNode {
		return direct, derivedFrom
	}
	var walk func(m *yaml.Node, prefix string)
	walk = func(m *yaml.Node, prefix string) {
		for i := 0; i+1 < len(m.Content); i += 2 {
			k, v := m.Content[i], m.Content[i+1]
			name := prefix + k.Value
			if v.Kind == yaml.MappingNode && len(v.Content) > 0 && !isModeKeyForVars(vars, v.Content[0].Value) {
				walk(v, name+"-")
				continue
			}
			direct[name] = true
			if nodeHasShades(v) {
				for _, s := range flowfile.TailwindShades {
					derivedFrom[name+"-"+s] = name
				}
			}
		}
	}
	walk(varsMap, "")
	return direct, derivedFrom
}

func nodeHasShades(n *yaml.Node) bool {
	if n == nil {
		return false
	}
	switch n.Kind {
	case yaml.ScalarNode:
		s := strings.TrimSpace(n.Value)
		return strings.HasPrefix(s, "shades(") && strings.HasSuffix(s, ")")
	case yaml.MappingNode:
		for i := 1; i < len(n.Content); i += 2 {
			if nodeHasShades(n.Content[i]) {
				return true
			}
		}
	}
	return false
}

func flattenVarCases(n *yaml.Node, prefix string) []varCaseEntry {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	var out []varCaseEntry
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := strings.TrimSpace(n.Content[i].Value), n.Content[i+1]
		mode := k
		if prefix != "" {
			if k == "default" {
				mode = prefix
			} else if prefix == "default" {
				mode = k
			} else {
				mode = prefix + " " + k
			}
		}
		if v.Kind == yaml.MappingNode {
			out = append(out, flattenVarCases(v, mode)...)
		} else if v.Kind == yaml.ScalarNode {
			out = append(out, varCaseEntry{Mode: mode, Expr: v.Value})
		}
	}
	return out
}

func loadVariableDef(data []byte, vars *flowfile.Variables, name string) varRawDef {
	direct, derived := inspectVariablesYAML(data, vars)
	if !direct[name] {
		if parent, ok := derived[name]; ok {
			return varRawDef{DerivedFrom: parent}
		}
		return varRawDef{}
	}
	doc, err := parseYAMLDoc(data)
	if err != nil {
		return varRawDef{}
	}
	varsMap, _ := findMapValue(doc.Content[0], "variables")
	_, _, val, ok := findVariableNode(varsMap, vars, "", name)
	if !ok {
		return varRawDef{}
	}
	if val.Kind == yaml.ScalarNode {
		return varRawDef{Found: true, Single: true, Expr: val.Value}
	}
	if val.Kind == yaml.MappingNode {
		return varRawDef{Found: true, Single: false, Cases: flattenVarCases(val, "")}
	}
	return varRawDef{}
}

func buildVariableValueNode(single bool, expr string, cases []varCaseEntry) (*yaml.Node, error) {
	tr := locales.In(locales.Source)
	if single {
		e := strings.TrimSpace(expr)
		if e == "" {
			return nil, errors.New(tr.VarNeedModeExpr())
		}
		return yamlScalar(e), nil
	}
	if len(cases) == 0 {
		return nil, errors.New(tr.VarNeedCases())
	}
	m := &yaml.Node{Kind: yaml.MappingNode}
	seen := map[string]bool{}
	for _, c := range cases {
		mode := strings.Join(strings.Fields(c.Mode), " ")
		val := strings.TrimSpace(c.Expr)
		if mode == "" {
			return nil, errors.New(tr.VarNeedModeKey())
		}
		if val == "" {
			return nil, errors.New(tr.VarNeedModeExpr())
		}
		if seen[mode] {
			return nil, errors.New(tr.VarDupModeKey(mode))
		}
		seen[mode] = true
		m.Content = append(m.Content, yamlScalar(mode), yamlScalar(val))
	}
	return m, nil
}

func validateVariableInDoc(vars *flowfile.Variables, name string) error {
	tr := locales.In(locales.Source)
	if vars == nil || !vars.Has(name) {
		return nil
	}
	base := core.DefaultTheme()
	sets := vars.ModeSets()
	var (
		hasKind bool
		kind    flowfile.ValueKind
	)
	for _, set := range sets {
		dark := len(set) > 0 && set[0] == "dark"
		r := vars.Resolve(set, themeColors(base, dark))
		if msg, bad := r.Problems[name]; bad {
			return fmt.Errorf("--%s: %s", name, msg)
		}
		val, ok := r.Values[name]
		if !ok {
			continue
		}
		if hasKind && val.Kind != kind {
			return errors.New(tr.VarMixedKinds(name))
		}
		hasKind, kind = true, val.Kind
	}
	return nil
}

// addVariableYAML inserts a brand new variable into variables.yaml, rejecting
// duplicate names, invalid syntax, and expressions that do not resolve.
func addVariableYAML(data []byte, name, group string, single bool, expr string, cases []varCaseEntry) ([]byte, error) {
	tr := locales.In(locales.Source)
	name = strings.TrimSpace(name)
	group = strings.Trim(strings.TrimSpace(group), "-")
	if name == "" {
		return nil, errors.New(tr.VarNeedName())
	}
	leaf := name
	fullName := name
	if group != "" {
		if strings.HasPrefix(name, group+"-") {
			leaf = strings.TrimPrefix(name, group+"-")
		}
		if leaf == "" {
			return nil, errors.New(tr.VarNeedName())
		}
		fullName = group + "-" + leaf
	}
	existing, err := flowfile.ParseVariables(data)
	if err != nil {
		return nil, err
	}
	if existing.Has(fullName) {
		return nil, errors.New(tr.VarDuplicateName(fullName))
	}
	return upsertVariableYAML(data, fullName, group, single, expr, cases)
}

// upsertVariableYAML updates an existing variable in place or inserts a new one
// under group (when given), validates via flowfile.ParseVariables, and checks
// that the target variable resolves cleanly across all mode sets.
func upsertVariableYAML(data []byte, fullName, group string, single bool, expr string, cases []varCaseEntry) ([]byte, error) {
	tr := locales.In(locales.Source)
	fullName = strings.TrimSpace(fullName)
	group = strings.Trim(strings.TrimSpace(group), "-")
	if fullName == "" {
		return nil, errors.New(tr.VarNeedName())
	}
	existing, err := flowfile.ParseVariables(data)
	if err != nil {
		return nil, err
	}
	doc, err := parseYAMLDoc(data)
	if err != nil {
		return nil, err
	}
	varsMap, err := ensureSection(doc.Content[0], "variables", false)
	if err != nil {
		return nil, err
	}
	valNode, err := buildVariableValueNode(single, expr, cases)
	if err != nil {
		return nil, err
	}
	if chain, key, _, ok := findVariableNode(varsMap, existing, "", fullName); ok {
		parent := chain[len(chain)-1]
		setMapEntry(parent, key, valNode)
	} else if group != "" {
		parts := strings.Split(group, "-")
		cur := varsMap
		leaf := strings.TrimPrefix(fullName, group+"-")
		for _, part := range parts {
			if part == "" {
				continue
			}
			v, _ := findMapValue(cur, part)
			if v == nil {
				v = &yaml.Node{Kind: yaml.MappingNode}
				setMapEntry(cur, part, v)
			} else if v.Kind != yaml.MappingNode || (len(v.Content) > 0 && isModeKeyForVars(existing, v.Content[0].Value)) {
				return nil, errors.New(tr.VarDuplicateName(part))
			}
			v.Style = 0
			cur = v
		}
		setMapEntry(cur, leaf, valNode)
	} else {
		setMapEntry(varsMap, fullName, valNode)
	}
	out, err := encodeYAMLDoc(doc)
	if err != nil {
		return nil, err
	}
	parsed, err := flowfile.ParseVariables(out)
	if err != nil {
		return nil, err
	}
	if err := validateVariableInDoc(parsed, fullName); err != nil {
		return nil, err
	}
	return out, nil
}

// deleteVariableYAML removes a directly defined variable from variables.yaml,
// pruning empty group mappings left behind, and validates via ParseVariables.
func deleteVariableYAML(data []byte, fullName string) ([]byte, error) {
	tr := locales.In(locales.Source)
	fullName = strings.TrimSpace(fullName)
	existing, err := flowfile.ParseVariables(data)
	if err != nil {
		return nil, err
	}
	_, derived := inspectVariablesYAML(data, existing)
	if parent, ok := derived[fullName]; ok {
		return nil, errors.New(tr.VarDerivedDelete(fullName, parent))
	}
	doc, err := parseYAMLDoc(data)
	if err != nil {
		return nil, err
	}
	varsMap, _ := findMapValue(doc.Content[0], "variables")
	chain, key, _, ok := findVariableNode(varsMap, existing, "", fullName)
	if !ok {
		return nil, errors.New(tr.VarNotFound(fullName))
	}
	deleteMapEntry(chain[len(chain)-1], key)
	// Remove empty parent group mappings, stopping at the top-level variables section.
	for i := len(chain) - 1; i >= 1; i-- {
		child := chain[i]
		if len(child.Content) > 0 {
			break
		}
		parent := chain[i-1]
		for j := 0; j+1 < len(parent.Content); j += 2 {
			if parent.Content[j+1] == child {
				parent.Content = append(parent.Content[:j], parent.Content[j+2:]...)
				break
			}
		}
	}
	out, err := encodeYAMLDoc(doc)
	if err != nil {
		return nil, err
	}
	if _, err := flowfile.ParseVariables(out); err != nil {
		return nil, err
	}
	return out, nil
}

// addModeYAML creates a mode axis or appends one or more comma/space-separated
// modes to an existing axis, validating the result with flowfile.ParseVariables.
func addModeYAML(data []byte, axis, modesRaw string) ([]byte, error) {
	tr := locales.In(locales.Source)
	axis = strings.TrimSpace(axis)
	modes := strings.FieldsFunc(modesRaw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	if axis == "" || len(modes) == 0 {
		return nil, errors.New(tr.VarNeedAxisModes())
	}
	doc, err := parseYAMLDoc(data)
	if err != nil {
		return nil, err
	}
	modesMap, err := ensureSection(doc.Content[0], "modes", true)
	if err != nil {
		return nil, err
	}
	if seq, _ := findMapValue(modesMap, axis); seq != nil {
		if seq.Kind != yaml.SequenceNode {
			return nil, errors.New(tr.VarNeedModeAxis(axis))
		}
		for _, m := range modes {
			seq.Content = append(seq.Content, yamlScalar(m))
		}
	} else {
		seq := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
		for _, m := range modes {
			seq.Content = append(seq.Content, yamlScalar(m))
		}
		setMapEntry(modesMap, axis, seq)
	}
	out, err := encodeYAMLDoc(doc)
	if err != nil {
		return nil, err
	}
	if _, err := flowfile.ParseVariables(out); err != nil {
		return nil, err
	}
	return out, nil
}

func normalizeLocaleTag(raw string) (string, error) {
	tr := locales.In(locales.Source)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New(tr.LocaleNeedLang())
	}
	t, err := language.Parse(raw)
	if err != nil || t.IsRoot() {
		return "", errors.New(tr.LocaleInvalidLang(raw))
	}
	canon := t.String()
	if _, ok := flowfile.LocaleLanguage(localePath(canon)); !ok {
		return "", errors.New(tr.LocaleInvalidLang(raw))
	}
	return canon, nil
}

// upsertLocaleKeyYAML writes key=value into a locale catalog YAML document,
// preserving existing message metadata maps and sorting keys canonically.
func upsertLocaleKeyYAML(data []byte, key, value string) ([]byte, error) {
	tr := locales.In(locales.Source)
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, errors.New(tr.LocaleNeedKey())
	}
	if !flowfile.ValidKey(key) {
		return nil, errors.New(tr.LocaleInvalidKey(key))
	}
	doc, err := parseYAMLDoc(data)
	if err != nil {
		return nil, err
	}
	root := doc.Content[0]
	root.Style = 0
	if existing, _ := findMapValue(root, key); existing != nil && existing.Kind == yaml.MappingNode {
		setMapEntry(existing, "message", yamlScalar(value))
	} else {
		setMapEntry(root, key, yamlScalar(value))
	}
	sortMappingNode(root)
	out, err := encodeYAMLDoc(doc)
	if err != nil {
		return nil, err
	}
	if _, err := flowfile.ParseLocale(out); err != nil {
		return nil, err
	}
	return out, nil
}

// deleteLocaleKeyYAML removes key from a locale catalog YAML document, keeping
// remaining keys sorted canonically. changed is false when key was absent.
func deleteLocaleKeyYAML(data []byte, key string) ([]byte, bool, error) {
	key = strings.TrimSpace(key)
	doc, err := parseYAMLDoc(data)
	if err != nil {
		return nil, false, err
	}
	root := doc.Content[0]
	if !deleteMapEntry(root, key) {
		return data, false, nil
	}
	sortMappingNode(root)
	out, err := encodeYAMLDoc(doc)
	if err != nil {
		return nil, false, err
	}
	if _, err := flowfile.ParseLocale(out); err != nil {
		return nil, false, err
	}
	return out, true, nil
}

func mergeCatalogKeys(pics assets, langs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, lang := range langs {
		for k := range pics.messages(lang) {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	slices.Sort(out)
	return out
}

func sanitizeModeTestID(mode string) string {
	return strings.ReplaceAll(strings.TrimSpace(mode), " ", "-")
}

// --- Variables tab UI helpers ---

func variablesToolbar(cx *core.Scope, e *Editor, state *varStudioState, vars *flowfile.Variables, writable bool) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	var axisTabs []core.Node
	if vars != nil {
		for _, ax := range vars.Axes {
			var options []ui.Option[string]
			for _, m := range ax.Modes {
				options = append(options, ui.Option[string]{Value: m, Label: m})
			}
			axisTabs = append(axisTabs, core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{
				core.Text{Content: ax.Name, Style: ui.TypeLabel, StyleFunc: ui.Colored(colors.Muted)},
				ui.Tabs[string]{Variant: ui.TabsSegmented, Options: options, Label: ax.Name, TestID: "variables-axis-" + ax.Name,
					Value: func() string {
						if m, ok := state.picked.Get()[ax.Name]; ok && slices.Contains(ax.Modes, m) {
							return m
						}
						return ax.Modes[0]
					},
					OnChange: func(m string) {
						next := maps.Clone(state.picked.GetUntracked())
						if next == nil {
							next = map[string]string{}
						}
						next[ax.Name] = m
						state.picked.Set(next)
					}},
			}})
		}
	}
	actions := core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, FlexShrink: core.NoShrink}, Children: []core.Node{
		ui.Button{Text: tr.AddMode(), Icon: lucide.SlidersHorizontal, Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
			Disabled: func() bool { return !writable || e.Working() },
			TestID:   "variables-mode-add-toggle",
			OnPress: func() {
				state.addModeErr.Set("")
				state.showAddMode.Set(!state.showAddMode.GetUntracked())
				if state.showAddMode.GetUntracked() {
					state.showAddVar.Set(false)
				}
			}},
		ui.Button{Text: tr.AddVariable(), Icon: lucide.Plus, Variant: ui.ButtonPrimary, Size: ui.SizeSmall,
			Disabled: func() bool { return !writable || e.Working() },
			TestID:   "variables-add-toggle",
			OnPress: func() {
				state.addVarErr.Set("")
				state.showAddVar.Set(!state.showAddVar.GetUntracked())
				if state.showAddVar.GetUntracked() {
					state.showAddMode.Set(false)
				}
			}},
	}}
	return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 16},
		Children: []core.Node{
			core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 20, AlignItems: core.AlignCenter, FlexShrink: core.Shrink(1)}, Children: axisTabs},
			actions,
		}}
}

func variablesInheritedBanner(cx *core.Scope, e *Editor, state *varStudioState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	return core.View{TestID: "variables-inherited",
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween,
			Gap: 12, Padding: core.Symmetric(10, 14), CornerRadius: 8, BorderWidth: 1},
		StyleFunc: func() core.Style {
			return core.Style{Background: ui.Mix(colors.Background(), colors.Warn(), 0.08), BorderColor: ui.Mix(colors.Background(), colors.Warn(), 0.35)}
		},
		Children: []core.Node{
			core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, FlexShrink: core.Shrink(1)}, Children: []core.Node{
				ui.Icon(lucide.TriangleAlert, 14, colors.Warn),
				core.Text{Content: tr.VarInherited(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Text)},
			}},
			ui.Button{Text: tr.VarCopyLocal(), Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
				Disabled: e.Working, TestID: "variables-copy-local",
				OnPress: func() { state.copyParentVariables(e) }},
		}}
}

func variableAddForm(cx *core.Scope, e *Editor, state *varStudioState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	return core.View{TestID: "variables-add-form",
		Style:     core.Style{Padding: core.All(14), CornerRadius: 8, BorderWidth: 1, Gap: 10},
		StyleFunc: func() core.Style { return core.Style{Background: colors.Surface(), BorderColor: colors.Border()} },
		Children: []core.Node{
			core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 12}, Children: []core.Node{
				ui.Text(tr.AddVariable(), 13, ui.Semibold, colors.Text),
				ui.Tabs[bool]{Variant: ui.TabsSegmented, Size: ui.SizeSmall, Label: tr.VarValue(), TestID: "variables-add-kind",
					Options: []ui.Option[bool]{
						{Value: false, Label: tr.VarSingleMode()},
						{Value: true, Label: tr.VarSplitMode()},
					},
					Value:    state.addVarSplit.Get,
					OnChange: state.addVarSplit.Set},
			}},
			core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 10}, Children: []core.Node{
				labeledInput(cx, tr.VarName(), ui.Input{
					Value: state.addVarName.Get, OnChange: state.addVarName.Set,
					Label: tr.VarName(), Placeholder: tr.VarNameHint(),
					Disabled: e.Working, TestID: "variables-add-name",
					Style: core.Style{Width: core.Pt(180)},
				}),
				labeledInput(cx, tr.VarGroup(), ui.Input{
					Value: state.addVarGroup.Get, OnChange: state.addVarGroup.Set,
					Label: tr.VarGroup(), Placeholder: tr.VarGroupHint(),
					Disabled: e.Working, TestID: "variables-add-group",
					Style: core.Style{Width: core.Pt(180)},
				}),
			}},
			core.Show{When: state.addVarSplit.Get,
				Then: func(cx *core.Scope) core.Node {
					return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 10}, Children: []core.Node{
						labeledInput(cx, tr.ThemeLight(), ui.Input{
							Value: state.addVarLight.Get, OnChange: state.addVarLight.Set,
							Label: tr.ThemeLight(), Placeholder: tr.VarValueHint(),
							Disabled: e.Working, TestID: "variables-add-light",
							OnSubmit: func(string) { state.submitAddVar(e) },
							Style:    core.Style{Width: core.Pt(240)},
						}),
						labeledInput(cx, tr.ThemeDark(), ui.Input{
							Value: state.addVarDark.Get, OnChange: state.addVarDark.Set,
							Label: tr.ThemeDark(), Placeholder: tr.VarValueHint(),
							Disabled: e.Working, TestID: "variables-add-dark",
							OnSubmit: func(string) { state.submitAddVar(e) },
							Style:    core.Style{Width: core.Pt(240)},
						}),
					}}
				},
				Else: func(cx *core.Scope) core.Node {
					return labeledInput(cx, tr.VarValue(), ui.Input{
						Value: state.addVarExpr.Get, OnChange: state.addVarExpr.Set,
						Label: tr.VarValue(), Placeholder: tr.VarValueHint(),
						Disabled: e.Working, TestID: "variables-add-expr",
						OnSubmit: func(string) { state.submitAddVar(e) },
						Style:    core.Style{Width: core.Pt(320)},
					})
				}},
			inlineErrorNode(cx, state.addVarErr, "variables-add-error"),
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
				ui.Button{Text: tr.Save(), Variant: ui.ButtonPrimary, Size: ui.SizeSmall,
					Disabled: e.Working, TestID: "variables-add-save",
					OnPress: func() { state.submitAddVar(e) }},
				ui.Button{Text: tr.Cancel(), Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
					TestID: "variables-add-cancel",
					OnPress: func() {
						state.showAddVar.Set(false)
						state.addVarErr.Set("")
					}},
			}},
		}}
}

func variableAddModeForm(cx *core.Scope, e *Editor, state *varStudioState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	return core.View{TestID: "variables-mode-form",
		Style:     core.Style{Padding: core.All(14), CornerRadius: 8, BorderWidth: 1, Gap: 10},
		StyleFunc: func() core.Style { return core.Style{Background: colors.Surface(), BorderColor: colors.Border()} },
		Children: []core.Node{
			ui.Text(tr.AddMode(), 13, ui.Semibold, colors.Text),
			core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 10}, Children: []core.Node{
				labeledInput(cx, tr.VarAxis(), ui.Input{
					Value: state.addAxisName.Get, OnChange: state.addAxisName.Set,
					Label: tr.VarAxis(), Placeholder: tr.VarAxisHint(),
					Disabled: e.Working, TestID: "variables-mode-axis-input",
					Style: core.Style{Width: core.Pt(180)},
				}),
				labeledInput(cx, tr.VarModes(), ui.Input{
					Value: state.addModeNames.Get, OnChange: state.addModeNames.Set,
					Label: tr.VarModes(), Placeholder: tr.VarModesHint(),
					Disabled: e.Working, TestID: "variables-mode-names-input",
					OnSubmit: func(string) { state.submitAddMode(e) },
					Style:    core.Style{Width: core.Pt(280)},
				}),
			}},
			inlineErrorNode(cx, state.addModeErr, "variables-mode-error"),
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
				ui.Button{Text: tr.Save(), Variant: ui.ButtonPrimary, Size: ui.SizeSmall,
					Disabled: e.Working, TestID: "variables-mode-save",
					OnPress: func() { state.submitAddMode(e) }},
				ui.Button{Text: tr.Cancel(), Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
					TestID: "variables-mode-cancel",
					OnPress: func() {
						state.showAddMode.Set(false)
						state.addModeErr.Set("")
					}},
			}},
		}}
}

func variableInlineEditor(cx *core.Scope, e *Editor, state *varStudioState, name string) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	return core.View{TestID: "variable-editor-" + name,
		Style: core.Style{Padding: core.All(12), CornerRadius: 8, BorderWidth: 1, Gap: 10, Margin: core.Edges{Top: 2, Bottom: 8}},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Surface(), BorderColor: colors.Border()}
		},
		Children: []core.Node{
			core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 12}, Children: []core.Node{
				core.Text{Content: "--" + name, Style: ui.TypeCode, StyleFunc: ui.Colored(colors.Text)},
				ui.Button{Size: ui.SizeSmall, Variant: ui.ButtonGhost, TestID: "variable-edit-toggle-mode",
					Disabled: e.Working,
					TextFunc: func() string {
						if state.editSingle.Get() {
							return tr.VarSplitMode()
						}
						return tr.VarSingleMode()
					},
					OnPress: func() {
						state.varEditErr.Set("")
						if state.editSingle.GetUntracked() {
							cur := strings.TrimSpace(state.editExpr.GetUntracked())
							state.editCases.Set([]varCaseEntry{{Mode: "light", Expr: cur}, {Mode: "dark", Expr: cur}})
							state.editSingle.Set(false)
							state.editCasesVer.Set(state.editCasesVer.GetUntracked() + 1)
						} else {
							cases := state.editCases.GetUntracked()
							if len(cases) > 0 {
								state.editExpr.Set(cases[0].Expr)
							}
							state.editSingle.Set(true)
						}
					}},
			}},
			core.Show{When: state.editSingle.Get,
				Then: func(cx *core.Scope) core.Node {
					return ui.Input{
						Value: state.editExpr.Get, OnChange: state.editExpr.Set,
						Label: name, Placeholder: tr.VarValueHint(),
						Disabled: e.Working, TestID: "variable-edit-expr",
						OnSubmit: func(string) { state.saveVarEdit(e, name) },
						Style:    core.Style{FontFamily: ui.Mono, MaxWidth: core.Pt(520)},
					}
				},
				Else: func(cx *core.Scope) core.Node {
					// Key rows off editCasesVer so typing in inputs does not remount or drop focus.
					rows := core.Dynamic(func(cx *core.Scope) core.Node {
						state.editCasesVer.Get()
						cases := state.editCases.GetUntracked()
						seen := map[string]int{}
						var kids []core.Node
						for i, c := range cases {
							idx := i
							keyID := sanitizeModeTestID(c.Mode)
							seen[keyID]++
							if keyID == "" || seen[keyID] > 1 {
								keyID = fmt.Sprintf("%d", idx)
							}
							kids = append(kids, core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{
								ui.Input{
									Value: func() string {
										list := state.editCases.Get()
										if idx < len(list) {
											return list[idx].Mode
										}
										return ""
									},
									OnChange: func(v string) {
										list := slices.Clone(state.editCases.GetUntracked())
										if idx < len(list) {
											list[idx].Mode = v
											state.editCases.Set(list)
										}
									},
									Label: tr.VarModes(), Placeholder: tr.VarModeKeyHint(),
									Disabled: e.Working, TestID: "variable-edit-mode-" + keyID,
									Style: core.Style{Width: core.Pt(140), FontFamily: ui.Mono},
								},
								ui.Input{
									Value: func() string {
										list := state.editCases.Get()
										if idx < len(list) {
											return list[idx].Expr
										}
										return ""
									},
									OnChange: func(v string) {
										list := slices.Clone(state.editCases.GetUntracked())
										if idx < len(list) {
											list[idx].Expr = v
											state.editCases.Set(list)
										}
									},
									Label: tr.LocaleModeFmt(c.Mode), Placeholder: tr.VarValueHint(),
									Disabled: e.Working, TestID: "variable-edit-value-" + keyID,
									OnSubmit: func(string) { state.saveVarEdit(e, name) },
									Style:    core.Style{FlexGrow: 1, MaxWidth: core.Pt(380), FontFamily: ui.Mono},
								},
								ui.IconButton{Icon: lucide.X, Label: tr.VarRemoveMode(), Size: 24, Tint: colors.Muted,
									Disabled: e.Working, TestID: "variable-edit-remove-" + keyID,
									OnPress: func() {
										list := slices.Clone(state.editCases.GetUntracked())
										if idx < len(list) {
											list = slices.Delete(list, idx, idx+1)
											state.editCases.Set(list)
											state.editCasesVer.Set(state.editCasesVer.GetUntracked() + 1)
										}
									}},
							}})
						}
						return core.View{Style: core.Style{Gap: 6}, Children: kids}
					})
					addCase := core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{
						ui.Input{
							Value: state.newCaseMode.Get, OnChange: state.newCaseMode.Set,
							Label: tr.VarModeKeyHint(), Placeholder: tr.VarModeKeyHint(),
							Disabled: e.Working, TestID: "variable-edit-new-mode",
							Style: core.Style{Width: core.Pt(140), FontFamily: ui.Mono},
						},
						ui.Input{
							Value: state.newCaseExpr.Get, OnChange: state.newCaseExpr.Set,
							Label: tr.VarValue(), Placeholder: tr.VarValueHint(),
							Disabled: e.Working, TestID: "variable-edit-new-expr",
							Style: core.Style{FlexGrow: 1, MaxWidth: core.Pt(380), FontFamily: ui.Mono},
						},
						ui.Button{Text: tr.VarAddModeValue(), Icon: lucide.Plus, Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
							Disabled: e.Working, TestID: "variable-edit-add-case",
							OnPress: func() {
								m := strings.TrimSpace(state.newCaseMode.GetUntracked())
								expr := strings.TrimSpace(state.newCaseExpr.GetUntracked())
								if m == "" {
									state.varEditErr.Set(tr.VarNeedModeKey())
									return
								}
								if expr == "" {
									state.varEditErr.Set(tr.VarNeedModeExpr())
									return
								}
								list := append(slices.Clone(state.editCases.GetUntracked()), varCaseEntry{Mode: m, Expr: expr})
								state.editCases.Set(list)
								state.editCasesVer.Set(state.editCasesVer.GetUntracked() + 1)
								state.newCaseMode.Set("")
								state.newCaseExpr.Set("")
								state.varEditErr.Set("")
							}},
					}}
					return core.View{Style: core.Style{Gap: 8}, Children: []core.Node{rows, addCase}}
				}},
			inlineErrorNode(cx, state.varEditErr, "variable-edit-error"),
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
				ui.Button{Text: tr.Save(), Variant: ui.ButtonPrimary, Size: ui.SizeSmall,
					Disabled: e.Working, TestID: "variable-edit-save",
					OnPress: func() { state.saveVarEdit(e, name) }},
				ui.Button{Text: tr.Cancel(), Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
					TestID: "variable-edit-cancel",
					OnPress: func() {
						state.editingVar.Set("")
						state.varEditErr.Set("")
					}},
			}},
		}}
}

// --- Locales tab UI ---

const (
	localeKeyWidth    = 200
	localeColMinWidth = 200
	localeActionsW    = 68
)

type localeSnapshot struct {
	root string
	pics assets
	sig  string
}

func localeSnapshotOf(e *Editor) localeSnapshot {
	root := e.root.Get()
	if root == "" {
		root = e.studioRoot()
	}
	all := e.assets.Get()
	sub := assets{}
	var b strings.Builder
	b.WriteString(root)
	b.WriteByte(0)
	keys := slices.Sorted(maps.Keys(all))
	for _, k := range keys {
		if !flowfile.IsLocale(k) {
			continue
		}
		a := all[k]
		sub[k] = a
		fmt.Fprintf(&b, "%s:%d:%d:%s|", k, a.stamp.size, a.stamp.mod.UnixNano(), a.err)
		for _, ls := range a.lent {
			fmt.Fprintf(&b, "%d:%d,", ls.size, ls.mod.UnixNano())
		}
		b.WriteByte(';')
	}
	return localeSnapshot{root: root, pics: sub, sig: b.String()}
}

func localesTabPane(cx *core.Scope, e *Editor, state *varStudioState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	snap := core.NewMemoFunc(cx, func() localeSnapshot { return localeSnapshotOf(e) },
		func(a, b localeSnapshot) bool { return a.sig == b.sig })

	body := core.Dynamic(func(cx *core.Scope) core.Node {
		sn := snap.Get()
		langs := sn.pics.languages()
		problems := localeProblems(sn.pics)
		localExist := map[string]bool{}
		localMsgs := map[string]flowfile.Messages{}
		var localLangs []string
		for _, lang := range langs {
			msgs, exists := readLocalLocaleKeys(sn.root, lang)
			localExist[lang] = exists
			if exists {
				localMsgs[lang] = msgs
				localLangs = append(localLangs, lang)
			}
		}

		toolbar := core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 12},
			Children: []core.Node{
				core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12, FlexShrink: core.Shrink(1)}, Children: []core.Node{
					ui.Input{
						Value: state.localeSearch.Get, OnChange: state.localeSearch.Set,
						Label: tr.LocaleSearch(), Placeholder: tr.LocaleSearch(),
						TestID: "locales-search",
						Style:  core.Style{Width: core.Pt(240)},
					},
					ui.Checkbox{
						Checked: state.localeMissingOnly.Get, OnChange: state.localeMissingOnly.Set,
						Text: tr.LocaleMissingOnly(), TestID: "locales-missing-only",
					},
				}},
				core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, FlexShrink: core.NoShrink}, Children: []core.Node{
					ui.Button{Text: tr.LocaleAddLanguage(), Icon: lucide.Globe, Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
						Disabled: e.Working, TestID: "locales-add-lang-toggle",
						OnPress: func() {
							state.addLangErr.Set("")
							state.showAddLang.Set(!state.showAddLang.GetUntracked())
							if state.showAddLang.GetUntracked() {
								state.showAddKey.Set(false)
							}
						}},
					ui.Button{Text: tr.LocaleAddKey(), Icon: lucide.Plus, Variant: ui.ButtonPrimary, Size: ui.SizeSmall,
						Disabled: func() bool { return len(localLangs) == 0 || e.Working() },
						TestID:   "locales-add-key-toggle",
						OnPress: func() {
							state.addKeyErr.Set("")
							state.showAddKey.Set(!state.showAddKey.GetUntracked())
							if state.showAddKey.GetUntracked() {
								state.showAddLang.Set(false)
							}
						}},
				}},
			}}

		kids := []core.Node{toolbar}
		for _, p := range problems {
			kids = append(kids, core.View{TestID: "locales-problem",
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, Padding: core.Symmetric(8, 12), CornerRadius: 8, BorderWidth: 1},
				StyleFunc: func() core.Style {
					return core.Style{Background: ui.Mix(colors.Background(), colors.Danger(), 0.08), BorderColor: ui.Mix(colors.Background(), colors.Danger(), 0.35)}
				},
				Children: []core.Node{
					ui.Icon(lucide.TriangleAlert, 14, colors.Danger),
					core.Text{Content: p, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Danger)},
				}})
		}
		kids = append(kids,
			inlineErrorNode(cx, state.localePageErr, "locales-error"),
			core.Show{When: state.showAddLang.Get, Then: func(cx *core.Scope) core.Node {
				return localeAddLangForm(cx, e, state)
			}},
			core.Show{When: state.showAddKey.Get, Then: func(cx *core.Scope) core.Node {
				return localeAddKeyForm(cx, e, state, localLangs)
			}},
		)

		if len(langs) == 0 {
			kids = append(kids, core.View{TestID: "locales-empty",
				Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Padding: core.All(40), Gap: 12},
				Children: []core.Node{
					ui.Icon(lucide.Languages, 28, colors.Muted),
					core.Text{Content: tr.LocaleEmpty(), Style: core.Style{FontSize: 13, LineHeight: 19, TextAlign: core.TextAlignCenter, MaxWidth: core.Pt(360)},
						StyleFunc: ui.Colored(colors.Muted)},
					ui.Button{Text: tr.LocaleCreateEn(), Icon: lucide.Plus, Variant: ui.ButtonPrimary,
						Disabled: e.Working, TestID: "locales-create-en",
						OnPress: func() { state.submitAddLanguage(e, localeSource) }},
				}})
			return ui.ScrollView{TestID: "locales", Style: ui.FillRest,
				ContentStyle: core.Style{Padding: core.Symmetric(24, 32), Gap: 16, MaxWidth: core.Pt(1200)},
				Children:     kids}
		}

		allKeys := mergeCatalogKeys(sn.pics, langs)
		table := core.Dynamic(func(cx *core.Scope) core.Node {
			q := strings.ToLower(strings.TrimSpace(state.localeSearch.Get()))
			missingOnly := state.localeMissingOnly.Get()
			var filtered []string
			for _, key := range allKeys {
				if missingOnly {
					hasMissing := false
					for _, lang := range langs {
						val, ok := sn.pics.messages(lang)[key]
						if !ok || val == "" {
							hasMissing = true
							break
						}
					}
					if !hasMissing {
						continue
					}
				}
				if q != "" {
					matched := strings.Contains(strings.ToLower(key), q)
					if !matched {
						for _, lang := range langs {
							if strings.Contains(strings.ToLower(sn.pics.messages(lang)[key]), q) {
								matched = true
								break
							}
						}
					}
					if !matched {
						continue
					}
				}
				filtered = append(filtered, key)
			}
			return localesTable(cx, e, state, sn.pics, langs, localLangs, localExist, localMsgs, filtered)
		})
		kids = append(kids, table)

		return ui.ScrollView{TestID: "locales", Style: ui.FillRest,
			ContentStyle: core.Style{Padding: core.Symmetric(24, 32), Gap: 16, MaxWidth: core.Pt(1200)},
			Children:     kids}
	})
	return body
}

func localeAddLangForm(cx *core.Scope, e *Editor, state *varStudioState) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	return core.View{TestID: "locales-add-lang-form",
		Style:     core.Style{Padding: core.All(14), CornerRadius: 8, BorderWidth: 1, Gap: 10},
		StyleFunc: func() core.Style { return core.Style{Background: colors.Surface(), BorderColor: colors.Border()} },
		Children: []core.Node{
			ui.Text(tr.LocaleAddLanguage(), 13, ui.Semibold, colors.Text),
			labeledInput(cx, tr.LocaleLangTag(), ui.Input{
				Value: state.addLangTag.Get, OnChange: state.addLangTag.Set,
				Label: tr.LocaleLangTag(), Placeholder: tr.LocaleLangHint(),
				Disabled: e.Working, TestID: "locale-add-lang-input",
				OnSubmit: func(string) { state.submitAddLanguage(e, state.addLangTag.GetUntracked()) },
				Style:    core.Style{Width: core.Pt(240), FontFamily: ui.Mono},
			}),
			inlineErrorNode(cx, state.addLangErr, "locale-add-lang-error"),
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
				ui.Button{Text: tr.LocaleCreate(), Variant: ui.ButtonPrimary, Size: ui.SizeSmall,
					Disabled: e.Working, TestID: "locale-add-lang-save",
					OnPress: func() { state.submitAddLanguage(e, state.addLangTag.GetUntracked()) }},
				ui.Button{Text: tr.Cancel(), Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
					TestID: "locale-add-lang-cancel",
					OnPress: func() {
						state.showAddLang.Set(false)
						state.addLangErr.Set("")
					}},
			}},
		}}
}

func localeAddKeyForm(cx *core.Scope, e *Editor, state *varStudioState, localLangs []string) core.Node {
	tr := locales.For(cx)
	colors := ui.ColorsOf(cx)
	var checks []core.Node
	if len(localLangs) > 1 {
		checks = append(checks, ui.Button{Text: tr.LocaleAllTargets(), Variant: ui.ButtonGhost, Size: ui.SizeSmall,
			TestID: "locale-add-target-all",
			OnPress: func() {
				state.addKeyTargets.Set(nil)
			}})
	}
	for _, lang := range localLangs {
		l := lang
		checks = append(checks, ui.Checkbox{
			Text:   l,
			TestID: "locale-add-target-" + l,
			Checked: func() bool {
				t := state.addKeyTargets.Get()
				if len(t) == 0 {
					return true
				}
				return t[l]
			},
			OnChange: func(checked bool) {
				cur := state.addKeyTargets.GetUntracked()
				next := map[string]bool{}
				if len(cur) == 0 {
					for _, x := range localLangs {
						next[x] = true
					}
				} else {
					maps.Copy(next, cur)
				}
				if checked {
					next[l] = true
				} else {
					delete(next, l)
				}
				if len(next) == 0 {
					// Keep explicit empty selection distinct from nil ("all") by storing a false marker.
					next[l] = false
				}
				state.addKeyTargets.Set(next)
			},
		})
	}
	return core.View{TestID: "locales-add-key-form",
		Style:     core.Style{Padding: core.All(14), CornerRadius: 8, BorderWidth: 1, Gap: 10},
		StyleFunc: func() core.Style { return core.Style{Background: colors.Surface(), BorderColor: colors.Border()} },
		Children: []core.Node{
			ui.Text(tr.LocaleAddKey(), 13, ui.Semibold, colors.Text),
			core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 10}, Children: []core.Node{
				labeledInput(cx, tr.LocaleKey(), ui.Input{
					Value: state.addKeyName.Get, OnChange: state.addKeyName.Set,
					Label: tr.LocaleKey(), Placeholder: tr.LocaleKeyHint(),
					Disabled: e.Working, TestID: "locale-add-key-input",
					Style: core.Style{Width: core.Pt(200), FontFamily: ui.Mono},
				}),
				labeledInput(cx, tr.LocaleValue(), ui.Input{
					Value: state.addKeyValue.Get, OnChange: state.addKeyValue.Set,
					Label: tr.LocaleValue(), Placeholder: tr.LocaleValueHint(),
					Disabled: e.Working, TestID: "locale-add-value-input",
					OnSubmit: func(string) { state.submitAddLocaleKey(e, localLangs) },
					Style:    core.Style{Width: core.Pt(300)},
				}),
			}},
			core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 12},
				Children: append([]core.Node{core.Text{Content: tr.LocaleTargets(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)}}, checks...)},
			inlineErrorNode(cx, state.addKeyErr, "locale-add-key-error"),
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
				ui.Button{Text: tr.Save(), Variant: ui.ButtonPrimary, Size: ui.SizeSmall,
					Disabled: e.Working, TestID: "locale-add-key-save",
					OnPress: func() { state.submitAddLocaleKey(e, localLangs) }},
				ui.Button{Text: tr.Cancel(), Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
					TestID: "locale-add-key-cancel",
					OnPress: func() {
						state.showAddKey.Set(false)
						state.addKeyErr.Set("")
					}},
			}},
		}}
}

func localesTable(cx *core.Scope, e *Editor, state *varStudioState, pics assets, langs, localLangs []string, localExist map[string]bool, localMsgs map[string]flowfile.Messages, keys []string) core.Node {
	colors := ui.ColorsOf(cx)
	tr := locales.For(cx)
	line := func() core.Style {
		return core.Style{Borders: core.Edges{Bottom: 1}, BorderColors: core.EdgeColors{Bottom: colors.Line()}}
	}
	colStyle := core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(localeColMinWidth)}
	if len(langs) <= 3 {
		colStyle.MinWidth = core.Pt(120)
	}

	headKids := []core.Node{
		core.View{Style: core.Style{Width: core.Pt(localeKeyWidth), FlexShrink: core.NoShrink}, Children: []core.Node{
			core.Text{Content: tr.LocaleKey(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
		}},
	}
	for _, lang := range langs {
		l := lang
		colHead := []core.Node{
			core.Text{Content: l, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Text)},
		}
		if !localExist[l] {
			colHead = append(colHead,
				ui.Badge{Text: tr.LocaleInherited(), Variant: ui.BadgeWarn, TestID: "locale-inherited-" + l},
				ui.Button{Text: tr.LocaleCopyLocal(), Variant: ui.ButtonGhost, Size: ui.SizeSmall,
					Disabled: e.Working, TestID: "locale-copy-" + l,
					OnPress: func() { state.copyParentLocale(e, l) }},
			)
		}
		headKids = append(headKids, core.View{Style: colStyle.Merge(core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6}), Children: colHead})
	}
	headKids = append(headKids, core.View{Style: core.Style{Width: core.Pt(localeActionsW), FlexShrink: core.NoShrink}})

	rows := []core.Node{
		core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12, Padding: core.Symmetric(8, 0)},
			StyleFunc: line, Children: headKids},
	}

	if len(keys) == 0 {
		rows = append(rows, core.View{TestID: "locales-no-matches", Style: core.Style{Padding: core.Symmetric(24, 0), AlignItems: core.AlignCenter},
			Children: []core.Node{core.Text{Content: tr.LocaleNoMatches(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)}}})
		return core.View{Children: rows}
	}

	for _, key := range keys {
		k := key
		hasLocal := false
		for _, lang := range localLangs {
			if _, ok := localMsgs[lang][k]; ok {
				hasLocal = true
				break
			}
		}
		rowKids := []core.Node{
			core.Text{Content: k, MaxLines: 1, Label: k,
				Style: ui.TypeCode.Merge(core.Style{Width: core.Pt(localeKeyWidth), FlexShrink: core.NoShrink}), StyleFunc: ui.Colored(colors.Text)},
		}
		for _, lang := range langs {
			l := lang
			val, present := pics.messages(l)[k]
			_, inLocal := localMsgs[l][k]
			writable := localExist[l]
			inheritedKey := writable && present && !inLocal
			rowKids = append(rowKids, localeCellView(cx, e, state, l, k, val, present, writable, inheritedKey, colStyle))
		}
		actionCell := core.Dynamic(func(cx *core.Scope) core.Node {
			if !hasLocal {
				return core.View{Style: core.Style{Width: core.Pt(localeActionsW), FlexShrink: core.NoShrink}}
			}
			if state.confirmDeleteKey.Get() == k {
				return core.View{Style: core.Style{Width: core.Pt(localeActionsW), FlexShrink: core.NoShrink, Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyEnd, Gap: 2},
					Children: []core.Node{
						ui.IconButton{Icon: lucide.Check, Label: tr.Delete(), Size: 24, Tint: colors.Danger,
							Disabled: e.Working, TestID: "locale-delete-confirm-" + k,
							OnPress: func() { state.deleteLocaleKey(e, localLangs, k) }},
						ui.IconButton{Icon: lucide.X, Label: tr.Cancel(), Size: 24, Tint: colors.Muted,
							TestID:  "locale-delete-cancel-" + k,
							OnPress: func() { state.confirmDeleteKey.Set("") }},
					}}
			}
			return core.View{Style: core.Style{Width: core.Pt(localeActionsW), FlexShrink: core.NoShrink, Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifyEnd},
				Children: []core.Node{
					ui.IconButton{Icon: lucide.Trash, Label: tr.Delete(), Size: 24, Tint: colors.Muted,
						Disabled: e.Working, TestID: "locale-delete-" + k,
						OnPress: func() { state.confirmDeleteKey.Set(k) }},
				}}
		})
		rowKids = append(rowKids, actionCell)
		rows = append(rows, core.View{TestID: "locale-row-" + k,
			Style:     core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12, Padding: core.Symmetric(8, 0)},
			StyleFunc: line, Children: rowKids})
	}

	if len(langs) > 3 {
		table := core.View{Style: core.Style{MinWidth: core.Pt(core.Points(localeKeyWidth + localeActionsW + 12*(len(langs)+1) + len(langs)*localeColMinWidth))}, Children: rows}
		return ui.ScrollView{Horizontal: true, Style: core.Style{FlexShrink: core.NoShrink}, Children: []core.Node{table}}
	}
	return core.View{Children: rows}
}

func localeCellView(cx *core.Scope, e *Editor, state *varStudioState, lang, key, val string, present, writable, inheritedKey bool, colStyle core.Style) core.Node {
	colors := ui.ColorsOf(cx)
	tr := locales.For(cx)
	target := localeCellKey{lang: lang, key: key}
	missing := !present || val == ""

	cellID := "locale-cell-" + lang + "-" + key
	return core.View{
		Style: colStyle.Merge(core.Style{Gap: 4}),
		Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				if state.editingCell.Get() == target {
					return core.View{TestID: cellID, Style: core.Style{Gap: 4}, Children: []core.Node{
						core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4}, Children: []core.Node{
							ui.Input{
								Value: state.editingCellVal.Get, OnChange: state.editingCellVal.Set,
								Label: tr.LocaleEditLabel(), Placeholder: tr.LocaleValueHint(),
								Disabled: e.Working, AutoFocus: true, TestID: "locale-edit-input",
								OnSubmit: func(string) { state.saveLocaleCell(e, lang, key) },
								Style:    core.Style{FlexGrow: 1, MinWidth: core.Pt(0)},
							},
							ui.IconButton{Icon: lucide.Check, Label: tr.Save(), Size: 24, Tint: colors.Accent,
								Disabled: e.Working, TestID: "locale-edit-save",
								OnPress: func() { state.saveLocaleCell(e, lang, key) }},
							ui.IconButton{Icon: lucide.X, Label: tr.Cancel(), Size: 24, Tint: colors.Muted,
								TestID: "locale-edit-cancel",
								OnPress: func() {
									state.editingCell.Set(localeCellKey{})
									state.editingCellErr.Set("")
								}},
						}},
						inlineErrorNode(cx, state.editingCellErr, "locale-edit-error"),
					}}
				}
				var kids []core.Node
				if missing {
					kids = append(kids, ui.Badge{Text: tr.LocaleMissing(), Variant: ui.BadgeWarn, TestID: "locale-missing-" + lang + "-" + key})
				} else {
					kids = append(kids, core.Text{Content: val, MaxLines: 2, Style: ui.TypeCaption.Merge(core.Style{FlexShrink: core.Shrink(1)}), StyleFunc: ui.Colored(colors.Text)})
				}
				if inheritedKey {
					kids = append(kids, core.Text{Content: tr.LocaleOverride(), Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)})
				}
				cell := core.View{
					TestID: cellID,
					Style:  core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, Padding: core.Symmetric(4, 6), CornerRadius: 6, MinHeight: core.Pt(26)},
					StyleFunc: func() core.Style {
						if !writable {
							return core.Style{}
						}
						return core.Style{Hover: &core.Style{Background: colors.Hover()}}
					},
					Children: kids,
				}
				if writable {
					cell.OnPress = func(core.PressEvent) {
						if e.locked() {
							state.localePageErr.Set(tr.VarLocked())
							return
						}
						state.editingCellErr.Set("")
						state.confirmDeleteKey.Set("")
						state.editingCellVal.Set(val)
						state.editingCell.Set(target)
					}
				}
				return cell
			}),
		}}
}

func labeledInput(cx *core.Scope, label string, input ui.Input) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
		core.Text{Content: label, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Muted)},
		input,
	}}
}

func inlineErrorNode(cx *core.Scope, sig *core.Signal[string], testID string) core.Node {
	colors := ui.ColorsOf(cx)
	return core.Show{When: func() bool { return sig.Get() != "" }, Then: func(*core.Scope) core.Node {
		return core.View{TestID: testID, Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6}, Children: []core.Node{
			ui.Icon(lucide.TriangleAlert, 13, colors.Danger),
			core.Text{ContentFunc: sig.Get, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Danger)},
		}}
	}}
}
