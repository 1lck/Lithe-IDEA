package aiwindow

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/ai"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type fakeGlobalProviders struct {
	mu          sync.Mutex
	providers   []agents.GlobalProvider
	usedModels  []usedGlobalModelCall
	useModelErr error
	activated   []activatedGlobalModelCall
	// agents is the Core the window reads an agent's activated models from: ActivateGlobalModels
	// writes into it as Core writes into models.json, so a test reads a tick back from the window.
	agents *fakeSource
}

// activatedGlobalModelCall is one activation of global provider models for an agent, as the
// window asked Core for it.
type activatedGlobalModelCall struct {
	agent, providerID      string
	activated, deactivated []string
	key                    string
}

// ActivateGlobalModels records the activation and, as Core keeps it in models.json, puts the
// models of providerID the agent just activated into its list and takes the deactivated ones out,
// sorted and without duplicates.
func (f *fakeGlobalProviders) ActivateGlobalModels(ctx context.Context, agent, providerID string, activate, deactivate []string, key string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.activated = append(f.activated, activatedGlobalModelCall{
		agent: agent, providerID: providerID,
		activated: slices.Clone(activate), deactivated: slices.Clone(deactivate), key: key,
	})
	if f.agents == nil {
		return true, nil
	}
	f.agents.mu.Lock()
	defer f.agents.mu.Unlock()
	for i := range f.agents.providers.Agents {
		a := &f.agents.providers.Agents[i]
		if a.Agent != agent {
			continue
		}
		active := slices.Clone(a.ActiveGlobalModels)
		for _, id := range activate {
			active = append(active, globalModelKey(providerID, id))
		}
		for _, id := range deactivate {
			gone := globalModelKey(providerID, id)
			active = slices.DeleteFunc(active, func(k string) bool { return k == gone })
		}
		slices.Sort(active)
		active = slices.Compact(active)
		changed := !slices.Equal(active, a.ActiveGlobalModels)
		a.ActiveGlobalModels = active
		return changed, nil
	}
	return false, nil
}

// activations returns the activations asked for so far.
func (f *fakeGlobalProviders) activations() []activatedGlobalModelCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.activated)
}

type usedGlobalModelCall struct {
	agent, providerID, modelID, key string
}

func (f *fakeGlobalProviders) ListGlobalProviders(ctx context.Context) ([]agents.GlobalProvider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]agents.GlobalProvider, len(f.providers))
	copy(out, f.providers)
	return out, nil
}

func (f *fakeGlobalProviders) SaveGlobalProvider(ctx context.Context, p agents.GlobalProvider, previousID string) ([]agents.GlobalProvider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	matchID := p.ID
	if previousID != "" {
		matchID = previousID
	}
	replaced := false
	for i := range f.providers {
		if f.providers[i].ID == matchID {
			f.providers[i] = p
			replaced = true
			break
		}
	}
	if !replaced {
		f.providers = append(f.providers, p)
	}
	out := make([]agents.GlobalProvider, len(f.providers))
	copy(out, f.providers)
	return out, nil
}

func (f *fakeGlobalProviders) RemoveGlobalProvider(ctx context.Context, id string) ([]agents.GlobalProvider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	next := make([]agents.GlobalProvider, 0, len(f.providers))
	for _, p := range f.providers {
		if p.ID != id {
			next = append(next, p)
		}
	}
	f.providers = next
	out := make([]agents.GlobalProvider, len(f.providers))
	copy(out, f.providers)
	return out, nil
}

func (f *fakeGlobalProviders) ReorderGlobalProviders(ctx context.Context, ids []string) ([]agents.GlobalProvider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	byID := map[string]agents.GlobalProvider{}
	for _, p := range f.providers {
		byID[p.ID] = p
	}
	next := make([]agents.GlobalProvider, 0, len(ids))
	for _, id := range ids {
		if p, ok := byID[id]; ok {
			next = append(next, p)
		}
	}
	f.providers = next
	return next, nil
}

func (f *fakeGlobalProviders) SetGlobalProviderIcon(ctx context.Context, id string, data []byte) ([]agents.GlobalProvider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.providers {
		if f.providers[i].ID == id {
			if len(data) == 0 {
				f.providers[i].Icon = nil
				f.providers[i].IconPath = ""
			} else {
				f.providers[i].Icon = &agents.GlobalIcon{Kind: "file", Format: "png"}
			}
		}
	}
	out := make([]agents.GlobalProvider, len(f.providers))
	copy(out, f.providers)
	return out, nil
}

func (f *fakeGlobalProviders) UseGlobalModel(ctx context.Context, agent, providerID, modelID, key string) (agents.GlobalModelApplied, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.usedModels = append(f.usedModels, usedGlobalModelCall{agent: agent, providerID: providerID, modelID: modelID, key: key})
	if f.useModelErr != nil {
		return agents.GlobalModelApplied{}, f.useModelErr
	}
	return agents.GlobalModelApplied{Changed: true, ProviderID: providerID, ModelID: modelID, Wire: agents.WireProtocolResponses}, nil
}

type failingIconSource struct {
	*fakeGlobalProviders
	cancel           context.CancelFunc
	iconBeforeCommit *agents.GlobalIcon
	rollbackLive     bool
}

func (s *failingIconSource) SetGlobalProviderIcon(ctx context.Context, id string, data []byte) ([]agents.GlobalProvider, error) {
	s.iconBeforeCommit = s.providers[0].Icon
	s.cancel()
	return nil, ctx.Err()
}

func (s *failingIconSource) SaveGlobalProvider(ctx context.Context, p agents.GlobalProvider, previousID string) ([]agents.GlobalProvider, error) {
	if s.iconBeforeCommit != nil {
		_, bounded := ctx.Deadline()
		s.rollbackLive = bounded && ctx.Err() == nil
	}
	return s.fakeGlobalProviders.SaveGlobalProvider(ctx, p, previousID)
}

func TestGlobalProviderSaveIconFailureRestoresWithFreshContext(t *testing.T) {
	for _, clear := range []bool{false, true} {
		t.Run(fmt.Sprintf("clear=%t", clear), func(t *testing.T) {
			w, gp, keys, _ := newGlobalProvidersWindow(t, i18n.English, false, sampleGlobalProviders())
			m := w.model
			m.openEditGlobalProvider("lithe-relay")
			settle(t, m)
			before, ok, err := keys.Get(t.Context(), "lithe-relay", "primary")
			if err != nil || !ok {
				t.Fatalf("missing fixture: %v", err)
			}
			ctx, cancel := context.WithCancel(m.ctx)
			defer cancel()
			m.ctx = ctx
			src := &failingIconSource{fakeGlobalProviders: gp, cancel: cancel}
			m.opts.GlobalProviders = src
			d := &m.globalProviders.edit
			d.name = "Changed"
			d.accounts[0].dirty, d.accounts[0].secret = true, "synthetic-edit"
			d.clearIcon = clear
			if !clear {
				d.pendingIconBytes = []byte("synthetic-icon")
				d.icon = &agents.GlobalIcon{Kind: "file", Format: "png"}
			}
			m.saveGlobalProviderDialog()
			settle(t, m)
			if src.iconBeforeCommit == nil || src.iconBeforeCommit.Name != "sparkles" || !src.rollbackLive || gp.providers[0].Name != "Lithe Relay" {
				t.Fatalf("premature icon commit or failed rollback: icon=%v live=%v", src.iconBeforeCommit, src.rollbackLive)
			}
			if got, ok, err := keys.Get(t.Context(), "lithe-relay", "primary"); err != nil || !ok || got != before {
				t.Fatalf("key not restored: %v", err)
			}
		})
	}
}

func TestGlobalProviderProbeSnapshotOwnsEndpoints(t *testing.T) {
	d := globalProviderDialog{protocol: agents.WireProtocolResponses, baseURLs: map[string]string{agents.WireProtocolResponses: "https://fixture.invalid"}}
	snap := d.probeSnapshot()
	d.baseURLs[agents.WireProtocolAnthropicMessages] = "https://later.invalid"
	if globalModelEndpoint(snap.baseURLs, snap.protocol, agents.WireProtocolAnthropicMessages) != "" {
		t.Fatal("a later edit changed the protocol detection snapshot")
	}
}

func boolPtr(v bool) *bool { return &v }

func sampleGlobalProviders() []agents.GlobalProvider {
	return []agents.GlobalProvider{
		{
			ID:       "lithe-relay",
			Name:     "Lithe Relay",
			BaseURL:  "https://api.example.com/v1",
			Protocol: agents.WireProtocolResponses,
			Enabled:  boolPtr(true),
			Endpoints: []agents.GlobalEndpoint{
				{Protocol: agents.WireProtocolChatCompletions, BaseURL: "https://chat.example.com/v1"},
				{Protocol: agents.WireProtocolAnthropicMessages, BaseURL: "https://api.example.com"},
				{Protocol: agents.WireProtocolGeminiGenerateContent, BaseURL: "https://gemini.example.com/v1beta"},
			},
			Accounts:      []agents.GlobalAccount{{ID: "primary", Label: "Work", Protocol: agents.WireProtocolResponses}},
			ActiveAccount: "primary",
			Icon:          &agents.GlobalIcon{Kind: "builtin", Name: "sparkles"},
			TrialModel:    "gpt-5",
			Models: []agents.GlobalModel{
				{ID: "gpt-5", Name: "GPT-5", ContextWindow: 1_100_000, Protocol: agents.WireProtocolResponses, Selected: true},
				{ID: "gpt-4.1", Name: "GPT-4.1", ContextWindow: 1_000_000, Protocol: agents.WireProtocolResponses, Selected: true},
				{ID: "claude-sonnet-4-5", Name: "Claude Sonnet 4.5", ContextWindow: 200_000, Protocol: agents.WireProtocolAnthropicMessages, Selected: false},
			},
		},
		{
			ID:            "multi-key-relay",
			Name:          "Team Gateway",
			BaseURL:       "https://gateway.example.net/v1",
			Protocol:      agents.WireProtocolChatCompletions,
			Enabled:       boolPtr(true),
			Accounts:      []agents.GlobalAccount{{ID: "a1"}, {ID: "a2"}},
			ActiveAccount: "a1",
			Icon:          &agents.GlobalIcon{Kind: "builtin", Name: "server"},
			Models:        []agents.GlobalModel{{ID: "deepseek-r1", Selected: true}},
		},
		{
			ID:       "paused-relay",
			Name:     "Paused Relay",
			BaseURL:  "https://paused.example.org/v1",
			Protocol: agents.WireProtocolAnthropicMessages,
			Enabled:  boolPtr(false),
			Models:   []agents.GlobalModel{{ID: "claude-opus-4-1"}},
		},
	}
}

func newGlobalProvidersWindow(t *testing.T, lang i18n.Language, dark bool, list []agents.GlobalProvider) (*window, *fakeGlobalProviders, *credentials.ProviderKeyStore, *string) {
	t.Helper()
	source := newFakeSource()
	gp := &fakeGlobalProviders{providers: list, agents: source}
	keyStore := credentials.NewProviderKeyStore(filepath.Join(t.TempDir(), "ai-provider-keys.json"), nil, credentials.ProviderKeyStorageFile)
	_ = keyStore.Set(context.Background(), "lithe-relay", "primary", "sk-user-demo-secret-aszY")
	_ = keyStore.Set(context.Background(), "multi-key-relay", "a1", "sk-team-one-1111")
	_ = keyStore.Set(context.Background(), "multi-key-relay", "a2", "sk-team-two-2222")

	var copied string
	w := &window{ctrl: NewController(WindowOptions{
		Source:          source,
		GlobalProviders: gp,
		ProbeKernel:     ai.NewClient(core.NewClient()),
		ProviderKeys:    keyStore,
		Language:        func() i18n.Language { return lang },
		Dark:            func() bool { return dark },
		Agents:          func() []Agent { return testAgents() },
		Clipboard:       func(text string) error { copied = text; return nil },
		ChooseImageFile: func(string) (string, error) { return "", nil },
		Now:             func() time.Time { return testNow },
	})}
	w.model = newModel(w.ctrl.opts, PageProviders, func() { w.inv.Invalidate() })
	w.model.start()
	settle(t, w.model)
	return w, gp, keyStore, &copied
}

func openGlobalProvidersWindow(t *testing.T, lang i18n.Language, dark bool, list []agents.GlobalProvider) (*window, *app.Driver, *fakeGlobalProviders, *credentials.ProviderKeyStore, *string) {
	t.Helper()
	w, gp, keyStore, copied := newGlobalProvidersWindow(t, lang, dark, list)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(windowWidth, 900); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	return w, driver, gp, keyStore, copied
}

func TestGlobalProvidersPageAddEditRevealCopyAndImport(t *testing.T) {
	w, session, gp, keyStore, copied := openGlobalProvidersWindow(t, i18n.Chinese, false, sampleGlobalProviders())
	m := w.model

	// List renders active providers, masked key, subscription row, and collapsed disabled fold.
	if !paints(session, "Lithe Relay") || !paints(session, "sk-u…aszY") {
		t.Fatalf("expected active provider and masked key on list page")
	}
	if paints(session, "Paused Relay") {
		t.Fatalf("disabled provider should be collapsed initially")
	}

	// Expanding disabled fold shows Paused Relay.
	m.globalProviders.disabledOpen = true
	paint(t, session)
	if !paints(session, "Paused Relay") {
		t.Fatalf("expected disabled provider after opening fold")
	}

	// Clicking reveal reads plaintext from keyStore and copying sends it to clipboard.
	m.revealGlobalRowKey("lithe-relay", "primary")
	settle(t, m)
	paint(t, session)
	if !paints(session, "sk-user-demo-secret-aszY") {
		t.Fatalf("expected revealed plaintext key on row")
	}
	m.copyGlobalKey("lithe-relay", "primary", m.globalProviders.revealedRowSecret)
	if *copied != "sk-user-demo-secret-aszY" {
		t.Fatalf("clipboard = %q, want plaintext key", *copied)
	}

	// Open add custom provider modal, fill fields, save -> creates provider + stores key.
	m.openNewGlobalProvider()
	m.globalProviders.edit.name = "My Custom Relay"
	m.globalProviders.edit.setCurrentURL("https://relay.example.dev/v1")
	m.globalProviders.edit.newKey = "sk-brand-new-9999"
	m.globalProviders.edit.modelsText = "gpt-5, claude-sonnet-4-5"
	paint(t, session)
	m.saveGlobalProviderDialog()
	settle(t, m)

	if len(gp.providers) != 4 {
		t.Fatalf("providers count = %d, want 4", len(gp.providers))
	}
	secret, ok, err := keyStore.Get(context.Background(), "my-custom-relay", "primary")
	if err != nil || !ok || secret != "sk-brand-new-9999" {
		t.Fatalf("stored key = (%q, %v, %v)", secret, ok, err)
	}

	// Open edit modal with detection results + advanced/moreEndpoints folds, verify dev-mode paint.
	m.openEditGlobalProvider("lithe-relay")
	settle(t, m)
	m.globalProviders.edit.detectionRows = []ai.ProtocolDetectionRow{
		{Protocol: agents.WireProtocolChatCompletions, BaseURL: "https://chat.example.com/v1", Result: ai.ProbeOutcome{Category: "noKey"}},
		{Protocol: agents.WireProtocolResponses, BaseURL: "https://api.example.com/v1", Result: ai.ProbeOutcome{Category: "ok", DurationMs: 2100}},
		{Protocol: agents.WireProtocolAnthropicMessages, BaseURL: "https://api.example.com", Result: ai.ProbeOutcome{Category: "noKey"}},
		{Protocol: agents.WireProtocolGeminiGenerateContent, BaseURL: "https://gemini.example.com/v1beta", Result: ai.ProbeOutcome{Category: "noKey"}},
	}
	m.globalProviders.edit.advancedOpen = true
	m.globalProviders.edit.moreEndpointsOpen = true
	paint(t, session)
	if !paints(session, "2.1s") || !paints(session, "GPT-5") {
		t.Fatalf("expected detection result and model chip in edit modal")
	}

	// Adopt detected result switches protocol to Responses cleanly.
	m.adoptDetectedProtocols()
	if m.globalProviders.edit.protocol != agents.WireProtocolResponses {
		t.Fatalf("adopted protocol = %q, want responses", m.globalProviders.edit.protocol)
	}
	m.closeGlobalProviderDialog()

	// Import modal lists non-built-in CLI providers from fakeSource and imports one.
	m.globalProviders.importDialog = globalProviderImportDialog{open: true}
	paint(t, session)
	if !paints(session, i18n.Shared(i18n.Chinese, "desktop.aiWindow.globalProviders.importTitle")) {
		t.Fatalf("import modal did not paint")
	}
	before := len(gp.providers)
	m.importAgentProvider(alphaKey, agents.ModelProvider{ID: "cli-relay", Name: "CLI Relay", BaseURL: "https://cli.example.com/v1", Protocol: "openai-responses"})
	settle(t, m)
	if len(gp.providers) != before+1 {
		t.Fatalf("import did not append provider: %d vs %d", len(gp.providers), before)
	}

	// Remove provider cleans up both list and stored keys.
	m.askRemoveGlobalProvider("my-custom-relay", "My Custom Relay")
	paint(t, session)
	m.confirmRemoveGlobalProvider()
	settle(t, m)
	if _, ok, err := keyStore.Get(context.Background(), "my-custom-relay", "primary"); err != nil || ok {
		t.Fatalf("removed provider key remained: ok=%v err=%v", ok, err)
	}
	if strings.Contains(m.globalProviders.notice, "sk-") {
		t.Fatalf("secret leaked into notice: %q", m.globalProviders.notice)
	}
}

func TestGlobalProvidersSearchModelFiltersAndDuplicate(t *testing.T) {
	w, session, gp, _, _ := openGlobalProvidersWindow(t, i18n.English, false, sampleGlobalProviders())
	m := w.model

	// Search by model ID narrows list to the matching provider.
	m.globalProviders.query = "deepseek-r1"
	paint(t, session)
	if !paints(session, "Team Gateway") || paints(session, "Lithe Relay") {
		t.Fatalf("search by model ID did not filter providers cleanly")
	}

	// Search with no matches shows the no-match empty state.
	m.globalProviders.query = "nonexistent-provider-xyz"
	paint(t, session)
	if !paints(session, i18n.Shared(i18n.English, "desktop.aiWindow.providers.noMatch")) {
		t.Fatalf("expected no-match state for unmatched search query")
	}
	m.globalProviders.query = ""

	// Edit modal model filters: selected only hides unselected models.
	m.openEditGlobalProvider("lithe-relay")
	settle(t, m)
	m.globalProviders.edit.modelFilter = "selected"
	paint(t, session)
	if !paints(session, "GPT-5") || paints(session, "Claude Sonnet 4.5") {
		t.Fatalf("selected filter should show GPT-5 and hide unselected Claude Sonnet 4.5")
	}

	// Duplicate creates a new provider draft with a derived ID.
	m.duplicateGlobalProviderFromDialog()
	if m.globalProviders.edit.editingID != "" || m.globalProviders.edit.id == "lithe-relay" {
		t.Fatalf("duplicate did not detach from original provider: editingID=%q id=%q", m.globalProviders.edit.editingID, m.globalProviders.edit.id)
	}
	m.saveGlobalProviderDialog()
	settle(t, m)
	if len(gp.providers) != 4 {
		t.Fatalf("providers after duplicate save = %d, want 4", len(gp.providers))
	}
}

// A key the secret store refuses changes nothing: the provider list keeps the entry it had and
// every stored key keeps its value, for a new provider and for a rename alike.
func TestGlobalProviderSaveRefusesAnUnstorableKeyBeforeAnyWrite(t *testing.T) {
	ctx := context.Background()
	w, gp, keyStore, _ := newGlobalProvidersWindow(t, i18n.English, false, sampleGlobalProviders())
	m := w.model
	tooLong := strings.Repeat("k", credentials.MaxSecretBytes+1)

	// Adding a provider with a key the store cannot hold leaves the list alone.
	m.openNewGlobalProvider()
	m.globalProviders.edit.name = "Huge Key Relay"
	m.globalProviders.edit.setCurrentURL("https://relay.example.dev/v1")
	m.globalProviders.edit.newKey = tooLong
	m.saveGlobalProviderDialog()
	settle(t, m)
	if got := m.globalProviders.edit.problem; got != "desktop.aiWindow.globalProviders.problem.keyTooLarge" {
		t.Fatalf("problem = %q, want the refused key", got)
	}
	if len(gp.providers) != 3 {
		t.Fatalf("providers after the refused create = %d, want 3", len(gp.providers))
	}
	if _, ok, err := keyStore.Get(ctx, "huge-key-relay", "primary"); err != nil || ok {
		t.Fatalf("key of the refused provider = (ok=%v, err=%v), want none", ok, err)
	}

	// Renaming a provider while typing a key the store cannot hold keeps both its ID and key.
	before, ok, err := keyStore.Get(ctx, "lithe-relay", "primary")
	if err != nil || !ok {
		t.Fatalf("stored key before the rename = (%v, %v)", ok, err)
	}
	m.closeGlobalProviderDialog()
	m.openEditGlobalProvider("lithe-relay")
	settle(t, m)
	m.globalProviders.edit.name = "Renamed Relay"
	m.globalProviders.edit.id = "renamed-relay"
	m.globalProviders.edit.accounts[0].secret = tooLong
	m.globalProviders.edit.accounts[0].dirty = true
	m.saveGlobalProviderDialog()
	settle(t, m)
	if got := m.globalProviders.edit.problem; got != "desktop.aiWindow.globalProviders.problem.keyTooLarge" {
		t.Fatalf("problem after the refused rename = %q, want the refused key", got)
	}
	for _, p := range gp.providers {
		if p.ID == "renamed-relay" {
			t.Fatalf("the refused rename saved the provider under %q", p.ID)
		}
	}
	if after, ok, err := keyStore.Get(ctx, "lithe-relay", "primary"); err != nil || !ok || after != before {
		t.Fatalf("key after the refused rename = (%v, %v, equal=%v), want the value it had", ok, err, after == before)
	}
}

// Testing a model whose protocol endpoint the user cleared sends nothing: the active tab's
// endpoint may belong to another operator, and this protocol's key must not reach it.
func TestGlobalProviderModelTestRefusesAModelWithoutItsEndpoint(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sent = append(sent, r.URL.Path+"|"+r.Header.Get("Authorization")+"|"+r.Header.Get("x-api-key"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"output":[{"type":"message","content":[{"type":"output_text","text":"OK"}]}]}`)
	}))
	defer srv.Close()

	providers := []agents.GlobalProvider{{
		ID:       "two-operators",
		Name:     "Two Operators",
		BaseURL:  srv.URL + "/v1",
		Protocol: agents.WireProtocolChatCompletions,
		Enabled:  boolPtr(true),
		Endpoints: []agents.GlobalEndpoint{
			{Protocol: agents.WireProtocolAnthropicMessages, BaseURL: srv.URL + "/anthropic"},
		},
		Accounts: []agents.GlobalAccount{
			{ID: "openai", Protocol: agents.WireProtocolChatCompletions},
			{ID: "anthropic", Protocol: agents.WireProtocolAnthropicMessages},
		},
		ActiveAccount: "openai",
		Models: []agents.GlobalModel{
			{ID: "claude-sonnet-4-5", Protocol: agents.WireProtocolAnthropicMessages, Selected: true},
		},
	}}
	w, _, keyStore, _ := newGlobalProvidersWindow(t, i18n.English, false, providers)
	ctx := context.Background()
	if err := keyStore.Set(ctx, "two-operators", "openai", "sk-chat-primary-1111"); err != nil {
		t.Fatal(err)
	}
	if err := keyStore.Set(ctx, "two-operators", "anthropic", "sk-anthropic-only-2222"); err != nil {
		t.Fatal(err)
	}
	m := w.model
	m.openEditGlobalProvider("two-operators")
	settle(t, m)

	// The user clears the endpoint of the model's protocol.
	m.globalProviders.edit.baseURLs[agents.WireProtocolAnthropicMessages] = ""
	m.testGlobalProviderModels(true)
	settle(t, m)

	if got := m.globalProviders.edit.problem; got != "desktop.aiWindow.globalProviders.problem.endpointRequired" {
		t.Fatalf("problem = %q, want the missing protocol endpoint", got)
	}
	mu.Lock()
	requests := append([]string(nil), sent...)
	mu.Unlock()
	if len(requests) != 0 {
		t.Fatalf("the test sent %v, want no request at the primary endpoint", requests)
	}
}

// TestGlobalProvidersSubscriptionRowShowsAllowance checks that a subscription row shows each window
// of the agent's latest allowance with the share used, and that an agent without an allowance shows
// none.
func TestGlobalProvidersSubscriptionRowShowsAllowance(t *testing.T) {
	_, session, _, _, _ := openGlobalProvidersWindow(t, i18n.Chinese, false, sampleGlobalProviders())
	for _, text := range []string{"5 小时窗口", "42%", "7 天窗口", "18%"} {
		if !paints(session, text) {
			t.Fatalf("subscription row does not paint %q", text)
		}
	}

	older := agents.RateSnapshot{AtMs: testNow.Add(-2 * time.Hour).UnixMilli(), PluginID: testPlugin, AgentID: "alpha",
		Windows: []agents.RateWindow{{ID: "primary", UsedPercent: 99, WindowMinutes: 300}}}
	limits := append([]agents.RateSnapshot{older}, testLimits()...)
	if got := latestWindows(limits, alphaKey); len(got) != 2 || got[0].UsedPercent != 42 {
		t.Fatalf("latestWindows = %+v, want the newest snapshot's two windows", got)
	}
	if got := latestWindows(limits, betaKey); got != nil {
		t.Fatalf("latestWindows of an agent without allowance = %+v, want nil", got)
	}
}

// The head of the page, with the button that adds a provider, stays where it is while a long list
// scrolls under it.
func TestGlobalProvidersHeadStaysWhileTheListScrolls(t *testing.T) {
	list := make([]agents.GlobalProvider, 0, 40)
	for i := range 40 {
		id := "relay-" + strconv.Itoa(i)
		list = append(list, agents.GlobalProvider{ID: id, Name: id, BaseURL: "https://" + id + ".example.com/v1", Protocol: agents.WireProtocolResponses})
	}
	w, driver, _, _, _ := openGlobalProvidersWindow(t, i18n.English, false, list)
	add := i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.addCustom")
	head, row := hitNamed(t, driver, add).Bounds, hitNamed(t, driver, "Edit relay-0").Bounds
	if err := driver.Scroll(gfx.ScrollEvent{X: row.X + row.Width/2, Y: row.Y + row.Height/2, DeltaY: 200}); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if hasHit(driver, "Edit relay-0") {
		t.Fatal("the list did not scroll: its first row is still in the window")
	}
	if after := hitNamed(t, driver, add).Bounds; after != head {
		t.Fatalf("the button moved from %v to %v as the list scrolled", head, after)
	}
	clickNamed(t, driver, add)
	if d := w.model.globalProviders.edit; !d.open || d.editingID != "" {
		t.Fatal("the button did not open a new provider")
	}
}

// An empty page has one pair of buttons, those of its empty state, and no search over nothing.
func TestGlobalProvidersEmptyPageHasNoHead(t *testing.T) {
	w, _, _, _ := newGlobalProvidersWindow(t, i18n.English, false, nil)
	w.model.providers.view.Agents = nil
	g := &w.model.globalProviders
	if g.headShown(w.model) {
		t.Fatal("the head shows over a page with no provider")
	}
	g.query = "relay"
	if !g.headShown(w.model) {
		t.Fatal("the head went with a search that is still typed")
	}
}

// A click anywhere on a row's name opens its editor, and a right click offers to remove the
// provider, one that is switched off too, asking first.
func TestGlobalProviderRowOpensAndItsMenuRemoves(t *testing.T) {
	w, driver, gp, _, _ := openGlobalProvidersWindow(t, i18n.English, false, sampleGlobalProviders())
	m := w.model
	clickNamed(t, driver, "Edit Lithe Relay")
	settle(t, m)
	if d := m.globalProviders.edit; !d.open || d.editingID != "lithe-relay" {
		t.Fatalf("a click on the row opened %q", d.editingID)
	}
	m.closeGlobalProviderDialog()
	m.globalProviders.disabledOpen = true
	paint(t, driver)

	hit := hitNamed(t, driver, "Edit Paused Relay")
	if err := driver.ClickButton(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	clickNamed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.globalProviders.remove"))
	if ask := m.globalProviders.confirmRemove; !ask.open || ask.id != "paused-relay" {
		t.Fatalf("the menu asked about %+v", ask)
	}
	if len(gp.providers) != 3 {
		t.Fatal("the provider went before the user confirmed")
	}
	m.confirmRemoveGlobalProvider()
	settle(t, m)
	if len(gp.providers) != 2 {
		t.Fatalf("%d providers after removing one of three", len(gp.providers))
	}
}

// A row shows the agents whose CLI uses the provider now, under the ID the agent keeps for a
// provider that was renamed too.
func TestGlobalProviderRowShowsTheAgentsThatUseIt(t *testing.T) {
	w, driver, _, _, _ := openGlobalProvidersWindow(t, i18n.English, false, sampleGlobalProviders())
	m := w.model
	using := i18n.SharedFormat(i18n.English, "desktop.aiWindow.globalProviders.usedBy", map[string]string{"agent": "Alpha Agent"})
	if hasHit(driver, using) {
		t.Fatal("Alpha is shown on a provider it does not use")
	}
	for i := range m.providers.view.Agents {
		if owner := &m.providers.view.Agents[i]; owner.Agent == alphaKey {
			owner.Provider = &agents.CurrentProvider{ID: "old-relay"}
			owner.GlobalEntries = map[string]string{"lithe-relay": "old-relay"}
		}
	}
	paint(t, driver)
	icon, row := hitNamed(t, driver, using).Bounds, hitNamed(t, driver, "Edit Lithe Relay").Bounds
	if icon.Y < row.Y || icon.Y > row.Y+row.Height {
		t.Fatalf("Alpha's icon at %v is not on the row at %v", icon, row)
	}
	if n := len(hitsOf(driver, using)); n != 1 {
		t.Fatalf("Alpha is shown on %d rows", n)
	}
}

// Fetching a provider's models says how the list differs from the one before it.
func TestFetchedModelsSayWhatChanged(t *testing.T) {
	models := func(ids ...string) []agents.GlobalModel {
		var list []agents.GlobalModel
		for _, id := range ids {
			list = append(list, agents.GlobalModel{ID: id})
		}
		return list
	}
	w := &window{lang: i18n.English}
	for _, test := range []struct {
		name         string
		before, next []agents.GlobalModel
		want         string
	}{
		{"first fetch", nil, models("a", "b"), "Models listed: 2"},
		{"same list in another order", models("a", "b"), models("b", "a"), "Models listed: 2 · Same as before"},
		{"some new and one gone", models("a", "b"), models("b", "c", "d"), "Models listed: 3 · New: 2 · Gone: 1"},
		{"an ID listed twice counts once", models("a"), models("a", "a"), "Models listed: 1 · Same as before"},
		{"nothing listed any more", models("a"), nil, "Models listed: 0 · New: 0 · Gone: 1"},
	} {
		if got := w.modelsFetchedText(*compareModels(test.before, test.next)); got != test.want {
			t.Errorf("%s: %q, want %q", test.name, got, test.want)
		}
	}
}
