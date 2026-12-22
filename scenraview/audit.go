package scenraview

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// ToolAudit is the MCP tool name for automated design auditing.
const ToolAudit = "audit_design"

// AuditOptions configures auditOf checks for a file or entire project.
type AuditOptions struct {
	Path, Design string
	// MaxAssetBytes flags referenced assets larger than this size; 0 disables
	// the check for Go callers. The MCP audit_design handler defaults omitted
	// max_asset_bytes to auditPaneDefaultBudget (491520).
	MaxAssetBytes int
}

type auditIssue struct {
	Severity string `json:"severity"`
	Rule     string `json:"rule"`
	File     string `json:"file"`
	Design   string `json:"design,omitempty"`
	Element  string `json:"element,omitempty"`
	Message  string `json:"message"`
	Actual   string `json:"actual,omitempty"`
	Expected string `json:"expected,omitempty"`
}

type auditResponse struct {
	ProjectRoot  string       `json:"projectRoot"`
	CheckedFiles int          `json:"checkedFiles"`
	IssueCount   int          `json:"issueCount"`
	Issues       []auditIssue `json:"issues"`
}

type auditVisualState struct {
	bg               core.Color
	bgKnown          bool
	hasMediaBackdrop bool
	fg               core.Color
	fgKnown          bool
	fontSize         float64
	fontWeight       int
	hidden           bool
}

func isMediaBackdropElement(kind string) bool {
	return kind == "image" || kind == "video"
}

func boundsCoveredByMedia(target, media core.Bounds) bool {
	if target.Size.Width <= 0 || target.Size.Height <= 0 || media.Size.Width <= 0 || media.Size.Height <= 0 {
		return false
	}
	cx := target.Origin.X + target.Size.Width/2
	cy := target.Origin.Y + target.Size.Height/2
	if cx >= media.Origin.X && cx <= media.Origin.X+media.Size.Width &&
		cy >= media.Origin.Y && cy <= media.Origin.Y+media.Size.Height {
		return true
	}
	ox := min(target.Origin.X+target.Size.Width, media.Origin.X+media.Size.Width) - max(target.Origin.X, media.Origin.X)
	oy := min(target.Origin.Y+target.Size.Height, media.Origin.Y+media.Size.Height) - max(target.Origin.Y, media.Origin.Y)
	if ox <= 0 || oy <= 0 {
		return false
	}
	return float64(ox*oy) >= 0.5*float64(target.Size.Width*target.Size.Height)
}

func staticMediaCoversParent(el flowfile.Element) bool {
	cls := el.Attr("class")
	if specHasClassToken(cls, "inset-0") {
		return true
	}
	return specHasClassToken(cls, "absolute") && specHasClassToken(cls, "w-full") && specHasClassToken(cls, "h-full")
}

func hasPrecedingMediaBackdrop(els []placed, opaqueSelf []bool, idx int, laid bool) bool {
	target := els[idx]
	// Walk ancestors from target up to root, stopping at any opaque solid fill
	// that occludes media siblings behind it.
	cur := idx
	for cur >= 0 && cur < len(els) {
		if opaqueSelf[cur] {
			return false
		}
		parent := els[cur].parent
		for prev := cur - 1; prev >= 0; prev-- {
			if els[prev].parent != parent {
				continue
			}
			if !isMediaBackdropElement(els[prev].el.Kind) {
				continue
			}
			if laid {
				if boundsCoveredByMedia(target.bounds, els[prev].bounds) {
					return true
				}
			} else if staticMediaCoversParent(els[prev].el) {
				return true
			}
		}
		if parent >= 0 && opaqueSelf[parent] {
			return false
		}
		cur = parent
	}
	return false
}

func applyAuditStyle(st auditVisualState, class string, vars *flowfile.Variables, modes []string, dark bool, theme *core.Theme, artboardW float64, hasGlass bool) auditVisualState {
	rs := resolveNodeStyle(class, vars, modes, dark, theme, artboardW)
	if rs.DisplayHidden || (rs.HasOpacity && rs.Opacity <= 0) {
		st.hidden = true
	}
	if rs.HasFontSize {
		st.fontSize = rs.FontSizePt
	}
	if rs.HasFontWeight {
		st.fontWeight = int(rs.FontWeight)
	}
	if rs.HasGradient {
		st.bgKnown = false
	} else if rs.HasBackground {
		a := float64(rs.Background&0xff) / 255
		if a > 0 {
			if a >= 0.99 {
				st.bg = rs.Background
				st.bgKnown = true
				st.hasMediaBackdrop = false
			} else if st.hasMediaBackdrop {
				st.bgKnown = false
			} else if st.bgKnown {
				st.bg = colorCompositeOver(rs.Background, st.bg)
			} else {
				st.bg = rs.Background
				st.bgKnown = false
			}
		}
	}
	if rs.HasColor {
		st.fg = rs.Color
		st.fgKnown = true
	}
	if hasGlass && st.hasMediaBackdrop {
		st.bgKnown = false
	}
	return st
}

func auditContrastForTarget(l laidOut, scr flowfile.Screen, fileKind flowfile.Kind, vars *flowfile.Variables, laid bool) []auditIssue {
	var issues []auditIssue
	baseModes := vars.WithModes(vars.Defaults(), scr.Mode)
	forced := ""
	for _, w := range strings.Fields(scr.Mode) {
		if w == "light" || w == "dark" {
			forced = w
		}
	}
	appearances := []bool{false, true}
	if forced == "light" {
		appearances = []bool{false}
	} else if forced == "dark" {
		appearances = []bool{true}
	}
	artboardW := float64(l.size.Width)
	for _, dark := range appearances {
		modeName := "light"
		if dark {
			modeName = "dark"
		}
		theme := core.DefaultTheme()
		if vars != nil {
			theme = themeOf(vars, baseModes)
		}
		palette := theme.Light
		if dark {
			palette = theme.Dark
		}
		rootBG := palette.Background
		rootFG := palette.Text
		if c, ok := palette.Color("foreground"); ok {
			rootFG = c
		}
		rootState := auditVisualState{
			bg:         rootBG,
			bgKnown:    true,
			fg:         rootFG,
			fgKnown:    true,
			fontSize:   15,
			fontWeight: 400,
		}
		frameClasses := buildFrameClass(fileKind, scr, theme.Tokens)
		if fileKind == flowfile.Component && frameClasses == "" {
			frameClasses = "bg-background text-foreground"
		}
		rootState = applyAuditStyle(rootState, frameClasses, vars, baseModes, dark, theme, artboardW, false)

		states := make([]auditVisualState, len(l.els))
		opaqueSelf := make([]bool, len(l.els))
		modesStack := make([][]string, len(l.els))
		darkStack := make([]bool, len(l.els))
		for i, p := range l.els {
			parentState := rootState
			parentModes := baseModes
			parentDark := dark
			if p.parent >= 0 && p.parent < len(states) {
				parentState = states[p.parent]
				parentModes = modesStack[p.parent]
				parentDark = darkStack[p.parent]
			}
			curModes := parentModes
			curDark := parentDark
			curTheme := theme
			if mw := p.el.Attr("mode"); mw != "" {
				curModes = vars.WithModes(parentModes, mw)
				for _, w := range strings.Fields(mw) {
					if w == "light" {
						curDark = false
					} else if w == "dark" {
						curDark = true
					}
				}
				if vars != nil {
					curTheme = themeOf(vars, curModes)
				} else if curDark != parentDark {
					curTheme = core.DefaultTheme()
				}
			}
			modesStack[i] = curModes
			darkStack[i] = curDark

			resolved := p.el.Attr("class")
			if vars != nil && strings.Contains(resolved, "(--") {
				resolved = withTokens(resolved, curTheme.Tokens)
			}
			_, hasGlass := resolveGlassAttr(p.el.Attr("glass"))
			own := applyAuditStyle(auditVisualState{}, resolved, vars, curModes, curDark, curTheme, artboardW, false)
			opaqueSelf[i] = own.bgKnown
			st := applyAuditStyle(parentState, resolved, vars, curModes, curDark, curTheme, artboardW, hasGlass)
			if st.hasMediaBackdrop {
				st.bgKnown = false
			} else if st.bgKnown && hasPrecedingMediaBackdrop(l.els, opaqueSelf, i, laid) {
				st.hasMediaBackdrop = true
				st.bgKnown = false
			}
			states[i] = st

			if p.el.Kind == "chart" && !st.hidden && st.bgKnown {
				if spec, err := flowfile.ParseChartData(p.el); err == nil && len(spec.Colors) > 0 {
					curModeName := modeName
					if curDark {
						curModeName = "dark"
					} else {
						curModeName = "light"
					}
					for _, rawCol := range spec.Colors {
						col, isCur, ok := colorResolveToken(rawCol, vars, curModes, curDark, curTheme)
						if !ok || isCur {
							col, isCur, ok = colorParseCSS(rawCol, vars, curModes, curDark, curTheme)
						}
						if !ok || isCur || col == core.Transparent || col&0xff == 0 {
							continue
						}
						eff := colorCompositeOver(col, st.bg)
						ratio := colorContrastRatio(eff, st.bg)
						if ratio < specMinChartSeriesContrast-1e-6 {
							issues = append(issues, auditIssue{
								Severity: "warning",
								Rule:     "chart-contrast",
								File:     l.path,
								Design:   scr.ID,
								Element:  p.path,
								Message:  fmt.Sprintf("chart series color %s has %.2f:1 contrast in %s mode (need >= %.1f:1)", rawCol, ratio, curModeName, specMinChartSeriesContrast),
								Actual:   fmt.Sprintf("%.2f:1 (%s on %s, %s)", ratio, colorFormatCSS(eff), colorFormatCSS(st.bg), curModeName),
								Expected: fmt.Sprintf(">= %.1f:1", specMinChartSeriesContrast),
							})
						}
					}
				}
			}

			checkContrast := func(elemPath string, runState auditVisualState, bounds core.Bounds) {
				if runState.hidden || !runState.bgKnown || !runState.fgKnown || runState.fg == core.Transparent || runState.fg&0xff == 0 {
					return
				}
				if laid && (bounds.Size.Width < slack || bounds.Size.Height < slack) {
					return
				}
				effectiveFG := colorCompositeOver(runState.fg, runState.bg)
				ratio := colorContrastRatio(effectiveFG, runState.bg)
				large := runState.fontSize >= 18 || (runState.fontWeight >= 700 && runState.fontSize >= 14)
				required := 4.5
				if large {
					required = 3.0
				}
				if ratio < required-1e-6 {
					curModeName := modeName
					if curDark {
						curModeName = "dark"
					} else {
						curModeName = "light"
					}
					issues = append(issues, auditIssue{
						Severity: "error",
						Rule:     "contrast-aa",
						File:     l.path,
						Design:   scr.ID,
						Element:  elemPath,
						Message:  fmt.Sprintf("text contrast is %.2f:1 in %s mode (need >= %.1f:1)", ratio, curModeName, required),
						Actual:   fmt.Sprintf("%.2f:1 (%s on %s, %s)", ratio, colorFormatCSS(effectiveFG), colorFormatCSS(runState.bg), curModeName),
						Expected: fmt.Sprintf(">= %.1f:1", required),
					})
				}
			}
			if p.el.Kind == "rich" {
				for si, sp := range p.el.Spans() {
					if strings.TrimSpace(sp.Text) == "" && sp.Attr("key") == "" {
						continue
					}
					spClass := sp.Attr("class")
					if vars != nil && strings.Contains(spClass, "(--") {
						spClass = withTokens(spClass, curTheme.Tokens)
					}
					spState := applyAuditStyle(st, spClass, vars, curModes, curDark, curTheme, artboardW, false)
					checkContrast(p.path+"."+fmt.Sprint(si), spState, p.bounds)
				}
				continue
			}
			if p.el.Kind == "span" {
				if p.parent >= 0 && p.parent < len(l.els) && l.els[p.parent].el.Kind == "rich" {
					continue
				}
				if strings.TrimSpace(p.el.Text) == "" && p.el.Attr("key") == "" {
					continue
				}
				checkContrast(p.path, st, p.bounds)
				continue
			}
			if p.el.Kind != "text" || (strings.TrimSpace(p.el.Text) == "" && p.el.Attr("key") == "") {
				continue
			}
			checkContrast(p.path, st, p.bounds)
		}
	}
	return issues
}

var darkModeCheckedPrefixes = []string{"bg-", "text-", "border-", "divide-", "ring-", "outline-"}

func isFixedPaletteColorClass(utility string) (prefix string, ok bool) {
	for _, p := range darkModeCheckedPrefixes {
		rest, cut := strings.CutPrefix(utility, p)
		if !cut {
			continue
		}
		base, _, _ := strings.Cut(rest, "/")
		if base == "white" || base == "black" {
			return p, true
		}
		if hue, shade, hasDash := strings.Cut(base, "-"); hasDash {
			if flowfile.IsNeutralTailwindHue(hue) && slices.Contains(flowfile.TailwindShades, shade) {
				return p, true
			}
		}
	}
	return "", false
}

func findDarkModeIssues(filePath, designID, elementPath, class string) []auditIssue {
	if strings.TrimSpace(class) == "" {
		return nil
	}
	fields := strings.Fields(class)
	hasDark := map[string]bool{}
	for _, raw := range fields {
		variants, u := splitClassVariantTokens(raw)
		if len(variants) == 1 && variants[0] == "dark" {
			util := strings.Trim(u, "!")
			for _, p := range darkModeCheckedPrefixes {
				if strings.HasPrefix(util, p) {
					hasDark[p] = true
				}
			}
		}
	}
	var issues []auditIssue
	seen := map[string]bool{}
	for _, raw := range fields {
		variants, u := splitClassVariantTokens(raw)
		if len(variants) != 0 {
			continue
		}
		util := strings.Trim(u, "!")
		prefix, fixed := isFixedPaletteColorClass(util)
		if !fixed || hasDark[prefix] || seen[util] {
			continue
		}
		seen[util] = true
		issues = append(issues, auditIssue{
			Severity: "warning",
			Rule:     "dark-mode",
			File:     filePath,
			Design:   designID,
			Element:  elementPath,
			Message:  fmt.Sprintf("fixed color class %q has no dark:%s* counterpart", util, prefix),
			Actual:   util,
			Expected: fmt.Sprintf("dark:%s* override or theme color role", prefix),
		})
	}
	return issues
}

func classifyLayoutIssueSeverity(msg string) string {
	if strings.Contains(msg, "cut off") || strings.Contains(msg, "does not show") {
		return "error"
	}
	return "warning"
}

// auditOf runs automated design checks on one file or the whole project and
// delivers clean JSON via done exactly once. It runs on the UI goroutine.
func (e *Editor) auditOf(opts AuditOptions, done func(text string, failed bool)) {
	dir := e.folder.GetUntracked()
	if dir == "" {
		done("error: no folder is open in Scenra", true)
		return
	}
	if opts.MaxAssetBytes < 0 {
		done("error: maxAssetBytes must be >= 0", true)
		return
	}
	root, files, parts, pics := e.readFolder(dir)
	ds := e.allDesigns()

	var checked []fileView
	if opts.Path != "" {
		fv, ok := findFileView(files, opts.Path)
		if !ok {
			done(fmt.Sprintf("error: there is no Scenra file %s in the open folder", opts.Path), true)
			return
		}
		checked = []fileView{fv}
	} else {
		checked = slices.Clone(files)
		slices.SortFunc(checked, func(a, b fileView) int {
			return strings.Compare(a.path, b.path)
		})
	}

	var issues []auditIssue
	for _, fe := range fontLoadErrors() {
		issues = append(issues, auditIssue{
			Severity: "error",
			Rule:     "font",
			File:     fe.Path,
			Message:  fmt.Sprintf("font %s failed to load: %s", fe.Path, fe.Err),
			Actual:   fe.Err,
		})
	}
	var targets []layoutTarget
	var metas []targetMeta
	var targetKinds []flowfile.Kind

	vars := pics.variables()
	for _, fv := range checked {
		if fv.broken != "" && fv.file.Kind == "" {
			issues = append(issues, auditIssue{
				Severity: "error",
				Rule:     "parse",
				File:     fv.path,
				Message:  fv.broken,
			})
			continue
		}
		if fv.file.Kind == flowfile.Chart {
			continue
		}
		for _, s := range fv.file.Screens {
			for _, cls := range unknownClasses(s, vars) {
				issues = append(issues, auditIssue{
					Severity: "error",
					Rule:     "unknown-class",
					File:     fv.path,
					Design:   s.ID,
					Message:  fmt.Sprintf("class %q draws nothing", cls),
					Actual:   cls,
				})
			}
			issues = append(issues, findDarkModeIssues(fv.path, s.ID, "", s.Class)...)
			for _, layer := range s.Layers() {
				if layer != "bg-background" {
					issues = append(issues, findDarkModeIssues(fv.path, s.ID, "", layer)...)
				}
			}
			var walkDark func(els []flowfile.Element, parent []int)
			walkDark = func(els []flowfile.Element, parent []int) {
				for i, el := range els {
					p := append(slices.Clone(parent), i)
					elPath := flowfile.FormatPath(p)
					issues = append(issues, findDarkModeIssues(fv.path, s.ID, elPath, el.Attr("class"))...)
					walkDark(el.Children, p)
				}
			}
			walkDark(s.UI, nil)
		}
		if opts.MaxAssetBytes > 0 {
			seenAsset := map[string]bool{}
			for p := range collectReferencedAssetPaths(fv.file, parts) {
				if !flowfile.IsAsset(p) || seenAsset[p] {
					continue
				}
				seenAsset[p] = true
				a, ok := pics[p]
				if !ok || !a.present() {
					continue
				}
				size := a.stamp.size
				if size <= 0 {
					size = int64(len(a.data))
				}
				if size > int64(opts.MaxAssetBytes) {
					issues = append(issues, auditIssue{
						Severity: "warning",
						Rule:     "asset-budget",
						File:     fv.path,
						Message:  fmt.Sprintf("image %s is %d bytes, exceeding budget of %d bytes", p, size, opts.MaxAssetBytes),
						Actual:   strconv.FormatInt(size, 10),
						Expected: fmt.Sprintf("<= %d", opts.MaxAssetBytes),
					})
				}
			}
		}

		fileTargets, fileMetas := filterTargetsWithMeta(fv.file, targetsOf(fv.path, fv.file, ds), opts.Design, "")
		for i, t := range fileTargets {
			targets = append(targets, t)
			metas = append(metas, fileMetas[i])
			targetKinds = append(targetKinds, fv.file.Kind)
		}
	}

	if opts.Path != "" && opts.Design != "" && len(targets) == 0 {
		done(fmt.Sprintf("error: %s has no design %q", checked[0].path, opts.Design), true)
		return
	}

	e.layOut(targets, func(out []laidOut) {
		laid := out != nil
		if out == nil {
			out = staticLaidOutTargets(targets, metas, parts)
		}
		widths := componentWidthsOf(files, out)
		seenLayout := map[string]bool{}
		for i, l := range out {
			meta := metas[i]
			issues = append(issues, auditContrastForTarget(l, meta.screen, targetKinds[i], vars, laid)...)
			if laid {
				for _, msg := range layoutProblems(l, widths) {
					if seenLayout[msg] {
						continue
					}
					seenLayout[msg] = true
					issues = append(issues, auditIssue{
						Severity: classifyLayoutIssueSeverity(msg),
						Rule:     "layout",
						File:     l.path,
						Design:   meta.screen.ID,
						Message:  msg,
					})
				}
				scrModes := vars.WithModes(vars.Defaults(), meta.screen.Mode)
				scrDark := slices.Contains(scrModes, "dark")
				var scrTheme *core.Theme
				if vars != nil {
					scrTheme = themeOf(vars, scrModes)
				}
				for _, p := range l.els {
					if _, ok := p.el.Tap(); !ok {
						continue
					}
					if resolveNodeStyle(p.el.Attr("class"), vars, scrModes, scrDark, scrTheme, float64(l.size.Width)).DisplayHidden || p.el.Kind == "slot" || p.el.Kind == "fill" {
						continue
					}
					if p.bounds.Size.Width < slack || p.bounds.Size.Height < slack {
						continue
					}
					if p.bounds.Size.Width < 44-slack || p.bounds.Size.Height < 44-slack {
						issues = append(issues, auditIssue{
							Severity: "warning",
							Rule:     "touch-target",
							File:     l.path,
							Design:   meta.screen.ID,
							Element:  p.path,
							Message:  fmt.Sprintf("%s has tap= but laid out %s×%s, smaller than 44×44 points", describe(p), pt(p.bounds.Size.Width), pt(p.bounds.Size.Height)),
							Actual:   fmt.Sprintf("%s×%s", pt(p.bounds.Size.Width), pt(p.bounds.Size.Height)),
							Expected: ">= 44×44",
						})
					}
				}
			}
		}
		if issues == nil {
			issues = []auditIssue{}
		}
		text, failed := marshalJSON(auditResponse{
			ProjectRoot:  root,
			CheckedFiles: len(checked),
			IssueCount:   len(issues),
			Issues:       issues,
		})
		done(text, failed)
	})
}
