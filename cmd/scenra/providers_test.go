package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo-agio/host"
	"github.com/nsgo-dev/nsgo-agio/quota"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func loadSavedProviders(t *testing.T, app *nsgotest.App) []modelProvider {
	t.Helper()
	raw, _ := app.Storage().GetItem(keyProviders)
	var out []modelProvider
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("unmarshal providers: %v", err)
		}
	}
	return out
}

func loadSavedPiProviders(t *testing.T, app *nsgotest.App) []piProvider {
	t.Helper()
	raw, _ := app.Storage().GetItem(keyPiProviders)
	var out []piProvider
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("unmarshal pi providers: %v", err)
		}
	}
	return out
}

// drawsIcon reports whether v or a view in it draws an icon.
func drawsIcon(v *nsgotest.View) bool {
	if v.Kind.String() == "canvas" {
		return true
	}
	return slices.ContainsFunc(v.Children, drawsIcon)
}

func TestSettingsProvidersAddAndRemove(t *testing.T) {
	home := t.TempDir()
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return root(cx, host.Options{Env: []string{}, Home: home, Tools: []agent.Tool{agent.Claude},
			Drivers: map[agent.Tool]agent.Driver{agent.Claude: fake{}}})
	}, nsgotest.Size(1280, 800), nsgotest.Storage(map[string]string{keyLanguage: "zh-Hans"}))

	app.Press("id:open-settings")
	app.WaitFor("text:语言", 5*time.Second)
	app.WaitFor("role:header 应用", 5*time.Second)
	app.WaitFor("role:header 助手", 5*time.Second)
	app.WaitFor("role:header 提供商", 5*time.Second)
	app.WaitFor("role:header 关于", 5*time.Second)
	app.WaitFor("text:未添加提供商", 5*time.Second)

	// Open the Add provider menu and verify brand marks are drawn.
	app.Press("role:button 添加提供商")
	for _, name := range []string{"Claude Code", "DeepSeek", "EveryAPI", "OpenAI 兼容"} {
		if !drawsIcon(app.Find("role:menuitem " + name)) {
			t.Fatalf("the add menu's %s has no mark", name)
		}
	}
	app.Press("role:menuitem Claude Code")
	app.WaitUntil(5*time.Second, func() bool {
		ps := loadSavedProviders(t, app)
		return len(ps) == 1 && ps[0].Agent == agent.Claude
	})
	app.WaitFor("id:remove-provider", 5*time.Second)
	app.WaitFor("id:settings-close", 5*time.Second)
	app.WaitFor("text:模型 · 1/1 已启用", 5*time.Second)
	app.Press("id:remove-provider")
	app.WaitUntil(5*time.Second, func() bool { return len(loadSavedProviders(t, app)) == 0 })

	// Add an OpenAI-compatible service and a custom model.
	app.Press("role:button 添加提供商")
	app.Press("role:menuitem OpenAI 兼容")
	app.WaitUntil(5*time.Second, func() bool { return len(loadSavedProviders(t, app)) == 1 })
	app.WaitFor("text:Base URL", 5*time.Second)
	app.Press("id:add-model")
	app.WaitUntil(5*time.Second, func() bool {
		ps := loadSavedProviders(t, app)
		return len(ps) == 1 && len(ps[0].Models) == 1
	})
	app.Press("id:remove-provider")
	app.WaitUntil(5*time.Second, func() bool { return len(loadSavedProviders(t, app)) == 0 })

	// Add EveryAPI preset: no Base URL field and starter gpt-image-2 model.
	app.Press("role:button 添加提供商")
	app.Press("role:menuitem EveryAPI")
	app.WaitUntil(5*time.Second, func() bool {
		ps := loadSavedProviders(t, app)
		return len(ps) == 1 && ps[0].Kind == everyapiKind && ps[0].url() == "https://api.everyapi.ai/v1" &&
			len(ps[0].Models) == 1 && ps[0].Models[0].Model == "gpt-image-2"
	})
	app.WaitFor("text:模型 · 1/1 已启用", 5*time.Second)
	if app.Exists("text:Base URL") {
		t.Fatal("EveryAPI showed a Base URL field")
	}
	app.Press("id:remove-provider")
	app.WaitUntil(5*time.Second, func() bool { return len(loadSavedProviders(t, app)) == 0 })
}

func TestFetchModelsUI(t *testing.T) {
	fail := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":{"message":"invalid key"}}`))
			return
		}
		w.Write([]byte(`{"data":[{"id":"gpt-5-mini"},{"id":"gpt-5.4"}]}`))
	}))
	defer server.Close()

	raw, _ := json.Marshal([]modelProvider{{ID: "p1", Name: "OpenRouter", BaseURL: server.URL + "/v1", APIKey: "sk-test"}})
	app := startApp(t, nsgotest.Storage(map[string]string{keyProviders: string(raw)}))
	app.Press("id:open-settings")
	app.Press("id:settings-nav-provider:p1")
	app.WaitFor("id:fetch-models", 5*time.Second)
	app.Press("id:fetch-models")
	app.WaitFor("text:Failed to fetch models: 401 Unauthorized: invalid key", 5*time.Second)

	fail = false
	app.Press("id:fetch-models")
	app.WaitUntil(5*time.Second, func() bool {
		ps := loadSavedProviders(t, app)
		return len(ps) == 1 && len(ps[0].Models) == 2
	})
	app.WaitFor("text:Models · 2/2 enabled", 5*time.Second)
	id := loadSavedProviders(t, app)[0].Models[0].ID
	app.Press("id:model-" + id)
	app.WaitUntil(5*time.Second, func() bool { return loadSavedProviders(t, app)[0].Models[0].Disabled })
	app.WaitFor("text:Models · 1/2 enabled", 5*time.Second)
}

func TestPiModelsOnPisPage(t *testing.T) {
	piDriver := fakePi{}
	home := t.TempDir()
	raw, _ := json.Marshal([]modelProvider{{ID: "pi", Agent: agent.Pi}})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return root(cx, host.Options{Env: []string{}, Home: home, Tools: []agent.Tool{agent.Pi},
			Drivers: map[agent.Tool]agent.Driver{agent.Pi: piDriver}})
	}, nsgotest.Size(1280, 800), nsgotest.Storage(map[string]string{keyProviders: string(raw)}))

	app.Press("id:open-settings")
	app.Press("id:settings-nav-provider:pi")
	app.WaitFor("text:pi's models.json", 5*time.Second)
	app.Press("id:add-pi-provider")
	app.WaitUntil(5*time.Second, func() bool { return len(loadSavedPiProviders(t, app)) == 1 })
	p := loadSavedPiProviders(t, app)[0]
	if p.API != piAPIs[0] {
		t.Fatalf("a new pi provider speaks %q", p.API)
	}
	app.WaitFor("id:add-pi-model-"+p.ID, 5*time.Second)
	app.Type("role:textbox Provider ID", "ollama")
	app.Press("id:add-pi-model-" + p.ID)
	app.WaitUntil(5*time.Second, func() bool { return len(loadSavedPiProviders(t, app)[0].Models) == 1 })
	app.Type("role:textbox Model ID", "qwen")
	app.Press("role:combobox API")
	app.Press("text:Anthropic Messages")
	app.WaitUntil(5*time.Second, func() bool {
		ps := loadSavedPiProviders(t, app)
		return len(ps) == 1 && ps[0].Name == "ollama" && ps[0].API == "anthropic-messages" && ps[0].Models[0].Model == "qwen"
	})
	app.Press("id:remove-pi-model-" + loadSavedPiProviders(t, app)[0].Models[0].ID)
	app.WaitUntil(5*time.Second, func() bool { return len(loadSavedPiProviders(t, app)[0].Models) == 0 })
	app.Press("id:remove-pi-provider-" + p.ID)
	app.WaitUntil(5*time.Second, func() bool { return len(loadSavedPiProviders(t, app)) == 0 })
}

type fakePi struct{}

func (fakePi) Tool() agent.Tool { return agent.Pi }
func (fakePi) Catalog(context.Context, string) (agent.Catalog, error) {
	return agent.Catalog{Model: "anthropic/opus", Models: []agent.Model{{Tool: agent.Pi, ID: "anthropic/opus", Name: "Opus", Provider: "anthropic"}}}, nil
}
func (fakePi) Start(agent.StartOptions, func(agent.Event), func(error)) (agent.Session, agent.Info, error) {
	return nil, agent.Info{}, context.Canceled
}
func (fakePi) History(string, string) ([]agent.Event, error) { return nil, nil }

func TestOnlyEnabledProvidersQuotasAreRead(t *testing.T) {
	var s providerPrefs
	for _, p := range quota.Providers {
		if quotaEnabled(s.allProviders(), p) {
			t.Fatalf("quota %s enabled with no providers", p)
		}
	}
	id := s.addAgent(agent.Claude)
	if !quotaEnabled(s.allProviders(), quota.Claude) {
		t.Fatal("Claude quota not enabled after adding Claude Code")
	}
	if quotaEnabled(s.allProviders(), quota.Codex) || quotaEnabled(s.allProviders(), quota.EveryAPI) {
		t.Fatal("unadded provider quota was enabled")
	}
	ds := s.addProvider(deepseekKind, "DeepSeek")
	s.editProvider(ds, func(p *modelProvider) { p.APIKey = "sk-ds" })
	if !quotaEnabled(s.allProviders(), quota.DeepSeek) || deepSeekAPIKey(s.allProviders()) != "sk-ds" {
		t.Fatal("DeepSeek quota or API key not resolved")
	}
	ea := s.addProvider(everyapiKind, "EveryAPI")
	if !quotaEnabled(s.allProviders(), quota.EveryAPI) {
		t.Fatal("EveryAPI quota not enabled after adding EveryAPI")
	}
	beforeKey := s.allProviders()
	s.editProvider(ea, func(p *modelProvider) { p.APIKey = "sk-ea" })
	if everyAPIKey(s.allProviders()) != "sk-ea" {
		t.Fatal("EveryAPI key not resolved")
	}
	if changed := changedQuotas(beforeKey, s.allProviders()); !slices.Equal(changed, []quota.Provider{quota.EveryAPI}) {
		t.Fatalf("changedQuotas on EveryAPI key edit = %v, want [everyapi]", changed)
	}
	var gotEnv []string
	reader := quotaReader(func() []modelProvider { return s.allProviders() }, func(_ context.Context, env []string, _ quota.Provider) (quota.Usage, error) {
		gotEnv = env
		return quota.Usage{}, nil
	})
	if _, err := reader(context.Background(), nil, quota.EveryAPI); err != nil {
		t.Fatalf("quotaReader(EveryAPI): %v", err)
	}
	if !slices.Contains(gotEnv, "EVERYAPI_API_KEY=sk-ea") {
		t.Fatalf("quotaReader env = %v, want EVERYAPI_API_KEY=sk-ea", gotEnv)
	}
	before := s.allProviders()
	s.removeAgent(id)
	s.removeProvider(ea)
	changed := changedQuotas(before, s.allProviders())
	if !slices.Contains(changed, quota.Claude) || !slices.Contains(changed, quota.EveryAPI) {
		t.Fatalf("changedQuotas = %v, want Claude and EveryAPI", changed)
	}
}

func TestBuiltinProviderConfigs(t *testing.T) {
	var s providerPrefs
	p1 := s.addAgent(agent.Builtin)
	p2 := s.addAgent(agent.Builtin)
	if p1 == p2 {
		t.Fatal("builtin agent could not be added twice")
	}
	s.editProvider(p1, func(p *modelProvider) {
		p.Name = "Local"
		p.BaseURL = "http://localhost:11434/v1"
		p.APIKey = "k1"
	})
	m1 := s.addProviderModel(p1)
	s.editProviderModel(p1, m1, func(m *providerModel) { m.Model = "qwen3"; m.Name = "Qwen 3" })
	m2 := s.addProviderModel(p1)
	s.editProviderModel(p1, m2, func(m *providerModel) { m.Model = "disabled"; m.Disabled = true })

	configs := s.builtinModelConfigs()
	if len(configs) != 1 || configs[0].Name != "Qwen 3" || configs[0].Provider != "Local" || configs[0].Model != "qwen3" {
		t.Fatalf("builtinModelConfigs = %+v", configs)
	}
}

type fakeGatewayDriver struct {
	models []agent.Model
}

func (d fakeGatewayDriver) Tool() agent.Tool { return agent.Claude }
func (d fakeGatewayDriver) Catalog(context.Context, string) (agent.Catalog, error) {
	all := append([]agent.Model{{Tool: agent.Claude, ID: "opus", Name: "Opus", Provider: "Anthropic"}}, d.models...)
	return agent.Catalog{Model: "opus", Models: all}, nil
}
func (d fakeGatewayDriver) Start(agent.StartOptions, func(agent.Event), func(error)) (agent.Session, agent.Info, error) {
	return nil, agent.Info{}, context.Canceled
}
func (d fakeGatewayDriver) History(string, string) ([]agent.Event, error) { return nil, nil }

func TestProviderSwitchTurnsAllItsModelsOnOrOff(t *testing.T) {
	home := t.TempDir()
	raw, _ := json.Marshal([]modelProvider{
		{ID: "a1", Agent: agent.Claude},
		{ID: "s1", Name: "Service", Models: []providerModel{{ID: "m1", Model: "one"}, {ID: "m2", Model: "two", Disabled: true}}},
	})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return root(cx, host.Options{Env: []string{}, Home: home, Tools: []agent.Tool{agent.Claude},
			Drivers: map[agent.Tool]agent.Driver{agent.Claude: fake{}}})
	}, nsgotest.Size(1280, 800), nsgotest.Storage(map[string]string{keyLanguage: "zh-Hans", keyProviders: string(raw)}))

	modelsOn := func() []bool {
		var on []bool
		for _, p := range loadSavedProviders(t, app) {
			if p.Agent == "" {
				for _, mo := range p.Models {
					on = append(on, !mo.Disabled)
				}
			}
		}
		return on
	}
	faded := func(id string) bool {
		parts := app.Find("id:settings-nav-" + providerCategory(id)).Children
		return len(parts) == 2 && parts[0].Style.Opacity < 1 && parts[1].Style.Opacity < 1
	}

	app.Press("id:open-settings")
	app.Press("id:settings-nav-provider:s1")
	app.WaitFor("id:provider-models", 5*time.Second)
	app.Press("id:provider-models")
	app.WaitUntil(5*time.Second, func() bool { return slices.Equal(modelsOn(), []bool{false, false}) })
	app.WaitUntil(5*time.Second, func() bool { return faded("s1") })
	app.Press("id:provider-models")
	app.WaitUntil(5*time.Second, func() bool { return slices.Equal(modelsOn(), []bool{true, true}) })
	app.WaitUntil(5*time.Second, func() bool { return !faded("s1") })

	app.Press("id:settings-nav-provider:a1")
	app.WaitFor("text:模型 · 1/1 已启用", 5*time.Second)
	app.Press("id:provider-models")
	app.WaitFor("text:模型 · 0/1 已启用", 5*time.Second)
	app.WaitUntil(5*time.Second, func() bool { return faded("a1") })
	app.Press("id:provider-models")
	app.WaitFor("text:模型 · 1/1 已启用", 5*time.Second)
	app.WaitUntil(5*time.Second, func() bool { return !faded("a1") })
}

func TestEditingModelsKeepsThePage(t *testing.T) {
	var models []providerModel
	for i := range 12 {
		models = append(models, providerModel{ID: fmt.Sprint("m", i), Model: fmt.Sprint("model-", i), Fetched: true})
	}
	raw, _ := json.Marshal([]modelProvider{{ID: "s1", Name: "Service", Models: models}})
	app := startApp(t, nsgotest.Storage(map[string]string{keyLanguage: "zh-Hans", keyProviders: string(raw)}))
	offset := func() float32 {
		for v := app.Find("id:remove-model-m5").Parent; v != nil; v = v.Parent {
			if v.Kind == nsgotest.KindScroll {
				return float32(v.Offset.Y)
			}
		}
		t.Fatal("the models do not scroll")
		return 0
	}
	app.Press("id:open-settings")
	app.Press("id:settings-nav-provider:s1")
	app.WaitFor("id:remove-model-m11", 5*time.Second)
	app.ScrollIntoView("id:remove-model-m8")
	before := offset()
	if before <= 0 {
		t.Fatalf("the page did not scroll: %v", before)
	}
	app.Press("id:remove-model-m10")
	app.WaitUntil(5*time.Second, func() bool { return len(loadSavedProviders(t, app)[0].Models) == 11 })
	app.WaitFor("text:模型 · 11/11 已启用", 5*time.Second)
	app.Press("id:model-m5")
	app.WaitFor("text:模型 · 10/11 已启用", 5*time.Second)
	if got := offset(); got != before {
		t.Fatalf("the page moved from %v to %v", before, got)
	}
	if app.Exists("id:remove-model-m10") {
		t.Fatal("the removed model's row stays")
	}
}

func TestGatewayModelsFollowTheEveryAPIProvider(t *testing.T) {
	home := t.TempDir()
	gateway := []agent.Model{
		{Tool: agent.Claude, ID: "claude-everyapi-kimi-k3-1", Name: "everyapi/kimi-k3", Provider: everyapiKind},
		{Tool: agent.Claude, ID: "claude-everyapi-glm-5.3-2", Name: "everyapi/glm-5.3", Provider: everyapiKind},
	}
	raw, _ := json.Marshal([]modelProvider{
		{ID: "a1", Agent: agent.Claude},
		{ID: "e1", Kind: everyapiKind, Name: "EveryAPI", Models: []providerModel{
			{ID: "k", Model: "kimi-k3", Fetched: true},
			{ID: "g", Model: "glm-5.3", Fetched: true},
		}},
	})
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return root(cx, host.Options{Env: []string{}, Home: home, Tools: []agent.Tool{agent.Claude},
			Drivers: map[agent.Tool]agent.Driver{agent.Claude: fakeGatewayDriver{models: gateway}}})
	}, nsgotest.Size(1280, 800), nsgotest.Storage(map[string]string{keyLanguage: "zh-Hans", keyProviders: string(raw)}))

	disabled := func(id string) bool {
		v, _ := app.Storage().GetItem(keyDisabledModels)
		return slices.Contains(strings.Split(v, "\n"), agent.Key(agent.Claude, id))
	}
	app.Press("id:open-settings")
	app.Press("id:settings-nav-provider:a1")
	app.WaitFor("text:模型 · 3/3 已启用", 5*time.Second)

	app.Press("id:settings-nav-provider:e1")
	app.Press("id:remove-model-g")
	app.WaitUntil(5*time.Second, func() bool {
		return disabled("claude-everyapi-glm-5.3-2") && !disabled("claude-everyapi-kimi-k3-1")
	})
	app.Press("id:model-k")
	app.WaitUntil(5*time.Second, func() bool {
		return disabled("claude-everyapi-kimi-k3-1") && !disabled("opus")
	})
	app.Press("id:model-k")
	app.WaitUntil(5*time.Second, func() bool {
		return !disabled("claude-everyapi-kimi-k3-1")
	})
}
