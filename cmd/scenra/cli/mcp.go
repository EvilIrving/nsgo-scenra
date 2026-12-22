package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nsgo-dev/nsgo/core"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/models"
	"github.com/nsgo-dev/nsgo-scenra/scenraview"
)

const (
	mcpServerVersion    = "0.7.0"
	offlineCheckTool    = "check"
	maxInlineImageBytes = 20 << 20
)

var renderedPathPattern = regexp.MustCompile(`(?i)\bto (/[^\r\n]+\.(?:png|jpe?g))`)

// controlTool mirrors a tool entry returned by the Control server's tools/list.
type controlTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema"`
}

// controlRPCError represents a JSON-RPC protocol/application error returned by Control over a healthy HTTP response.
type controlRPCError struct {
	method  string
	code    int
	message string
}

func (e *controlRPCError) Error() string {
	return fmt.Sprintf("%s: %s (%d)", e.method, e.message, e.code)
}

func isRPCError(err error) bool {
	var rpcErr *controlRPCError
	return errors.As(err, &rpcErr)
}

// mcp runs the stdio MCP bridge until stdin closes or the process is interrupted.
func (c *run) mcp(args []string) int {
	if len(args) > 0 {
		return c.failed(ExitUsage, "scenra mcp: takes no arguments")
	}
	if c.folder != "" {
		abs, err := filepath.Abs(c.folder)
		if err != nil {
			return c.failed(ExitUsage, "scenra mcp: "+err.Error())
		}
		c.folder = abs
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := serveMCP(ctx, c, &sdkmcp.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(c.stderr, "scenra mcp: "+err.Error())
		return ExitFailed
	}
	return ExitOK
}

// mcpBridge forwards MCP tool calls to the active Scenra Control session and serves offline checks locally.
type mcpBridge struct {
	r   *run
	srv *sdkmcp.Server

	mu        sync.Mutex
	active    Session
	hasActive bool
}

// serveMCP runs an MCP server over transport, mirroring Control's tools and always registering offline check.
func serveMCP(ctx context.Context, r *run, transport sdkmcp.Transport) error {
	srv := sdkmcp.NewServer(
		&sdkmcp.Implementation{Name: scenraview.ServerName, Version: mcpServerVersion},
		&sdkmcp.ServerOptions{
			Capabilities: &sdkmcp.ServerCapabilities{
				Tools: &sdkmcp.ToolCapabilities{ListChanged: true},
			},
		},
	)
	b := &mcpBridge{r: r, srv: srv}
	b.registerCheckTool()
	b.discoverOnStartup(ctx)
	return srv.Run(ctx, transport)
}

func (b *mcpBridge) dev() bool {
	return b.r.dev || core.App().Development
}

func (b *mcpBridge) perCallContext(parent context.Context) (context.Context, context.CancelFunc) {
	if b.r.timeout > 0 {
		return context.WithTimeout(parent, b.r.timeout)
	}
	return parent, func() {}
}

func (b *mcpBridge) getActive() (Session, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.active, b.hasActive
}

func (b *mcpBridge) setActive(s Session) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.active = s
	b.hasActive = true
}

func (b *mcpBridge) clearIfActive(failed Session) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hasActive && b.active.URL == failed.URL && b.active.Token == failed.Token {
		b.active = Session{}
		b.hasActive = false
	}
}

func (b *mcpBridge) discoverOnStartup(ctx context.Context) {
	probeCtx, cancel := b.perCallContext(ctx)
	s, tools, err := b.reachTools(probeCtx)
	cancel()
	if err == nil {
		b.setActive(s)
		b.registerTools(tools)
		return
	}
	if ctx.Err() != nil || b.r.noLaunch {
		return
	}
	err = b.launchAndPoll(ctx, func(pollCtx context.Context) error {
		pCtx, pCancel := b.perCallContext(pollCtx)
		defer pCancel()
		var listErr error
		s, tools, listErr = b.reachTools(pCtx)
		return listErr
	})
	if err != nil {
		if b.r.stderr != nil {
			fmt.Fprintln(b.r.stderr, "scenra mcp: "+err.Error())
		}
		return
	}
	b.setActive(s)
	b.registerTools(tools)
}

func (b *mcpBridge) registerCheckTool() {
	b.srv.AddTool(&sdkmcp.Tool{
		Name:        offlineCheckTool,
		Description: "Check Scenra files or project folders (including 3D model source files) for problems without needing a running Scenra window.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"paths": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Files or folders to check",
				},
				"path": map[string]any{
					"type":        "string",
					"description": "A single file or folder to check",
				},
			},
		},
	}, b.handleCheck)
}

func (b *mcpBridge) handleCheck(_ context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
	var args struct {
		Path  string   `json:"path"`
		Paths []string `json:"paths"`
	}
	if raw := bytes.TrimSpace(req.Params.Arguments); len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
		if err := json.Unmarshal(raw, &args); err != nil {
			return toolError("error: " + err.Error()), nil
		}
	}
	targets := make([]string, 0, len(args.Paths)+1)
	if args.Path != "" {
		targets = append(targets, args.Path)
	}
	targets = append(targets, args.Paths...)
	if len(targets) == 0 && b.r.folder != "" {
		targets = append(targets, b.r.folder)
	}
	if len(targets) == 0 {
		return toolError("error: check takes path or paths"), nil
	}

	kilnModels := models.New("")
	var out strings.Builder
	hasProblem := false
	for i, target := range targets {
		if i > 0 {
			out.WriteByte('\n')
		}
		if !filepath.IsAbs(target) && b.r.folder != "" {
			target = filepath.Join(b.r.folder, target)
		}
		text, found, err := scenraview.CheckedWith(target, scenraview.CheckOptions{Models: kilnModels})
		if err != nil {
			hasProblem = true
			out.WriteString("scenra check: " + err.Error() + "\n")
			continue
		}
		if found {
			hasProblem = true
		}
		out.WriteString(text)
	}
	return &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: out.String()}},
		IsError: hasProblem,
	}, nil
}

func (b *mcpBridge) registerTools(tools []controlTool) {
	for _, t := range tools {
		// Keep the in-process offline check tool so checking never blocks on the window.
		if t.Name == "" || t.Name == offlineCheckTool {
			continue
		}
		schema := t.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object"}
		}
		tool := t
		tool.InputSchema = schema
		b.srv.AddTool(&sdkmcp.Tool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: tool.InputSchema,
		}, func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			return b.handleForward(ctx, req, tool)
		})
	}
}

func (b *mcpBridge) handleForward(ctx context.Context, req *sdkmcp.CallToolRequest, tool controlTool) (*sdkmcp.CallToolResult, error) {
	forwarded, includeImage, err := b.prepareArgs(tool, req.Params.Arguments)
	if err != nil {
		return toolError("error: " + err.Error()), nil
	}
	callCtx, cancel := b.perCallContext(ctx)
	defer cancel()
	text, isError, err := b.callWithReconnect(callCtx, tool.Name, forwarded)
	if err != nil {
		return toolError("error: " + err.Error()), nil
	}
	if !isError && includeImage && (tool.Name == scenraview.ToolImage || tool.Name == scenraview.ToolModel) {
		if imgPath := renderedImagePath(text); imgPath != "" {
			if data, mime, ok := readInlineImage(imgPath); ok {
				return &sdkmcp.CallToolResult{
					Content: []sdkmcp.Content{
						&sdkmcp.ImageContent{Data: data, MIMEType: mime},
						&sdkmcp.TextContent{Text: text},
					},
					IsError: false,
				}, nil
			}
		}
	}
	return &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: text}},
		IsError: isError,
	}, nil
}

func (b *mcpBridge) prepareArgs(tool controlTool, raw json.RawMessage) (forwarded json.RawMessage, includeImage bool, err error) {
	includeImage = true
	trimmed := bytes.TrimSpace(raw)
	isImageTool := tool.Name == scenraview.ToolImage || tool.Name == scenraview.ToolModel
	acceptsFolder := schemaAccepts(tool.InputSchema, "folder")
	acceptsCwd := schemaAccepts(tool.InputSchema, "cwd")
	acceptsIncludeImage := schemaAccepts(tool.InputSchema, "include_image")

	if !isImageTool && !acceptsFolder && !acceptsCwd {
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			return json.RawMessage("{}"), includeImage, nil
		}
		return raw, includeImage, nil
	}

	args := map[string]json.RawMessage{}
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := json.Unmarshal(trimmed, &args); err != nil {
			return nil, false, errors.New("arguments must be a JSON object")
		}
	}

	dirty := false
	if isImageTool {
		if val, ok := args["include_image"]; ok {
			if t := bytes.TrimSpace(val); len(t) > 0 && !bytes.Equal(t, []byte("null")) {
				var bVal bool
				if err := json.Unmarshal(t, &bVal); err != nil {
					return nil, false, errors.New("include_image must be a boolean")
				}
				includeImage = bVal
			}
			if !acceptsIncludeImage {
				delete(args, "include_image")
				dirty = true
			}
		}
	}

	if acceptsFolder && b.r.folder != "" && !isJSONStringSet(args, "tab") && !isJSONStringSet(args, "folder") {
		encoded, err := json.Marshal(b.r.folder)
		if err != nil {
			return nil, false, err
		}
		args["folder"] = encoded
		dirty = true
	}

	if acceptsCwd && !isJSONStringSet(args, "cwd") {
		cwd := ""
		if wd, wdErr := os.Getwd(); wdErr == nil {
			cwd = wd
		} else if b.r.folder != "" {
			cwd = b.r.folder
		}
		if cwd != "" {
			encoded, err := json.Marshal(cwd)
			if err != nil {
				return nil, false, err
			}
			args["cwd"] = encoded
			dirty = true
		}
	}

	if !dirty {
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			return json.RawMessage("{}"), includeImage, nil
		}
		return raw, includeImage, nil
	}
	encoded, err := json.Marshal(args)
	if err != nil {
		return nil, false, err
	}
	return encoded, includeImage, nil
}

func (b *mcpBridge) callWithReconnect(ctx context.Context, name string, rawArgs json.RawMessage) (string, bool, error) {
	var failed Session
	if active, ok := b.getActive(); ok {
		text, refused, err := callControlTool(ctx, active, name, rawArgs)
		if err == nil || ctx.Err() != nil || isRPCError(err) {
			return text, refused, err
		}
		failed = active
	}

	text, refused, err := b.reachCall(ctx, name, rawArgs, failed)
	if err == nil || ctx.Err() != nil || isRPCError(err) {
		return text, refused, err
	}

	if !b.r.noLaunch {
		err = b.launchAndPoll(ctx, func(pollCtx context.Context) error {
			var callErr error
			text, refused, callErr = b.reachCall(pollCtx, name, rawArgs, Session{})
			return callErr
		})
		if err == nil || ctx.Err() != nil || isRPCError(err) {
			return text, refused, err
		}
	}

	if failed.URL != "" {
		b.clearIfActive(failed)
	}
	return "", false, err
}

func (b *mcpBridge) reachTools(ctx context.Context) (Session, []controlTool, error) {
	found, err := sessions(b.dev())
	if err != nil {
		return Session{}, nil, err
	}
	lastErr := errors.New("Scenra is not running")
	for _, s := range found {
		tools, e := listControlTools(ctx, s)
		switch {
		case e == nil:
			return s, tools, nil
		case ctx.Err() != nil:
			return Session{}, nil, ctx.Err()
		default:
			lastErr = fmt.Errorf("Scenra is not running, or did not answer: %w", e)
		}
	}
	return Session{}, nil, lastErr
}

func (b *mcpBridge) reachCall(ctx context.Context, name string, rawArgs json.RawMessage, skip Session) (string, bool, error) {
	found, err := sessions(b.dev())
	if err != nil {
		return "", false, err
	}
	lastErr := errors.New("Scenra is not running")
	for _, s := range found {
		if skip.URL != "" && s.URL == skip.URL && s.Token == skip.Token {
			continue
		}
		text, refused, e := callControlTool(ctx, s, name, rawArgs)
		switch {
		case e == nil:
			b.setActive(s)
			return text, refused, nil
		case isRPCError(e):
			b.setActive(s)
			return "", false, e
		case ctx.Err() != nil:
			return "", false, ctx.Err()
		default:
			lastErr = fmt.Errorf("Scenra is not running, or did not answer: %w", e)
		}
	}
	return "", false, lastErr
}

func (b *mcpBridge) launchAndPoll(ctx context.Context, try func(context.Context) error) error {
	running := AppRunning()
	if !running {
		if err := LaunchApp(false); err != nil {
			return fmt.Errorf("Scenra is not running, and did not start: %w", err)
		}
	}
	wait := time.NewTimer(launchWait)
	defer wait.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wait.C:
			if running {
				return errors.New("Scenra runs but does not answer the command line, as versions before 0.5.4 do; update it or quit it")
			}
			return fmt.Errorf("Scenra did not start within %s", launchWait)
		case <-tick.C:
			if err := try(ctx); err == nil || ctx.Err() != nil || isRPCError(err) {
				return err
			}
		}
	}
}

func listControlTools(ctx context.Context, s Session) ([]controlTool, error) {
	var res struct {
		Tools []controlTool `json:"tools"`
	}
	if err := postControl(ctx, s, "tools/list", map[string]any{}, &res); err != nil {
		return nil, err
	}
	return res.Tools, nil
}

func callControlTool(ctx context.Context, s Session, name string, rawArgs json.RawMessage) (string, bool, error) {
	if len(bytes.TrimSpace(rawArgs)) == 0 {
		rawArgs = json.RawMessage("{}")
	}
	params := struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}{
		Name:      name,
		Arguments: rawArgs,
	}
	var res struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := postControl(ctx, s, "tools/call", params, &res); err != nil {
		return "", false, err
	}
	var b strings.Builder
	for _, c := range res.Content {
		b.WriteString(c.Text)
	}
	return b.String(), res.IsError, nil
}

func postControl(ctx context.Context, s Session, method string, params, out any) error {
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return err
	}
	m := s.server()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, h := range m.Headers {
		req.Header.Set(k, h)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", method, res.Status)
	}
	var reply struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&reply); err != nil {
		return err
	}
	if reply.Error != nil {
		return &controlRPCError{method: method, code: reply.Error.Code, message: reply.Error.Message}
	}
	return json.Unmarshal(reply.Result, out)
}

func schemaAccepts(schema map[string]any, prop string) bool {
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return false
	}
	_, exists := props[prop]
	return exists
}

func isJSONStringSet(m map[string]json.RawMessage, key string) bool {
	raw, ok := m[key]
	if !ok {
		return false
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return s != ""
	}
	return true
}

func renderedImagePath(text string) string {
	if p := scenraview.RenderedPNG(text); p != "" {
		return p
	}
	var obj struct {
		Path string `json:"path"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(text)), &obj) == nil && obj.Path != "" {
		return obj.Path
	}
	if m := renderedPathPattern.FindStringSubmatch(text); len(m) == 2 {
		return m[1]
	}
	return ""
}

func readInlineImage(path string) (data []byte, mime string, ok bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		mime = "image/png"
	case ".jpg", ".jpeg":
		mime = "image/jpeg"
	default:
		return nil, "", false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxInlineImageBytes {
		return nil, "", false
	}
	data, err = os.ReadFile(path)
	if err != nil || len(data) == 0 || len(data) > maxInlineImageBytes {
		return nil, "", false
	}
	return data, mime, true
}

func toolError(text string) *sdkmcp.CallToolResult {
	return &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: text}},
		IsError: true,
	}
}
