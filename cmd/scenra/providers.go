package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	agio "github.com/nsgo-dev/nsgo-agio"
	"github.com/nsgo-dev/nsgo-agio/agent"
	"github.com/nsgo-dev/nsgo-agio/agent/builtin"
	"github.com/nsgo-dev/nsgo-agio/chatview"
	"github.com/nsgo-dev/nsgo-agio/naming"
	"github.com/nsgo-dev/nsgo-agio/quota"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"

	"github.com/nsgo-dev/nsgo-scenra/cmd/scenra/locales"
)

// The storage keys of the added providers, Pi's custom providers and the
// naming model choices.
const (
	keyProviders      = "agents.providers"
	keyPiProviders    = "agents.pi"
	keyNamingModelRef = "naming.modelRef"
	keyTitleLanguage  = "naming.titleLanguage"
	keyNamingEffort   = "naming.effort"
)

// Legacy naming keys from releases before providers unified naming services.
const (
	keyLegacyNamingURL   = "naming.baseURL"
	keyLegacyNamingKey   = "naming.apiKey"
	keyLegacyNamingModel = "naming.model"
)

// modelProvider is a provider the user added: a coding agent such as
// Claude Code, whose models and state the host keeps, the built-in agent,
// which configures its own OpenAI-compatible URL, API key and models
// directly, or an OpenAI-compatible model service, of which DeepSeek and
// EveryAPI are kinds with their URLs set. Only the services' models name
// conversations. IDs are stable local identities, not display names or
// remote model IDs. Text keeps its spacing while edited and is trimmed
// only when used.
type modelProvider struct {
	ID string `json:"id"`
	// Agent is the coding agent this provider is, empty for a service.
	Agent agent.Tool `json:"agent,omitempty"`
	// Kind is a service's: empty for any OpenAI-compatible one, or one of
	// serviceKinds.
	Kind    string          `json:"kind,omitempty"`
	Name    string          `json:"name,omitempty"`
	BaseURL string          `json:"base_url,omitempty"`
	APIKey  string          `json:"api_key,omitempty"`
	Models  []providerModel `json:"models,omitempty"`
}

// providerModel is a service's or built-in agent's model: Model is its
// remote ID and Name what it shows as, the ID when empty. Fetched ones
// came from the service's list and keep its ID; the others the user wrote.
type providerModel struct {
	ID       string `json:"id"`
	Model    string `json:"model,omitempty"`
	Name     string `json:"name,omitempty"`
	Fetched  bool   `json:"fetched,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

// modelReference names a provider's model by their IDs.
type modelReference struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

const (
	deepseekKind = "deepseek"
	everyapiKind = "everyapi"
)

// serviceKind is a kind of service at a URL of its own, starting with
// models before the user fetches the list.
type serviceKind struct {
	kind, name, baseURL string
	models              []string
}

// serviceKinds are the kinds of service the Providers menu adds by name,
// before any OpenAI-compatible one.
var serviceKinds = []serviceKind{
	{kind: deepseekKind, name: "DeepSeek", baseURL: "https://api.deepseek.com", models: []string{"deepseek-chat", "deepseek-reasoner"}},
	{kind: everyapiKind, name: "EveryAPI", baseURL: "https://api.everyapi.ai/v1", models: []string{"gpt-image-2"}},
}

func kindOf(kind string) (serviceKind, bool) {
	for _, k := range serviceKinds {
		if k.kind == kind {
			return k, true
		}
	}
	return serviceKind{}, false
}

// url is the base URL the service is reached at.
func (p modelProvider) url() string {
	if k, ok := kindOf(p.Kind); ok {
		return k.baseURL
	}
	if u := strings.TrimSpace(p.BaseURL); u != "" {
		return u
	}
	return naming.DefaultBaseURL
}

// endpoint is the base URL and API key requests use. EveryAPI's are those
// of the gateway the everyapi CLI signed in to and the relay key it keeps,
// read from disk, so call it off the UI thread.
func (p modelProvider) endpoint() (baseURL, apiKey string) {
	baseURL, apiKey = p.url(), strings.TrimSpace(p.APIKey)
	if p.Kind == everyapiKind {
		home, _ := os.UserHomeDir()
		cliBase, cliKey := quota.Source{Home: home, Env: os.Environ()}.EveryAPIRelay()
		baseURL = cliBase
		if apiKey == "" {
			apiKey = cliKey
		}
	}
	return baseURL, apiKey
}

// label is what the model shows as.
func (m providerModel) label() string {
	if name := strings.TrimSpace(m.Name); name != "" {
		return name
	}
	return strings.TrimSpace(m.Model)
}

// providerPrefs holds the added providers, Pi's custom providers and the
// conversation naming choices.
type providerPrefs struct {
	Providers     []modelProvider
	Pi            []piProvider
	NamingModel   modelReference
	NamingEffort  string
	TitleLanguage string
}

// addedAgents are the coding agents added as providers, the only ones the
// host looks for and offers.
func (s providerPrefs) addedAgents() []agent.Tool {
	var tools []agent.Tool
	for _, p := range s.Providers {
		if p.Agent != "" && !slices.Contains(tools, p.Agent) {
			tools = append(tools, p.Agent)
		}
	}
	return tools
}

// disabledAgents are the host's tools not added as providers.
func (s providerPrefs) disabledAgents() []agent.Tool {
	added := s.addedAgents()
	var off []agent.Tool
	for _, tool := range agent.Tools {
		if !slices.Contains(added, tool) {
			off = append(off, tool)
		}
	}
	return off
}

// agents are the providers that are coding agents, in the order added.
func (s providerPrefs) agents() []modelProvider {
	var out []modelProvider
	for _, p := range s.Providers {
		if p.Agent != "" {
			out = append(out, p)
		}
	}
	return out
}

// services are the providers that are model services, in the order added.
func (s providerPrefs) services() []modelProvider {
	var out []modelProvider
	for _, p := range s.Providers {
		if p.Agent == "" {
			out = append(out, p)
		}
	}
	return out
}

// allProviders are the added agents, then the added services.
func (s providerPrefs) allProviders() []modelProvider {
	return append(s.agents(), s.services()...)
}

// providerModel returns the service and model ref names, if both remain
// and the model is turned on.
func (s providerPrefs) providerModel(ref modelReference) (modelProvider, providerModel, bool) {
	for _, p := range s.Providers {
		if p.ID != ref.Provider || p.Agent != "" {
			continue
		}
		for _, m := range p.Models {
			if m.ID == ref.Model && !m.Disabled {
				return p, m, true
			}
		}
	}
	return modelProvider{}, providerModel{}, false
}

// builtinModelConfigs returns the enabled models configured across all
// built-in agent providers.
func (s providerPrefs) builtinModelConfigs() []builtin.ModelConfig {
	var out []builtin.ModelConfig
	for _, p := range s.Providers {
		if p.Agent != agent.Builtin {
			continue
		}
		provider := strings.TrimSpace(p.Name)
		for _, pm := range p.Models {
			if pm.Disabled {
				continue
			}
			modelName := strings.TrimSpace(pm.Model)
			if modelName == "" {
				continue
			}
			out = append(out, builtin.ModelConfig{
				ID:       p.ID + "/" + pm.ID,
				Name:     pm.label(),
				Provider: provider,
				BaseURL:  p.url(),
				APIKey:   p.APIKey,
				Model:    modelName,
				Images:   true,
			})
		}
	}
	return out
}

// builtinCatalogSignature summarizes the built-in agent's visible catalog so
// edits to unrelated fields (like Base URL or API keys) do not re-trigger
// discovery.
func (s providerPrefs) builtinCatalogSignature() string {
	var b strings.Builder
	for _, mc := range s.builtinModelConfigs() {
		fmt.Fprintf(&b, "%s|%s|%s;", mc.ID, mc.Name, mc.Provider)
	}
	return b.String()
}

const (
	providerCategoryPrefix = "provider:"
	// noProvidersCategory stands in for the providers until one is added.
	noProvidersCategory = "providers"
)

func providerCategory(id string) string { return providerCategoryPrefix + id }

// addAgent adds a coding agent, once per CLI agent or any number of times
// for the built-in agent.
func (s *providerPrefs) addAgent(tool agent.Tool) string {
	if tool != agent.Builtin {
		for _, p := range s.Providers {
			if p.Agent == tool {
				return p.ID
			}
		}
	}
	id := newID()
	s.Providers = append(slices.Clone(s.Providers), modelProvider{ID: id, Agent: tool})
	return id
}

// removeAgent removes the agent added as the provider id.
func (s *providerPrefs) removeAgent(id string) {
	s.Providers = slices.DeleteFunc(slices.Clone(s.Providers), func(p modelProvider) bool { return p.ID == id })
}

// editProvider copies both slice levels before editing, as the settings'
// copies share them.
func (s *providerPrefs) editProvider(id string, edit func(*modelProvider)) {
	providers := slices.Clone(s.Providers)
	for i := range providers {
		if providers[i].ID == id {
			providers[i].Models = slices.Clone(providers[i].Models)
			edit(&providers[i])
			s.Providers = providers
			return
		}
	}
}

// editProviderModel edits one of a service's models.
func (s *providerPrefs) editProviderModel(provider, model string, edit func(*providerModel)) {
	s.editProvider(provider, func(p *modelProvider) {
		for i := range p.Models {
			if p.Models[i].ID == model {
				edit(&p.Models[i])
			}
		}
	})
}

// addProvider adds a service of kind, which one of serviceKinds starts
// with its models.
func (s *providerPrefs) addProvider(kind, name string) string {
	p := modelProvider{ID: newID(), Kind: kind, Name: name}
	if k, ok := kindOf(kind); ok {
		for _, model := range k.models {
			p.Models = append(p.Models, providerModel{ID: newID(), Model: model, Fetched: true})
		}
	}
	s.Providers = append(slices.Clone(s.Providers), p)
	return p.ID
}

func (s *providerPrefs) removeProvider(id string) {
	s.Providers = slices.DeleteFunc(slices.Clone(s.Providers), func(p modelProvider) bool { return p.ID == id })
	if s.NamingModel.Provider == id {
		s.NamingModel = modelReference{}
	}
}

// addProviderModel adds a model the user writes to the service id,
// answering the model's ID.
func (s *providerPrefs) addProviderModel(id string) string {
	model := newID()
	s.editProvider(id, func(p *modelProvider) {
		p.Models = append(p.Models, providerModel{ID: model})
	})
	return model
}

// fetchedModels replaces the models a service listed before with those it
// lists now: those still listed keep their names and switches, new ones
// follow turned on, and the user's own stay after them all.
func (s *providerPrefs) fetchedModels(id string, models []string) {
	var dropped []string
	s.editProvider(id, func(p *modelProvider) {
		var kept, added, custom []providerModel
		for _, m := range p.Models {
			switch {
			case !m.Fetched:
				custom = append(custom, m)
			case slices.Contains(models, strings.TrimSpace(m.Model)):
				kept = append(kept, m)
			default:
				dropped = append(dropped, m.ID)
			}
		}
		for _, model := range models {
			if !slices.ContainsFunc(append(kept, added...), func(m providerModel) bool { return strings.TrimSpace(m.Model) == model }) {
				added = append(added, providerModel{ID: newID(), Model: model, Fetched: true})
			}
		}
		p.Models = slices.Concat(kept, added, custom)
	})
	for _, model := range dropped {
		s.forgetModel(id, model)
	}
}

// forgetModel turns the choices of a model gone back to none.
func (s *providerPrefs) forgetModel(provider, model string) {
	ref := modelReference{Provider: provider, Model: model}
	if s.NamingModel == ref {
		s.NamingModel = modelReference{}
	}
}

func (s *providerPrefs) removeProviderModel(provider, model string) {
	s.editProvider(provider, func(p *modelProvider) {
		p.Models = slices.DeleteFunc(p.Models, func(m providerModel) bool { return m.ID == model })
	})
	s.forgetModel(provider, model)
}

// prefsStore keeps providerPrefs in NSGo's storage and coordinates changes
// with the host, Pi's configuration, quotas and the settings dialog.
type prefsStore struct {
	cx       *core.Scope
	st       core.Storage
	category *core.Signal[string]
	model    *chatview.Model
	// setQuotas names the accounts whose limits the backend reads, nil
	// when it reads none.
	setQuotas func([]quota.Provider)
	discover  func()
	piSync    func(before, after providerPrefs)
	onChange  func()

	mu sync.Mutex
	s  providerPrefs
	// rev counts changes made here, which reactive controls follow.
	rev *core.Signal[int]
	// fetching are the services whose models are being fetched, and
	// fetchFailed why fetching failed, by provider ID, until they fetch
	// again.
	fetching    map[string]bool
	fetchFailed map[string]string
	// legacyKeyEdited tracks whether the user edited a migrated provider's
	// API key before the secure store returned it.
	legacyProvider  string
	legacyKeyEdited bool
	legacyKeyLoaded *core.Signal[bool]
}

func newPrefsStore(cx *core.Scope, category *core.Signal[string]) *prefsStore {
	st := cx.Storage()
	p := &prefsStore{
		cx:              cx,
		st:              st,
		category:        category,
		rev:             core.NewSignal(cx, 0),
		fetching:        map[string]bool{},
		fetchFailed:     map[string]string{},
		legacyKeyLoaded: core.NewSignal(cx, true),
	}
	p.load()
	return p
}

func (p *prefsStore) load() {
	var s providerPrefs
	rawProviders, hasProviders := p.st.GetItem(keyProviders)
	if hasProviders && rawProviders != "" {
		_ = json.Unmarshal([]byte(rawProviders), &s.Providers)
	}
	if rawPi, ok := p.st.GetItem(keyPiProviders); ok && rawPi != "" {
		_ = json.Unmarshal([]byte(rawPi), &s.Pi)
	}
	if rawRef, ok := p.st.GetItem(keyNamingModelRef); ok && rawRef != "" {
		_ = json.Unmarshal([]byte(rawRef), &s.NamingModel)
	}
	s.NamingEffort, _ = p.st.GetItem(keyNamingEffort)
	s.TitleLanguage, _ = p.st.GetItem(keyTitleLanguage)

	// Migrate a legacy standalone naming configuration into a service
	// provider once, before providers have been saved.
	var migrateSecretID string
	if !hasProviders {
		if legacyModel, _ := p.st.GetItem(keyLegacyNamingModel); strings.TrimSpace(legacyModel) != "" {
			legacyURL, _ := p.st.GetItem(keyLegacyNamingURL)
			legacyKey, hasPlainKey := p.st.GetItem(keyLegacyNamingKey)
			pid := newID()
			mid := newID()
			s.Providers = []modelProvider{{
				ID:      pid,
				Name:    locales.For(p.cx).ProviderType(),
				BaseURL: strings.TrimSpace(legacyURL),
				APIKey:  strings.TrimSpace(legacyKey),
				Models:  []providerModel{{ID: mid, Model: strings.TrimSpace(legacyModel)}},
			}}
			s.NamingModel = modelReference{Provider: pid, Model: mid}
			if hasPlainKey {
				p.st.RemoveItem(keyLegacyNamingKey)
			} else {
				migrateSecretID = pid
			}
			p.st.RemoveItem(keyLegacyNamingURL)
			p.st.RemoveItem(keyLegacyNamingModel)
		}
	}

	p.s = s
	if !hasProviders && len(s.Providers) > 0 {
		p.save(s)
	}
	if migrateSecretID != "" {
		p.legacyProvider = migrateSecretID
		p.legacyKeyLoaded.Set(false)
		secrets := p.cx.Secrets()
		go func() {
			key, ok, err := secrets.Get(keyLegacyNamingKey)
			p.cx.Post(func() {
				if err == nil && ok && strings.TrimSpace(key) != "" && !p.legacyKeyEdited {
					p.change(func(s *providerPrefs) {
						s.editProvider(migrateSecretID, func(pr *modelProvider) {
							if pr.APIKey == "" {
								pr.APIKey = strings.TrimSpace(key)
							}
						})
					})
				}
				p.legacyKeyLoaded.Set(true)
			})
		}()
	}
}

func (p *prefsStore) save(s providerPrefs) {
	if data, err := json.Marshal(s.Providers); err == nil {
		p.st.SetItem(keyProviders, string(data))
	}
	if len(s.Pi) == 0 {
		p.st.RemoveItem(keyPiProviders)
	} else if data, err := json.Marshal(s.Pi); err == nil {
		p.st.SetItem(keyPiProviders, string(data))
	}
	if s.NamingModel == (modelReference{}) {
		p.st.RemoveItem(keyNamingModelRef)
	} else if data, err := json.Marshal(s.NamingModel); err == nil {
		p.st.SetItem(keyNamingModelRef, string(data))
	}
	if s.NamingEffort == "" {
		p.st.RemoveItem(keyNamingEffort)
	} else {
		p.st.SetItem(keyNamingEffort, s.NamingEffort)
	}
	if s.TitleLanguage == "" {
		p.st.RemoveItem(keyTitleLanguage)
	} else {
		p.st.SetItem(keyTitleLanguage, s.TitleLanguage)
	}
}

// get returns a snapshot of the settings, safe from any goroutine.
func (p *prefsStore) get() providerPrefs {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.s
}

// read returns the settings in a reactive binding, following changes.
func (p *prefsStore) read() providerPrefs {
	p.rev.Get()
	return p.get()
}

// change edits the settings, saving them, and updates dependent views and
// backend state.
func (p *prefsStore) change(fn func(s *providerPrefs)) {
	p.mu.Lock()
	before := p.s
	fn(&p.s)
	after := p.s
	p.mu.Unlock()
	p.save(after)
	p.rev.Update(func(n int) int { return n + 1 })
	if p.onChange != nil {
		p.onChange()
	}
	if p.piSync != nil && piChanged(before, after) {
		p.piSync(before, after)
	}
	if p.discover != nil && before.builtinCatalogSignature() != after.builtinCatalogSignature() {
		p.discover()
	}
	p.refreshQuotas(enabledQuotas(after.allProviders()), changedQuotas(before.allProviders(), after.allProviders()))
}

// refreshQuotas has the backend read only the enabled accounts, and the
// changed ones again now.
func (p *prefsStore) refreshQuotas(enabled, providers []quota.Provider) {
	if p.model == nil || len(providers) == 0 {
		return
	}
	if p.setQuotas != nil {
		p.setQuotas(enabled)
	}
	p.model.Do(func(b agio.Backend) error {
		for _, qp := range providers {
			b.RefreshQuota(qp)
		}
		return nil
	}, nil)
}

func (p *prefsStore) quotaEnabled(qp quota.Provider) bool {
	return quotaEnabled(p.read().allProviders(), qp)
}

func (p *prefsStore) providerName(cx *core.Scope, pr modelProvider) string {
	if pr.Agent != "" && pr.Agent != agent.Builtin {
		return pr.Agent.Name()
	}
	if name := strings.TrimSpace(pr.Name); name != "" {
		return name
	}
	if pr.Agent == agent.Builtin {
		return pr.Agent.Name()
	}
	return locales.For(cx).ProviderUnnamed()
}

func (p *prefsStore) providerMark(cx *core.Scope, pr modelProvider) func() *core.SVG {
	switch {
	case pr.Agent != "":
		return chatview.ToolIcon(cx, pr.Agent)
	case pr.Kind == deepseekKind:
		return chatview.DeepSeekIcon()
	case pr.Kind == everyapiKind:
		return chatview.EveryAPIIcon()
	}
	return lucide.Cloud
}

// showSettingsPage goes to a page of the settings.
func (p *prefsStore) showSettingsPage(category string) { p.category.Set(category) }

// providerPage returns the provider whose page the settings show.
func (p *prefsStore) providerPage() (modelProvider, bool) {
	id, ok := strings.CutPrefix(p.category.Get(), providerCategoryPrefix)
	if !ok {
		return modelProvider{}, false
	}
	for _, pr := range p.read().allProviders() {
		if pr.ID == id {
			return pr, true
		}
	}
	return modelProvider{}, false
}

// providerCategories give each provider a page under Providers, the added
// agents first, then the model services, each in the order they were added,
// or a note in the sidebar that none is added yet; the section's heading
// adds them.
func (p *prefsStore) providerCategories(cx *core.Scope) []ui.SettingsCategory {
	tr := locales.For(cx)
	section := tr.SettingsProviders()
	providers := p.get().allProviders()
	if len(providers) == 0 {
		return []ui.SettingsCategory{{
			ID: noProvidersCategory, Title: tr.ProviderEmpty(), Section: section,
			Placeholder: core.Func(func(cx *core.Scope) core.Node {
				t := ui.Text(tr.ProviderEmpty(), 11.375, ui.Regular, ui.ColorsOf(cx).Muted)
				t.Style = t.Style.Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)})
				return t
			}),
		}}
	}
	if core.Untracked(cx, p.category.Get) == noProvidersCategory {
		p.showSettingsPage(providerCategory(providers[0].ID))
	}
	var categories []ui.SettingsCategory
	for _, pr := range providers {
		c := ui.SettingsCategory{
			ID: providerCategory(pr.ID), Title: p.providerName(cx, pr), Section: section, Icon: p.providerMark(cx, pr),
			Dimmed: func() bool { return p.providerOff(pr.ID) },
		}
		switch {
		case pr.Agent == agent.Builtin:
			c.Groups = p.providerGroups(cx, pr)
		case pr.Agent != "":
			c.Groups = chatview.AgentGroups(cx, p.model, pr.Agent)
			if pr.Agent == agent.Pi {
				// The Pi models settings come before the models pi lists.
				c.Groups = slices.Concat(c.Groups[:1], p.piGroups(cx), c.Groups[1:])
			}
		default:
			c.Groups = p.providerGroups(cx, pr)
		}
		categories = append(categories, c)
	}
	return categories
}

// sectionActions add a provider from its section's heading.
func (p *prefsStore) sectionActions(cx *core.Scope, section string) core.Node {
	if section == locales.For(cx).SettingsProviders() {
		return p.addProviderButton(cx)
	}
	return nil
}

// headerActions end a provider's page's title with its bulk model toggle
// and removal. The title is not built again as the page changes, so it
// follows the page shown.
func (p *prefsStore) headerActions(*core.Scope) core.Node {
	return core.Show{
		When: func() bool { _, ok := p.providerPage(); return ok },
		Then: func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
				Children: []core.Node{p.providerModelsSwitch(cx), p.removeProviderButton(cx)}}
		},
	}
}

// addProviderButton is the Providers heading's add button, listing the
// agents not added yet and the kinds of service, which goes on to the page
// of the provider added. An agent added is looked for at once.
func (p *prefsStore) addProviderButton(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	label := tr.AddProvider()
	added := p.read().addedAgents()
	var items []core.Node
	for _, tool := range agent.Tools {
		if tool != agent.Builtin && slices.Contains(added, tool) {
			continue
		}
		items = append(items, ui.MenuItem{Text: tool.Name(), Icon: chatview.ToolIcon(cx, tool), OnSelect: func() {
			var id string
			p.change(func(s *providerPrefs) { id = s.addAgent(tool) })
			if p.model != nil {
				p.model.Do(func(b agio.Backend) error { return b.Enable(tool, true) }, nil)
			}
			p.showSettingsPage(providerCategory(id))
		}})
	}
	for _, kind := range append(slices.Clone(serviceKinds), serviceKind{name: tr.ProviderType()}) {
		items = append(items, ui.MenuItem{Text: kind.name, Icon: p.providerMark(cx, modelProvider{Kind: kind.kind}), OnSelect: func() {
			var id string
			p.change(func(s *providerPrefs) { id = s.addProvider(kind.kind, kind.name) })
			p.showSettingsPage(providerCategory(id))
		}})
	}
	return ui.Menu{
		Trigger:  ui.Button{Variant: ui.ButtonGhost, Icon: lucide.Plus, Label: label, Side: 20, IconSize: 11.375, Tint: ui.ColorsOf(cx).Muted},
		Label:    label,
		Children: items,
	}
}

// providerModelsSwitch turns every model of the provider shown on or off
// at once, and is on while any is: a service's or the built-in agent's in
// the settings, an agent's in the host.
func (p *prefsStore) providerModelsSwitch(cx *core.Scope) core.Node {
	anyOn := func() bool { return slices.Contains(p.pageModels(), true) }
	return ui.Switch{TestID: "provider-models",
		LabelFunc: func() string {
			pr, _ := p.providerPage()
			return locales.For(cx).EnableProviderModels(p.providerName(cx, pr))
		},
		Disabled: func() bool { return len(p.pageModels()) == 0 },
		Checked:  anyOn,
		OnChange: func(on bool) {
			pr, ok := p.providerPage()
			if !ok {
				return
			}
			if pr.Agent == "" || pr.Agent == agent.Builtin {
				p.change(func(s *providerPrefs) {
					s.editProvider(pr.ID, func(pr *modelProvider) {
						for i := range pr.Models {
							pr.Models[i].Disabled = !on
						}
					})
				})
				return
			}
			if p.model == nil {
				return
			}
			var keys []string
			for _, t := range p.model.State().Tools {
				if t.Tool == pr.Agent {
					for _, mo := range t.Catalog.Models {
						keys = append(keys, mo.Key())
					}
				}
			}
			p.model.Do(func(b agio.Backend) error { return b.EnableModels(keys, on) }, nil)
		}}
}

// pageModels says of each model of the provider shown whether it is on.
func (p *prefsStore) pageModels() []bool {
	pr, ok := p.providerPage()
	if !ok {
		return nil
	}
	return p.modelsOn(pr)
}

// providerOff says whether a provider has models and all are off.
func (p *prefsStore) providerOff(id string) bool {
	pr, ok := p.provider(id)
	if !ok {
		return false
	}
	on := p.modelsOn(pr)
	return len(on) > 0 && !slices.Contains(on, true)
}

// modelsOn says of each model of a provider whether it is on.
func (p *prefsStore) modelsOn(pr modelProvider) []bool {
	var on []bool
	if pr.Agent == "" || pr.Agent == agent.Builtin {
		for _, m := range pr.Models {
			on = append(on, !m.Disabled)
		}
		return on
	}
	if p.model == nil {
		return nil
	}
	for _, t := range p.model.State().Tools {
		if t.Tool == pr.Agent {
			for _, mo := range t.Catalog.Models {
				on = append(on, !slices.Contains(t.DisabledModels, mo.ID))
			}
		}
	}
	return on
}

// removeProviderButton ends a provider's page's title, removing the one
// shown when pressed; an agent removed is no longer offered for new
// conversations.
func (p *prefsStore) removeProviderButton(cx *core.Scope) core.Node {
	tr := locales.For(cx)
	return ui.Button{Text: tr.RemoveProvider(), Icon: lucide.Trash, Variant: ui.ButtonSecondary, TestID: "remove-provider", OnPress: func() {
		pr, ok := p.providerPage()
		if !ok {
			return
		}
		p.removeProvider(pr)
	}}
}

// providerGroups are a service's or the built-in agent's connection and
// models. One of serviceKinds has its URL set.
func (p *prefsStore) providerGroups(cx *core.Scope, pr modelProvider) []ui.SettingsGroup {
	tr := locales.For(cx)
	edit := func(fn func(*modelProvider)) {
		p.change(func(s *providerPrefs) { s.editProvider(pr.ID, fn) })
	}
	field := func(id, label, initial, placeholder string, secret bool, set func(*modelProvider, string)) ui.SettingsItem {
		return ui.SettingsItem{
			ID: id, Title: label,
			Keywords: []string{p.providerName(cx, pr), "OpenAI", "EveryAPI", "provider", "提供商"},
			Control: textInput(initial, label, placeholder, secret, 256, func(value string) {
				if secret && pr.ID == p.legacyProvider {
					p.legacyKeyEdited = true
				}
				edit(func(pr *modelProvider) { set(pr, value) })
			}),
		}
	}
	connection := ui.SettingsGroup{ID: "connection", Items: []ui.SettingsItem{
		field("name", tr.ProviderName(), pr.Name, tr.ProviderNamePlaceholder(), false, func(pr *modelProvider, v string) { pr.Name = v }),
	}}
	if _, ok := kindOf(pr.Kind); !ok {
		connection.Items = append(connection.Items,
			field("url", tr.ProviderBaseUrl(), pr.BaseURL, naming.DefaultBaseURL, false, func(pr *modelProvider, v string) { pr.BaseURL = v }))
	}
	keyPlaceholder := "sk-…"
	if pr.Kind == everyapiKind {
		keyPlaceholder = tr.ProviderApiKeyEveryapi()
	}
	connection.Items = append(connection.Items,
		field("key", tr.ProviderApiKey(), pr.APIKey, keyPlaceholder, true, func(pr *modelProvider, v string) { pr.APIKey = v }))
	return []ui.SettingsGroup{connection, p.providerModels(cx, pr)}
}

// providerModels lists a service's models, each marked fetched or custom
// with its name to edit, a switch and a remove button; those the user
// wrote have their ID to edit too.
func (p *prefsStore) providerModels(cx *core.Scope, pr modelProvider) ui.SettingsGroup {
	tr := locales.For(cx)
	fetching := p.fetching[pr.ID]
	fetch := ui.Button{Text: tr.FetchModels(), Icon: lucide.RefreshCw, Variant: ui.ButtonSecondary, TestID: "fetch-models",
		Disabled: func() bool { return fetching }, OnPress: func() { p.fetchModels(pr.ID) }}
	if fetching {
		fetch.Text = tr.FetchingModels()
	}
	now := func() modelProvider { q, _ := p.provider(pr.ID); return q }
	title := chatview.GroupTitle(func() string { q := now(); return tr.ProviderModelsCount(len(q.Models), enabledModels(q)) })
	group := ui.SettingsGroup{
		ID: "models",
		Actions: []core.Node{title, fetch, ui.Button{Text: tr.AddProviderModel(), Icon: lucide.Plus, Variant: ui.ButtonSecondary, TestID: "add-model", OnPress: func() {
			p.change(func(s *providerPrefs) { s.addProviderModel(pr.ID) })
		}}},
	}
	if failure := p.fetchFailed[pr.ID]; failure != "" {
		group.Items = append(group.Items, ui.SettingsItem{ID: "fetch-failed", Title: tr.FetchModelsFailed(failure)})
	}
	// The models are one item whose rows follow the settings, so adding,
	// removing or turning one on keeps the page, its scroll and its focus.
	keywords := []string{p.providerName(cx, pr)}
	for _, pm := range pr.Models {
		keywords = append(keywords, pm.label(), pm.Model)
	}
	type rowKey struct {
		id      string
		fetched bool
	}
	rows := core.Each(func() []providerModel { return now().Models }, func(pm providerModel) rowKey { return rowKey{pm.ID, pm.Fetched} },
		func(cx *core.Scope, item func() providerModel, _ func() int) core.Node {
			return p.providerModelRow(cx, pr.ID, core.Untracked(cx, item))
		})
	empty := core.Show{When: func() bool { return len(now().Models) == 0 }, Then: func(cx *core.Scope) core.Node {
		return ui.Text(tr.ProviderModelsEmpty(), 13, ui.Regular, ui.ColorsOf(cx).Text)
	}}
	group.Items = append(group.Items, ui.SettingsItem{ID: "models", Title: tr.ProviderModels(), Keywords: keywords,
		Content: core.View{Style: core.Style{Gap: 20}, Children: []core.Node{empty, rows}}})
	return group
}

// providerModelRow is a service's model: its tag, name, id, a button
// removing it and a switch turning it on.
func (p *prefsStore) providerModelRow(cx *core.Scope, provider string, pm providerModel) core.Node {
	tr := locales.For(cx)
	set := func(fn func(*providerModel)) {
		p.change(func(s *providerPrefs) { s.editProviderModel(provider, pm.ID, fn) })
	}
	tag := ui.Badge{Text: tr.CustomModel()}
	placeholder := tr.CustomModelNamePlaceholder()
	if pm.Fetched {
		tag, placeholder = ui.Badge{Text: tr.FetchedModel(), Variant: ui.BadgeAccent}, pm.Model
	}
	row := []core.Node{textInput(pm.Name, tr.CustomModelName(), placeholder, false, 144, func(v string) { set(func(pm *providerModel) { pm.Name = v }) })}
	if pm.Fetched {
		row = append(row, modelID(pm.Model))
	} else {
		row = append(row, textInput(pm.Model, tr.CustomModelId(), tr.ProviderModelPlaceholder(), false, 176, func(v string) { set(func(pm *providerModel) { pm.Model = v }) }))
	}
	label := pm.label()
	if label == "" {
		label = tr.CustomModel()
	}
	current := func() (providerModel, bool) {
		q, _ := p.provider(provider)
		i := slices.IndexFunc(q.Models, func(mo providerModel) bool { return mo.ID == pm.ID })
		if i < 0 {
			return providerModel{}, false
		}
		return q.Models[i], true
	}
	row = append(row,
		ui.IconButton{Icon: lucide.Trash, Size: 28, IconSize: 14, Label: tr.RemoveProviderModel(label), TestID: "remove-model-" + pm.ID, OnPress: func() {
			p.change(func(s *providerPrefs) { s.removeProviderModel(provider, pm.ID) })
		}},
		ui.Switch{Label: tr.EnableModel(label), TestID: "model-" + pm.ID,
			Checked:  func() bool { mo, ok := current(); return ok && !mo.Disabled },
			OnChange: func(on bool) { set(func(pm *providerModel) { pm.Disabled = !on }) }})
	return core.View{TestID: "settings-" + providerCategory(provider) + "-" + pm.ID,
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 12},
		Children: []core.Node{
			core.View{Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Direction: core.Row}, Children: []core.Node{tag}},
			core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, MinWidth: core.Pt(0)}, Children: row},
		}}
}

// provider is the provider of an ID as the settings now have it.
func (p *prefsStore) provider(id string) (modelProvider, bool) {
	providers := p.read().allProviders()
	i := slices.IndexFunc(providers, func(pr modelProvider) bool { return pr.ID == id })
	if i < 0 {
		return modelProvider{}, false
	}
	return providers[i], true
}

// modelID shows a fetched model's ID, which the service gave and the user
// cannot change.
func modelID(id string) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		colors := ui.ColorsOf(cx)
		t := ui.Text(id, 13, ui.Regular, colors.Muted)
		t.Style.FlexShrink, t.Style.MinWidth = core.Shrink(1), core.Pt(0)
		return core.View{
			StyleFunc: func() core.Style {
				return core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Width: core.Pt(176), Height: core.Pt(32), Padding: core.Symmetric(0, 10),
					CornerRadius: 8, Background: ui.Alpha(colors.Text(), .05)}
			},
			Children: []core.Node{t},
		}
	})
}

// enabledModels counts a service's models turned on.
func enabledModels(p modelProvider) int {
	n := 0
	for _, m := range p.Models {
		if !m.Disabled {
			n++
		}
	}
	return n
}

// fetchModels asks a provider for its models in the background, replacing
// those it listed before, or keeps why it failed for its page to say.
func (p *prefsStore) fetchModels(id string) {
	providers := p.get().Providers
	i := slices.IndexFunc(providers, func(pr modelProvider) bool { return pr.ID == id })
	if i < 0 || p.fetching[id] {
		return
	}
	pr := providers[i]
	p.fetching[id] = true
	delete(p.fetchFailed, id)
	p.rev.Update(func(n int) int { return n + 1 })
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		baseURL, apiKey := pr.endpoint()
		models, err := naming.Provider{BaseURL: baseURL, APIKey: apiKey}.Models(ctx)
		p.cx.Post(func() {
			delete(p.fetching, id)
			if err != nil {
				p.fetchFailed[id] = err.Error()
				p.rev.Update(func(n int) int { return n + 1 })
				return
			}
			p.change(func(s *providerPrefs) { s.fetchedModels(id, models) })
		})
	}()
}

// removeProvider removes a provider and goes on to the page of the one
// listed in its place, or else the last one, or General when none remain.
func (p *prefsStore) removeProvider(pr modelProvider) {
	all := p.get().allProviders()
	i := slices.IndexFunc(all, func(q modelProvider) bool { return q.ID == pr.ID })
	if pr.Agent != "" {
		p.change(func(s *providerPrefs) { s.removeAgent(pr.ID) })
		if p.model != nil && !slices.Contains(p.get().addedAgents(), pr.Agent) {
			p.model.Do(func(b agio.Backend) error { return b.Enable(pr.Agent, false) }, nil)
		}
	} else {
		p.change(func(s *providerPrefs) { s.removeProvider(pr.ID) })
	}
	next := "general"
	if left := p.get().allProviders(); len(left) > 0 {
		next = providerCategory(left[min(max(i, 0), len(left)-1)].ID)
	}
	delete(p.fetchFailed, pr.ID)
	p.showSettingsPage(next)
}

// textInput is a settings field holding what the user types, which it
// reports: normalizing may change what is saved while the user is typing.
func textInput(initial, label, placeholder string, secure bool, width core.Points, apply func(string)) core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		value := core.NewSignal(cx, initial)
		s := core.Style{Width: core.Pt(width), MaxWidth: core.Pct(100), FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}
		return ui.Input{Value: value.Get, Label: label, Placeholder: placeholder, Masked: secure, Style: s,
			OnChange: func(text string) {
				value.Set(text)
				apply(text)
			}}
	})
}

// newID is a stable local identity.
func newID() string {
	var b [12]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
