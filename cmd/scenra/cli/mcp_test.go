package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nsgo-dev/nsgo-agio/mcp"

	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

func publishFakeControl(t *testing.T, tools []mcp.Tool, call func(ctx context.Context, name string, args json.RawMessage) (string, bool)) (calls *[]map[string]any, stop func()) {
	t.Helper()
	var recorded []map[string]any
	srv, err := mcp.Listen(mcp.Options{
		Name:  "fake-control",
		Tools: tools,
		Call: func(ctx context.Context, name string, args json.RawMessage) (string, bool) {
			a := map[string]any{}
			json.Unmarshal(args, &a)
			a["tool"] = name
			recorded = append(recorded, a)
			return call(ctx, name, args)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := srv.Agent()
	remove, err := Publish(Session{
		PID:         os.Getpid(),
		URL:         m.URL,
		Token:       strings.TrimPrefix(m.Headers["Authorization"], "Bearer "),
		Development: true,
	})
	if err != nil {
		srv.Close()
		t.Fatal(err)
	}
	stop = func() {
		srv.Close()
		remove()
	}
	t.Cleanup(stop)
	return &recorded, stop
}

func connectBridge(t *testing.T, r *run) (*sdkmcp.ClientSession, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	serverTransport, clientTransport := sdkmcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() {
		done <- serveMCP(ctx, r, serverTransport)
	}()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "1"}, nil)
	connCtx, connCancel := context.WithTimeout(ctx, 10*time.Second)
	defer connCancel()
	cs, err := client.Connect(connCtx, clientTransport, nil)
	if err != nil {
		cancel()
		<-done
		t.Fatalf("client connect failed: %v", err)
	}
	cleanup := func() {
		cs.Close()
		cancel()
		<-done
	}
	t.Cleanup(cleanup)
	return cs, cleanup
}

func makeTestPNG(t *testing.T) (path string, data []byte) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	data = buf.Bytes()
	path = filepath.Join(t.TempDir(), "render.png")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, data
}

func TestMCPBridgeMirrorsToolsForwardsAndInlinesImages(t *testing.T) {
	sessionsIn(t)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defaultFolder := filepath.Join(t.TempDir(), "project")
	pngPath, pngBytes := makeTestPNG(t)

	viewSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"tab":    map[string]any{"type": "string"},
			"folder": map[string]any{"type": "string"},
			"cwd":    map[string]any{"type": "string"},
			"notes":  map[string]any{"type": "string"},
		},
	}
	tabsSchema := map[string]any{"type": "object", "properties": map[string]any{}}
	imageSchema := map[string]any{
		"type":     "object",
		"required": []any{"path"},
		"properties": map[string]any{
			"tab":    map[string]any{"type": "string"},
			"folder": map[string]any{"type": "string"},
			"cwd":    map[string]any{"type": "string"},
			"path":   map[string]any{"type": "string"},
		},
	}
	modelSchema := map[string]any{
		"type":     "object",
		"required": []any{"path"},
		"properties": map[string]any{
			"tab":    map[string]any{"type": "string"},
			"folder": map[string]any{"type": "string"},
			"cwd":    map[string]any{"type": "string"},
			"path":   map[string]any{"type": "string"},
		},
	}

	fakeTools := []mcp.Tool{
		{Name: ToolTabs, Description: "List open tabs", InputSchema: tabsSchema},
		{Name: scenraview.ToolView, Description: "Inspect view", InputSchema: viewSchema},
		{Name: scenraview.ToolImage, Description: "Render image", InputSchema: imageSchema},
		{Name: scenraview.ToolModel, Description: "Render model", InputSchema: modelSchema},
		{Name: offlineCheckTool, Description: "Remote check should be overridden", InputSchema: tabsSchema},
	}

	calls, _ := publishFakeControl(t, fakeTools, func(_ context.Context, name string, _ json.RawMessage) (string, bool) {
		switch name {
		case ToolTabs:
			return `[]`, false
		case scenraview.ToolView:
			return "ok view", false
		case scenraview.ToolImage:
			return "Rendered home.scenra (2×2 points, 2×2 pixels) to " + pngPath + ". Read this PNG file to inspect it.", false
		case scenraview.ToolModel:
			return "Rendered assets/mug.cad.yaml (front, 2×2 pixels) to " + pngPath + ". Read this PNG file to inspect it.\n\nSummary: kind: cad.", false
		case offlineCheckTool:
			return "remote check called", true
		default:
			return "unexpected tool", true
		}
	})

	cs, _ := connectBridge(t, &run{
		folder:   defaultFolder,
		timeout:  5 * time.Second,
		dev:      true,
		noLaunch: true,
		stderr:   &bytes.Buffer{},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	listRes, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	gotTools := map[string]*sdkmcp.Tool{}
	for _, tool := range listRes.Tools {
		gotTools[tool.Name] = tool
	}
	for _, want := range fakeTools {
		got, ok := gotTools[want.Name]
		if !ok {
			t.Fatalf("missing mirrored tool %q", want.Name)
		}
		if want.Name == offlineCheckTool {
			if got.Description == want.Description {
				t.Fatal("expected local offline check tool to take precedence over remote check")
			}
			continue
		}
		if got.Description != want.Description {
			t.Fatalf("tool %s description = %q, want %q", want.Name, got.Description, want.Description)
		}
		if !reflect.DeepEqual(got.InputSchema, want.InputSchema) {
			t.Fatalf("tool %s schema = %#v, want %#v", want.Name, got.InputSchema, want.InputSchema)
		}
	}

	// list_tabs must not receive injected folder or cwd.
	if _, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: ToolTabs, Arguments: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	last := (*calls)[len(*calls)-1]
	if _, hasFolder := last["folder"]; hasFolder {
		t.Fatalf("list_tabs unexpectedly received folder: %v", last)
	}
	if _, hasCwd := last["cwd"]; hasCwd {
		t.Fatalf("list_tabs unexpectedly received cwd: %v", last)
	}

	// get_view without tab or folder receives both defaultFolder and cwd.
	if _, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: scenraview.ToolView, Arguments: map[string]any{"notes": "none"}}); err != nil {
		t.Fatal(err)
	}
	last = (*calls)[len(*calls)-1]
	if last["folder"] != defaultFolder || last["cwd"] != wd || last["notes"] != "none" {
		t.Fatalf("get_view called with %v", last)
	}

	// get_view with tab must not inject defaultFolder.
	if _, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: scenraview.ToolView, Arguments: map[string]any{"tab": "tab-1"}}); err != nil {
		t.Fatal(err)
	}
	last = (*calls)[len(*calls)-1]
	if _, hasFolder := last["folder"]; hasFolder || last["tab"] != "tab-1" {
		t.Fatalf("get_view with tab called with %v", last)
	}

	// get_image returns ImageContent + TextContent with matching PNG bytes.
	imgRes, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: scenraview.ToolImage, Arguments: map[string]any{"path": "home.scenra"}})
	if err != nil {
		t.Fatal(err)
	}
	if imgRes.IsError || len(imgRes.Content) != 2 {
		t.Fatalf("get_image result = IsError:%v len:%d", imgRes.IsError, len(imgRes.Content))
	}
	imgBlock, ok := imgRes.Content[0].(*sdkmcp.ImageContent)
	if !ok || imgBlock.MIMEType != "image/png" || !bytes.Equal(imgBlock.Data, pngBytes) {
		t.Fatalf("get_image image block mismatch: ok=%v mime=%q len=%d", ok, imgBlock.MIMEType, len(imgBlock.Data))
	}
	txtBlock, ok := imgRes.Content[1].(*sdkmcp.TextContent)
	if !ok || !strings.Contains(txtBlock.Text, pngPath) {
		t.Fatalf("get_image text block mismatch: %#v", imgRes.Content[1])
	}

	// get_model also inlines ImageContent.
	modelRes, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: scenraview.ToolModel, Arguments: map[string]any{"path": "assets/mug.cad.yaml"}})
	if err != nil {
		t.Fatal(err)
	}
	if modelRes.IsError || len(modelRes.Content) != 2 {
		t.Fatalf("get_model result = IsError:%v len:%d", modelRes.IsError, len(modelRes.Content))
	}
	if _, ok := modelRes.Content[0].(*sdkmcp.ImageContent); !ok {
		t.Fatalf("get_model missing ImageContent: %#v", modelRes.Content[0])
	}

	// get_image with include_image=false returns text only and strips include_image before forwarding.
	textOnlyRes, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      scenraview.ToolImage,
		Arguments: map[string]any{"path": "home.scenra", "include_image": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	if textOnlyRes.IsError || len(textOnlyRes.Content) != 1 {
		t.Fatalf("get_image include_image=false result = IsError:%v len:%d", textOnlyRes.IsError, len(textOnlyRes.Content))
	}
	if _, ok := textOnlyRes.Content[0].(*sdkmcp.TextContent); !ok {
		t.Fatalf("expected TextContent only, got %#v", textOnlyRes.Content[0])
	}
	last = (*calls)[len(*calls)-1]
	if _, leaked := last["include_image"]; leaked {
		t.Fatalf("include_image leaked to Control: %v", last)
	}
}

func TestMCPBridgeReconnectsOnSessionRotation(t *testing.T) {
	sessionsIn(t)
	tools := []mcp.Tool{{
		Name:        scenraview.ToolView,
		Description: "Inspect view",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	}}

	_, stop1 := publishFakeControl(t, tools, func(context.Context, string, json.RawMessage) (string, bool) {
		return "from server 1", false
	})
	cs, _ := connectBridge(t, &run{
		timeout:  5 * time.Second,
		dev:      true,
		noLaunch: true,
		stderr:   &bytes.Buffer{},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res1, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: scenraview.ToolView, Arguments: map[string]any{}})
	if err != nil || res1.IsError {
		t.Fatalf("first call failed: res=%#v err=%v", res1, err)
	}
	if txt, ok := res1.Content[0].(*sdkmcp.TextContent); !ok || txt.Text != "from server 1" {
		t.Fatalf("first call text = %#v", res1.Content[0])
	}

	stop1()
	publishFakeControl(t, tools, func(context.Context, string, json.RawMessage) (string, bool) {
		return "from server 2", false
	})

	res2, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: scenraview.ToolView, Arguments: map[string]any{}})
	if err != nil || res2.IsError {
		t.Fatalf("second call after rotation failed: res=%#v err=%v", res2, err)
	}
	if txt, ok := res2.Content[0].(*sdkmcp.TextContent); !ok || txt.Text != "from server 2" {
		t.Fatalf("second call text = %#v", res2.Content[0])
	}
}

func TestMCPBridgeOfflineCheck(t *testing.T) {
	sessionsIn(t)
	dir := t.TempDir()
	goodFile := filepath.Join(dir, "good.scenra")
	badFile := filepath.Join(dir, "bad.scenra")
	if err := os.WriteFile(goodFile, []byte("design\ntext \"Hi\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cs, _ := connectBridge(t, &run{
		timeout:  5 * time.Second,
		dev:      true,
		noLaunch: true,
		stderr:   &bytes.Buffer{},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	listRes, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(listRes.Tools) != 1 || listRes.Tools[0].Name != offlineCheckTool {
		t.Fatalf("offline tools = %#v", listRes.Tools)
	}

	goodRes, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      offlineCheckTool,
		Arguments: map[string]any{"paths": []string{dir}},
	})
	if err != nil || goodRes.IsError {
		t.Fatalf("offline check good dir = IsError:%v err:%v content:%#v", goodRes.IsError, err, goodRes.Content)
	}
	if txt, ok := goodRes.Content[0].(*sdkmcp.TextContent); !ok || !strings.Contains(txt.Text, "No problems found.") {
		t.Fatalf("unexpected good check output: %#v", goodRes.Content)
	}

	if err := os.WriteFile(badFile, []byte("design\ntext \"x\" class=\"bg-nope\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	badRes, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      offlineCheckTool,
		Arguments: map[string]any{"path": badFile},
	})
	if err != nil || !badRes.IsError {
		t.Fatalf("offline check bad file = IsError:%v err:%v content:%#v", badRes.IsError, err, badRes.Content)
	}
	if txt, ok := badRes.Content[0].(*sdkmcp.TextContent); !ok || !strings.Contains(txt.Text, "bg-nope") {
		t.Fatalf("unexpected bad check output: %#v", badRes.Content)
	}
}

func TestRenderedImagePathFallbacks(t *testing.T) {
	if got := renderedImagePath("Rendered home.scenra (10×10 points) to /tmp/out.png. Read this PNG file to inspect it."); got != "/tmp/out.png" {
		t.Fatalf("RenderedPNG case = %q", got)
	}
	if got := renderedImagePath(`{"path":"/tmp/from json.jpg"}`); got != "/tmp/from json.jpg" {
		t.Fatalf("JSON fallback case = %q", got)
	}
	if got := renderedImagePath("Exported preview to /tmp/my folder/shot.jpeg for review"); got != "/tmp/my folder/shot.jpeg" {
		t.Fatalf("regex fallback case = %q", got)
	}
	if _, _, ok := readInlineImage("/tmp/example.svg"); ok {
		t.Fatal("svg must not be inlined")
	}
}

func TestMCPCommandUsage(t *testing.T) {
	if !isCommand([]string{"mcp"}) {
		t.Fatal("isCommand did not recognize mcp")
	}
	code, out, errOut := runCLI("help", "mcp")
	if code != ExitOK || !strings.Contains(out+errOut, "-folder") || !strings.Contains(out+errOut, "-no-launch") || !strings.Contains(out+errOut, "-timeout") || !strings.Contains(out+errOut, "-dev") {
		t.Fatalf("help mcp = %d %q %q", code, out, errOut)
	}
	if code, _, errOut := runCLI("mcp", "extra"); code != ExitUsage || !strings.Contains(errOut, "takes no arguments") {
		t.Fatalf("mcp extra = %d %q", code, errOut)
	}
}
