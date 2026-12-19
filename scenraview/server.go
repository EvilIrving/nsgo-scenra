package scenraview

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	agentio "github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo-agio/mcp"

	"github.com/nsgo-dev/nsgo-scenra/flowfile"
)

// ServerName names the editor's MCP server to agents.
const ServerName = "scenra"

// ToolView is what the user sees of the open folder, ToolLayout where
// the elements of a file's designs or component lay out, ToolImage a
// rendered PNG of a design, component, variant, or specific element layer,
// and ToolModel a full-quality PNG render of a 3D model from given angles
// or as a sheet of standard views.
const (
	ToolView   = "get_view"
	ToolLayout = "get_layout"
	ToolImage  = "get_image"
	ToolModel  = "get_model"
)

// callLimit is how long a call waits for the editor to lay designs out
// before it answers without them.
const callLimit = 10 * time.Second

// Server tells agents over MCP what the user sees of the folder open in
// an editor, as agents edit its files themselves but cannot see the
// editor.
// An app starts it before its window, to give the agents it runs, and
// attaches each editor it opens; a call names the editor by its ID, which
// a conversation's system prompt gives, so an app showing several, such
// as in tabs, never answers one agent of another's folder.
type Server struct {
	srv *mcp.Server
	mu  sync.Mutex
	// editors are those attached, each with a channel closed as its scope ends, so a call it was to answer ends then rather than waiting for its caller to give up.
	editors []attached
}

// attached is an editor the server answers for, and the channel closed as it goes.
type attached struct {
	e    *Editor
	gone chan struct{}
}

// tabProperty is the argument naming the editor a call is about.
var tabProperty = map[string]any{"type": "string",
	"description": "The ID of the Scenra tab this conversation is about, as your instructions give it"}

// Listen starts a server on the loopback interface.
func Listen() (*Server, error) {
	s := &Server{}
	srv, err := mcp.Listen(mcp.Options{Name: ServerName, Tools: tools(), Call: s.call})
	if err != nil {
		return nil, err
	}
	s.srv = srv
	return s, nil
}

// tools are the server's tools, each naming its editor by tab.
func tools() []mcp.Tool {
	return []mcp.Tool{{Name: ToolView,
		Description: "Tell what the user sees in Scenra: the open folder, the design or flow open in it, the node or element selected, the notes on elements, and the problems of the folder's Scenra files and the 3D models their designs use: files that do not parse, 3D model diagnostics with file, line and fix, classes that draw nothing, and how designs lay out wrong, such as text cut off, elements outside their design or of no size, and w-full filling nothing. Call it before changing the files and after writing them.",
		InputSchema: map[string]any{"type": "object", "required": []string{"tab"}, "properties": map[string]any{
			"tab":                  tabProperty,
			"include_instructions": map[string]any{"type": "boolean", "description": "Include Scenra's design instructions on the first call of a conversation or after resuming it"},
			"notes": map[string]any{"type": "string", "enum": []string{NotesAll, NotesOpen, NotesNone},
				"description": "Which notes to list: all of the folder's (the default), open for those of the open file and the components it uses, or none once you have read them; the problems show in full either way"},
		}}}, {Name: ToolLayout,
		Description: "Lay out a Scenra file's designs, or its component, as the editor draws them, and tell where each element went: its path, kind, x and y from the design's top left corner, width and height, element by element, and for a use the component and variants it draws. Paths inside a component follow a colon, and those of a design an outlet shows a bar.",
		InputSchema: map[string]any{"type": "object", "required": []string{"tab", "path"}, "properties": map[string]any{
			"tab":     tabProperty,
			"path":    map[string]any{"type": "string", "description": "The file's path in the open folder, such as main.scenra or components/tab.scenra"},
			"design":  map[string]any{"type": "string", "description": "The ID of one design of a file of several; all of them when left out"},
			"variant": map[string]any{"type": "string", "description": "The ID of the component's variant to draw it as; the component itself when left out"},
			"element": map[string]any{"type": "string", "description": "The path of one element, as get_layout and get_view write it, such as 0.2.1 or 0.1.0:0.1, to tell only it and what it holds; every element when left out"},
			"depth":   map[string]any{"type": "integer", "minimum": 0, "description": "How many levels under the element, or the top, to list; deeper elements are counted, not listed. All of them when left out"},
		}}}, {Name: ToolImage,
		Description: "Render a Scenra design, component, variant, or specific element layer to a PNG image file and return its path and dimensions so you can read the PNG to inspect it visually.",
		InputSchema: map[string]any{"type": "object", "required": []string{"tab", "path"}, "properties": map[string]any{
			"tab":     tabProperty,
			"path":    map[string]any{"type": "string", "description": "The file's path in the open folder, such as main.scenra or components/tab.scenra"},
			"design":  map[string]any{"type": "string", "description": "The ID of one design of a file of several; required when the file has several designs"},
			"variant": map[string]any{"type": "string", "description": "The ID of the component's variant to draw it as; the component itself when left out"},
			"element": map[string]any{"type": "string", "description": "The path of one element (layer), as get_layout and get_view write it, such as 0.2.1 or 0.1.0:0.1, to render only that layer; the whole design or component when left out"},
		}}}, {Name: ToolModel,
		Description: "Render a 3D model file of the project's assets/ at full quality to a PNG from a given angle, a named scene camera, or a labelled sheet of standard views (front, right, back, left, top, iso), and return the PNG path, model summary (size, bounds, triangle/object counts, cameras) and any diagnostics. Supports lookdev shading modes (clay, wireframe, normal, uv, face-orientation, ao, etc.), lighting, sky/grid/floor, isolate/hide, CAD/sculpt params/seed and cutscene posing. If a complex model is still building in the background, it says so instead of failing; call it again shortly to get the PNG.",
		InputSchema: map[string]any{"type": "object", "required": []string{"tab", "path"}, "properties": map[string]any{
			"tab":          tabProperty,
			"path":         map[string]any{"type": "string", "description": "The model file's path in the project's assets/, such as assets/models/mug/mug.assembly.yaml"},
			"views":        map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": AllModelViews}, "description": "Standard viewpoints to render (front, back, right, left, top, bottom, iso): one renders a single image, several render a labelled sheet. Omit along with azimuth, elevation and scene_camera for the default 6-view sheet"},
			"azimuth":      map[string]any{"type": "number", "minimum": -360, "maximum": 360, "description": "Horizontal angle in degrees (0 = front, 90 = right) for a single custom angle render; cannot be combined with views or scene_camera"},
			"elevation":    map[string]any{"type": "number", "minimum": -flowfile.MaxElevation, "maximum": flowfile.MaxElevation, "description": "Vertical angle in degrees (-89 to 89, default 0 when azimuth is set) for a single custom angle render; cannot be combined with views or scene_camera"},
			"scene_camera": map[string]any{"type": "string", "description": "Named camera ID inside a *.scene.yaml or glTF model (such as hero or char/HeadCam) for a single render; cannot be combined with views or azimuth/elevation"},
			"size":         map[string]any{"type": "integer", "minimum": 128, "maximum": 1024, "description": "Width and height in pixels of a single render (default 768) or of each tile in a sheet (default 384, max 768)"},
			"shading":      map[string]any{"type": "string", "enum": AllModelRenderShadings, "description": "Shading mode for visual inspection (default lit): clay, wireframe, normal, unlit, depth, id, face-orientation, uv, matcap or ao"},
			"lighting":     map[string]any{"type": "string", "enum": flowfile.ModelLightings, "description": "Lighting override: auto (default), studio (3-point lookdev rig) or scene"},
			"sky":          map[string]any{"type": "boolean", "description": "Draw the scene skybox instead of a transparent background"},
			"grid":         map[string]any{"type": "boolean", "description": "Draw a Y=0 ground reference grid"},
			"floor":        map[string]any{"type": "boolean", "description": "Add a neutral ground plane under non-scene models"},
			"isolate":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Restrict visible objects to these scene object IDs and their subtrees"},
			"hide":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Hide these scene object IDs and their subtrees"},
			"params":       map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "number"}, "description": "Override top-level CAD, sculpt or assembly parameters"},
			"seed":         map[string]any{"type": "integer", "description": "Override the random seed of a procedural sculpt or assembly"},
			"anim":         map[string]any{"type": "string", "description": "Path to a *.cutscene.yaml file in assets/ to pose the model"},
			"anim_time":    map[string]any{"type": "number", "minimum": 0, "description": "Timestamp in seconds within anim to pose (default 0)"},
		}}}}
}

// Agent is how agents reach the server, for host.Options.
func (s *Server) Agent() agentio.MCPServer { return s.srv.Agent() }

// Attach answers the calls naming e's ID from now on, until e's scope
// ends.
func (s *Server) Attach(e *Editor) {
	a := attached{e, make(chan struct{})}
	s.mu.Lock()
	s.editors = append(s.editors, a)
	s.mu.Unlock()
	e.cx.Cleanup(func() {
		s.mu.Lock()
		s.editors = slices.DeleteFunc(s.editors, func(x attached) bool { return x.e == e })
		s.mu.Unlock()
		close(a.gone)
	})
}

// attachedNow are the editors attached now.
func (s *Server) attachedNow() []attached {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.editors)
}

// editor is the editor attached with the ID tab, or why there is none.
func (s *Server) editor(tab string) (attached, string) {
	editors := s.attachedNow()
	switch {
	case len(editors) == 0:
		return attached{}, "error: no Scenra editor is open"
	case tab == "":
		return attached{}, "error: give tab, the ID of the Scenra tab your instructions name"
	}
	for _, a := range editors {
		if a.e.ID() == tab {
			return a, ""
		}
	}
	return attached{}, "error: no Scenra tab " + tab + " is open; the user may have closed it"
}

// Close stops the server.
func (s *Server) Close() error { return s.srv.Close() }

// call answers an agent's call, which names its editor by tab.
func (s *Server) call(ctx context.Context, name string, arguments json.RawMessage) (string, bool) {
	var named struct{ Tab string }
	if len(arguments) > 0 {
		if err := json.Unmarshal(arguments, &named); err != nil {
			return "error: " + err.Error(), true
		}
	}
	a, missing := s.editor(named.Tab)
	if a.e == nil {
		return missing, true
	}
	return answer(ctx, a, name, arguments)
}

// answer answers a call of the tool name about the editor of at on the UI's goroutine and waits for it, until the caller gives up or the editor goes.
func answer(ctx context.Context, at attached, name string, arguments json.RawMessage) (string, bool) {
	e := at.e
	type reply struct {
		text   string
		failed bool
	}
	done := make(chan reply, 2)
	switch name {
	case ToolLayout:
		var args struct {
			Path, Design, Variant, Element string
			Depth                          *int
		}
		if err := json.Unmarshal(arguments, &args); err != nil || args.Path == "" {
			return "error: " + ToolLayout + " takes the path of a file", true
		}
		depth := -1
		if args.Depth != nil {
			if *args.Depth < 0 {
				return "error: depth counts levels from 0", true
			}
			depth = *args.Depth
		}
		e.cx.Post(func() {
			path, ok := e.inProject(args.Path)
			if !ok {
				done <- reply{path, true}
				return
			}
			e.layoutOf(path, args.Design, args.Variant, args.Element, depth, func(text string, failed bool) { done <- reply{text, failed} })
		})
	case ToolImage:
		var args struct {
			Path, Design, Variant, Element string
		}
		if err := json.Unmarshal(arguments, &args); err != nil || args.Path == "" {
			return "error: " + ToolImage + " takes the path of a file", true
		}
		e.cx.Post(func() {
			path, ok := e.inProject(args.Path)
			if !ok {
				done <- reply{path, true}
				return
			}
			e.imageOf(path, args.Design, args.Variant, args.Element, func(text string, failed bool) { done <- reply{text, failed} })
		})
	case ToolModel:
		var args rawModelArgs
		if err := json.Unmarshal(arguments, &args); err != nil {
			return "error: " + err.Error(), true
		}
		req, bad := parseModelRequest(args)
		if bad != "" {
			return bad, true
		}
		type resolved struct {
			root, rel, abs, animAbs string
			renderer                ModelRenderer
			errMsg                  string
		}
		resCh := make(chan resolved, 1)
		e.cx.Post(func() {
			root, rel, abs, animAbs, renderer, errMsg := e.resolveModelFile(req.path, req.animPath)
			resCh <- resolved{root, rel, abs, animAbs, renderer, errMsg}
		})
		var r resolved
		select {
		case r = <-resCh:
		case <-at.gone:
			return "error: the Scenra tab closed before it answered", true
		case <-ctx.Done():
			return "error: " + ctx.Err().Error(), true
		}
		if r.errMsg != "" {
			return r.errMsg, true
		}
		renderCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		go func() {
			select {
			case <-at.gone:
				cancel()
			case <-renderCtx.Done():
			}
		}()
		opts := req.opts
		opts.Anim = r.animAbs
		text, failed := renderModelToText(renderCtx, r.renderer, r.root, r.rel, r.abs, opts)
		select {
		case <-at.gone:
			if failed {
				return "error: the Scenra tab closed before it answered", true
			}
		default:
		}
		return text, failed
	case ToolView:
		var args struct {
			Notes               string
			IncludeInstructions bool `json:"include_instructions"`
		}
		if len(arguments) > 0 {
			if err := json.Unmarshal(arguments, &args); err != nil {
				return "error: " + err.Error(), true
			}
		}
		switch args.Notes {
		case "":
			args.Notes = NotesAll
		case NotesAll, NotesOpen, NotesNone:
		default:
			return "error: notes takes " + NotesAll + ", " + NotesOpen + " or " + NotesNone, true
		}
		e.cx.Post(func() {
			var instructions string
			if args.IncludeInstructions {
				instructions = designInstructions(e.folder.GetUntracked()) + "\n\n"
			}
			// The view with whatever finished so far answers if laying out or model checks take too long.
			var mu sync.Mutex
			var latest string
			var timer *time.Timer
			e.viewLaidOut(args.Notes, func(quick string) {
				mu.Lock()
				latest = quick
				if timer == nil {
					timer = time.AfterFunc(callLimit, func() {
						mu.Lock()
						t := latest
						mu.Unlock()
						done <- reply{instructions + t, false}
					})
				}
				mu.Unlock()
			}, func(text string) {
				mu.Lock()
				if timer != nil {
					timer.Stop()
				}
				mu.Unlock()
				done <- reply{instructions + text, false}
			})
		})
	default:
		return "error: no tool " + name, true
	}
	select {
	case a := <-done:
		return a.text, a.failed
	case <-at.gone:
		return "error: the Scenra tab closed before it answered", true
	case <-ctx.Done():
		return "error: " + ctx.Err().Error(), true
	}
}

// inProject resolves absolute paths against the project and normalizes native separators for the tools.
func (e *Editor) inProject(path string) (string, bool) {
	if !filepath.IsAbs(path) {
		return filepath.ToSlash(path), true
	}
	dir := e.folder.GetUntracked()
	if dir == "" {
		return "No folder is open in Scenra.", false
	}
	root := projectRoot(dir, e.project.GetUntracked())
	rel, err := filepath.Rel(realPath(root), realPath(path))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Sprintf("%s is not in %s, the project Scenra shows of the folder.", path, root), false
	}
	return filepath.ToSlash(rel), true
}

// realPath is path made absolute with its links resolved, as far as it exists, so two names of a folder, such as /tmp and /private/tmp on macOS, compare alike.
func realPath(path string) string {
	path, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	rest := ""
	for p := path; ; {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(real, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return path
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}

// within says the path p is the folder dir or lies in it, both resolved by realPath.
func within(dir, p string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}
