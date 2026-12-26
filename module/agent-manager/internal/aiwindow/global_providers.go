package aiwindow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"maps"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/ai"
	"github.com/vivaui/viva/gfx"
)

// GlobalProviderSource is the Core persistence surface for Lithe's global AI provider list
// (aiProviders.*). *agents.Client implements it.
type GlobalProviderSource interface {
	ListGlobalProviders(ctx context.Context) ([]agents.GlobalProvider, error)
	SaveGlobalProvider(ctx context.Context, provider agents.GlobalProvider, previousID string) ([]agents.GlobalProvider, error)
	RemoveGlobalProvider(ctx context.Context, id string) ([]agents.GlobalProvider, error)
	ReorderGlobalProviders(ctx context.Context, ids []string) ([]agents.GlobalProvider, error)
	SetGlobalProviderIcon(ctx context.Context, id string, data []byte) ([]agents.GlobalProvider, error)
	UseGlobalModel(ctx context.Context, agent, providerID, modelID, key string) (agents.GlobalModelApplied, error)
	ActivateGlobalModels(ctx context.Context, agent, providerID string, activate, deactivate []string, key string) (bool, error)
}

const (
	maxGlobalIconFileBytes = 256 * 1024
	maxGlobalIconDimension = 1024
	maxGlobalIconCache     = 64
	collapsedModelChips    = 12
)

// builtinProviderIcons are generic Lucide icons offered in the built-in icon picker (no vendor logos).
var builtinProviderIcons = []struct {
	name string
	icon gfx.Icon
}{
	{"cpu", icons.Cpu},
	{"sparkles", icons.Sparkles},
	{"server", icons.Server},
	{"layers", icons.Layers},
	{"zap", icons.Zap},
	{"bot", icons.Bot},
	{"terminal", icons.Terminal},
	{"shield", icons.Shield},
	{"braces", icons.Braces},
	{"book", icons.BookOpen},
	{"cloud", icons.CloudDownload},
	{"settings", icons.Settings},
}

func builtinProviderIcon(name string) (gfx.Icon, bool) {
	for _, entry := range builtinProviderIcons {
		if entry.name == name {
			return entry.icon, true
		}
	}
	return gfx.Icon{}, false
}

// globalProvidersModel holds the state of Lithe's global custom AI providers page.
type globalProvidersModel struct {
	loadState
	providers    []agents.GlobalProvider
	query        string
	disabledOpen bool
	// keyMasks caches masked display strings ("sk-u…aszY") by "providerID/accountID".
	keyMasks map[string]string
	// revealedRowKey / revealedRowSecret hold at most one transiently revealed key on the list
	// page after the user explicitly clicks it; cleared on hide, page switch or window close.
	revealedRowKey    string
	revealedRowSecret string
	copiedKey         string
	// pending counts in-flight mutations by provider ID.
	pending map[string]int
	notice  string
	// iconCache decodes custom raster icon files once per path/bytes into Viva bitmaps.
	iconCache map[string]gfx.Icon

	edit          globalProviderDialog
	importDialog  globalProviderImportDialog
	confirmRemove globalProviderConfirmRemove
}

type globalProviderConfirmRemove struct {
	open bool
	id   string
	name string
}

type globalProviderImportDialog struct {
	open     bool
	busy     bool
	imported map[string]bool
	err      string
}

// globalAccountDraft is one key entry being edited inside the custom provider dialog.
type globalAccountDraft struct {
	id       string
	label    string
	protocol string // "" means all protocols
	masked   string // cached masked representation
	secret   string // loaded or newly typed plaintext
	hasKey   bool   // true when a key exists in store or was typed
	revealed bool
	editing  bool
	dirty    bool
	removed  bool
	isNew    bool
	copied   bool
}

// globalProviderDialog is the state of the Add / Edit custom provider modal.
type globalProviderDialog struct {
	open      bool
	editingID string // empty when adding a new provider
	saving    bool

	name          string
	id            string
	idEdited      bool
	enabled       bool
	protocol      string            // active segmented tab
	baseURLs      map[string]string // per-protocol URL drafts
	trialModel    string
	skipTLSVerify bool
	fetchModels   bool

	// New-provider compact key input (screenshot #1) and multi-account editor (screenshot #3).
	newKey         string
	newKeyRevealed bool
	accounts       []globalAccountDraft
	activeAccount  string

	// Icon state.
	icon              *agents.GlobalIcon
	iconPath          string
	pendingIconBytes  []byte
	pendingIconBitmap gfx.Icon
	clearIcon         bool
	builtinPickerOpen bool
	fetchingIcon      bool
	iconErr           string

	// Models state.
	models         []agents.GlobalModel
	modelsText     string // comma-separated quick input when adding new
	addModelID     string
	modelFilter    string // "all", "selected", "latest"
	latestIDs      map[string]bool
	modelsExpanded bool

	// Probing state.
	probeSeq       int
	detecting      bool
	detectionRows  []ai.ProtocolDetectionRow
	detectErr      string
	fetchingModels bool
	testingModels  bool
	modelResults   map[string]ai.ProbeOutcome
	modelsSummary  string
	// fetched is how the last fetch changed the list of models, nil until one is made.
	fetched *modelsFetched

	// Secondary collapsible `>` sections.
	advancedOpen      bool
	moreEndpointsOpen bool

	problem string
}

func (m *Model) recordGlobalFailure(operation string, err error) string {
	m.failed(operation, err)
	return errorCode(err)
}

func (m *Model) globalProvidersSource() GlobalProviderSource {
	if m.opts.GlobalProviders != nil {
		return m.opts.GlobalProviders
	}
	if s, ok := m.opts.Source.(GlobalProviderSource); ok {
		return s
	}
	return nil
}

func (g *globalProvidersModel) busy(id string) bool {
	return g.pending[id] > 0
}

func (g *globalProvidersModel) clearTransientSecrets() {
	g.revealedRowKey = ""
	g.revealedRowSecret = ""
	g.copiedKey = ""
}

func (d *globalProviderDialog) currentURL() string {
	if d.baseURLs == nil {
		return ""
	}
	return d.baseURLs[d.protocol]
}

func (d *globalProviderDialog) setCurrentURL(v string) {
	if d.baseURLs == nil {
		d.baseURLs = map[string]string{}
	}
	d.baseURLs[d.protocol] = v
}

// loadGlobalProviders fetches Lithe's global provider list and refreshes cached masked keys.
func (m *Model) loadGlobalProviders() {
	src := m.globalProvidersSource()
	g := &m.globalProviders
	if src == nil {
		g.loaded, g.loading, g.answered = true, false, true
		return
	}
	g.loading, g.err = true, ""
	g.seq++
	seq := g.seq
	keyStore := m.opts.ProviderKeys
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(m.ctx, callTimeout)
		defer cancel()
		list, err := src.ListGlobalProviders(ctx)
		masks := map[string]string{}
		if err == nil && keyStore != nil {
			for _, p := range list {
				for _, acct := range p.Accounts {
					if secret, ok, kerr := keyStore.Get(ctx, p.ID, acct.ID); kerr == nil && ok && secret != "" {
						masks[p.ID+"/"+acct.ID] = credentials.MaskKey(secret)
					}
				}
			}
		}
		m.post(func() {
			if g.seq != seq {
				return
			}
			g.loading = false
			if err != nil {
				g.err = m.recordGlobalFailure("aiProviders.list", err)
				return
			}
			g.loaded, g.answered, g.err = true, true, ""
			g.providers = list
			g.keyMasks = masks
		})
	})
}

// openNewGlobalProvider opens the custom provider modal in add mode.
func (m *Model) openNewGlobalProvider() {
	if m.globalProviders.edit.saving {
		return
	}
	m.record("aiWindow.globalProviders.openNew")
	m.globalProviders.clearTransientSecrets()
	m.globalProviders.edit = globalProviderDialog{
		open:        true,
		enabled:     true,
		protocol:    agents.WireProtocolChatCompletions,
		baseURLs:    map[string]string{},
		fetchModels: true,
		modelFilter: "all",
	}
}

// openEditGlobalProvider opens the custom provider modal for an existing global provider.
func (m *Model) openEditGlobalProvider(id string) {
	g := &m.globalProviders
	if g.edit.saving {
		return
	}
	var target *agents.GlobalProvider
	for i := range g.providers {
		if g.providers[i].ID == id {
			target = &g.providers[i]
			break
		}
	}
	if target == nil {
		return
	}
	m.record("aiWindow.globalProviders.openEdit")
	g.clearTransientSecrets()

	urls := map[string]string{target.Protocol: target.BaseURL}
	for _, ep := range target.Endpoints {
		urls[ep.Protocol] = ep.BaseURL
	}
	accounts := make([]globalAccountDraft, 0, len(target.Accounts))
	for _, acct := range target.Accounts {
		masked := g.keyMasks[target.ID+"/"+acct.ID]
		accounts = append(accounts, globalAccountDraft{
			id:       acct.ID,
			label:    acct.Label,
			protocol: acct.Protocol,
			masked:   masked,
			hasKey:   masked != "",
		})
	}
	var iconCopy *agents.GlobalIcon
	if target.Icon != nil {
		cp := *target.Icon
		iconCopy = &cp
	}
	d := globalProviderDialog{
		open:          true,
		editingID:     target.ID,
		name:          target.Name,
		id:            target.ID,
		idEdited:      true,
		enabled:       target.IsEnabled(),
		protocol:      target.Protocol,
		baseURLs:      urls,
		trialModel:    target.TrialModel,
		skipTLSVerify: target.SkipTLSVerify,
		fetchModels:   target.ShouldFetchModels(),
		accounts:      accounts,
		activeAccount: target.ActiveAccount,
		icon:          iconCopy,
		iconPath:      target.IconPath,
		models:        slices.Clone(target.Models),
		modelFilter:   "all",
		modelResults:  map[string]ai.ProbeOutcome{},
	}
	g.edit = d
	if len(d.models) > 0 {
		m.refreshGlobalDialogFamilies()
	}
}

func (m *Model) closeGlobalProviderDialog() {
	if m.globalProviders.edit.saving {
		return
	}
	m.globalProviders.edit = globalProviderDialog{}
}

func (m *Model) openGlobalProviderImportDialog() {
	if m.globalProviders.importDialog.busy {
		return
	}
	m.globalProviders.importDialog = globalProviderImportDialog{open: true}
}

func (m *Model) closeGlobalProviderImportDialog() {
	if m.globalProviders.importDialog.busy {
		return
	}
	m.globalProviders.importDialog.open = false
}

// deriveProviderID builds a valid ASCII provider ID from the user's display name.
func deriveProviderID(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '.':
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == ' ' || r == '/':
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
		if b.Len() >= 64 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "custom-provider"
	}
	return out
}

func isValidGlobalProviderID(id string) bool {
	if len(id) == 0 || len(id) > maxProviderIDBytes {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			continue
		}
		return false
	}
	return true
}

func isValidGlobalEndpoint(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > maxEndpointBytes {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

func hostOfURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return strings.TrimSpace(raw)
	}
	return u.Host
}

func (m *Model) saveGlobalProviderDialog() {
	src := m.globalProvidersSource()
	if src == nil {
		return
	}
	g := &m.globalProviders
	d := &g.edit
	if !d.open || d.saving {
		return
	}
	name := strings.TrimSpace(d.name)
	if name == "" {
		d.problem = "desktop.aiWindow.globalProviders.problem.nameRequired"
		return
	}
	id := strings.TrimSpace(d.id)
	if id == "" && d.editingID == "" {
		id = deriveProviderID(name)
	}
	if !isValidGlobalProviderID(id) {
		d.problem = "desktop.aiWindow.globalProviders.problem.idInvalid"
		return
	}
	for _, existing := range g.providers {
		if existing.ID == id && existing.ID != d.editingID {
			d.problem = "desktop.aiWindow.globalProviders.problem.duplicateId"
			return
		}
	}
	mainURL := strings.TrimSpace(d.currentURL())
	if !isValidGlobalEndpoint(mainURL) {
		d.problem = "desktop.aiWindow.globalProviders.problem.urlInvalid"
		return
	}

	var endpoints []agents.GlobalEndpoint
	for _, proto := range agents.WireProtocols {
		if proto == d.protocol {
			continue
		}
		if u := strings.TrimSpace(d.baseURLs[proto]); u != "" {
			if !isValidGlobalEndpoint(u) {
				d.problem = "desktop.aiWindow.globalProviders.problem.urlInvalid"
				return
			}
			endpoints = append(endpoints, agents.GlobalEndpoint{Protocol: proto, BaseURL: u})
		}
	}

	// Build models list: merge comma-separated quick models text (if any) into d.models.
	models := slices.Clone(d.models)
	if text := strings.TrimSpace(d.modelsText); text != "" {
		seen := map[string]bool{}
		for _, mod := range models {
			seen[mod.ID] = true
		}
		for _, part := range strings.Split(text, ",") {
			mid := strings.TrimSpace(part)
			if mid == "" || seen[mid] {
				continue
			}
			seen[mid] = true
			models = append(models, agents.GlobalModel{ID: mid, Selected: true})
		}
	}

	// Build accounts list and key updates.
	var keyWrites []globalProviderKeyWrite
	var keyDeletes []string
	var accounts []agents.GlobalAccount
	activeAccount := d.activeAccount

	if d.editingID == "" && len(d.accounts) == 0 {
		if key := strings.TrimSpace(d.newKey); key != "" {
			accounts = append(accounts, agents.GlobalAccount{ID: "primary"})
			activeAccount = "primary"
			keyWrites = append(keyWrites, globalProviderKeyWrite{accountID: "primary", secret: key})
		}
	} else {
		for _, acct := range d.accounts {
			if acct.removed {
				if !acct.isNew {
					keyDeletes = append(keyDeletes, acct.id)
				}
				continue
			}
			accounts = append(accounts, agents.GlobalAccount{
				ID:       acct.id,
				Label:    strings.TrimSpace(acct.label),
				Protocol: acct.protocol,
			})
			if acct.dirty {
				if s := strings.TrimSpace(acct.secret); s != "" {
					keyWrites = append(keyWrites, globalProviderKeyWrite{accountID: acct.id, secret: s})
				}
			}
		}
		if len(accounts) == 0 {
			activeAccount = ""
		} else {
			found := false
			for _, a := range accounts {
				if a.ID == activeAccount {
					found = true
					break
				}
			}
			if !found {
				activeAccount = accounts[0].ID
			}
		}
	}

	enabled := d.enabled
	fetchModels := d.fetchModels
	var iconSpec *agents.GlobalIcon
	if !d.clearIcon && d.icon != nil {
		cp := *d.icon
		iconSpec = &cp
	}
	provider := agents.GlobalProvider{
		ID:            id,
		Name:          name,
		BaseURL:       mainURL,
		Protocol:      d.protocol,
		Enabled:       &enabled,
		Endpoints:     endpoints,
		Accounts:      accounts,
		ActiveAccount: activeAccount,
		Icon:          iconSpec,
		SkipTLSVerify: d.skipTLSVerify,
		FetchModels:   &fetchModels,
		TrialModel:    strings.TrimSpace(d.trialModel),
		Models:        models,
	}

	// The store refuses a key it cannot hold, and the provider is saved in Core before the keys
	// are written: checking every pending key first means a refused one changes nothing at all.
	for _, kw := range keyWrites {
		if verr := credentials.ValidateProviderKeySecret(kw.secret); verr != nil {
			d.problem = "desktop.aiWindow.globalProviders.problem.keyTooLarge"
			return
		}
	}

	d.problem = ""
	d.saving = true
	previousID := d.editingID
	var previous *agents.GlobalProvider
	if previousID != "" {
		for i := range g.providers {
			if g.providers[i].ID == previousID {
				cp := g.providers[i]
				previous = &cp
				break
			}
		}
	}
	pendingIcon := slices.Clone(d.pendingIconBytes)
	clearIcon := d.clearIcon
	if len(pendingIcon) > 0 || clearIcon {
		// Only setIcon may publish the file reference or remove the old file.
		// Keep the committed icon until the key writes have succeeded.
		provider.Icon = nil
		if previous != nil {
			provider.Icon = previous.Icon
		}
	}
	keyStore := m.opts.ProviderKeys
	m.record("aiWindow.globalProviders.save")

	m.spawn(func() {
		ctx, cancel := context.WithTimeout(userAction(m.ctx, "globalProviders.save"), callTimeout)
		defer cancel()
		if keyStore != nil {
			release, err := keyStore.BeginEdit()
			if err != nil {
				m.post(func() {
					g.edit.saving = false
					g.edit.problem = m.recordGlobalFailure("aiProviders.save", err)
				})
				return
			}
			defer release()
		}
		list, err := src.SaveGlobalProvider(ctx, provider, previousID)
		providerSaved := err == nil
		var undoKeys func(context.Context) error
		if err == nil && keyStore != nil {
			undoKeys, err = saveGlobalProviderKeys(ctx, keyStore, id, previousID, keyWrites, keyDeletes)
		}
		if err == nil && (len(pendingIcon) > 0 || clearIcon) {
			if updated, ierr := src.SetGlobalProviderIcon(ctx, id, pendingIcon); ierr != nil {
				err = ierr
			} else {
				list = updated
			}
		}
		if err != nil {
			// A save that reports failure leaves the provider and every key as they were: the
			// keys go back to the values they had, and the provider list to the entry the
			// dialog opened.
			// Preserve the user origin, not the failed operation's deadline.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
			defer cancel()
			if undoKeys != nil {
				if uerr := undoKeys(ctx); uerr != nil {
					err = errors.Join(err, uerr)
				}
			}
			if providerSaved {
				var rerr error
				if previous != nil {
					_, rerr = src.SaveGlobalProvider(ctx, *previous, id)
				} else {
					_, rerr = src.RemoveGlobalProvider(ctx, id)
				}
				if rerr != nil {
					err = errors.Join(err, rerr)
				}
			}
		}
		m.post(func() {
			g.edit.saving = false
			if err != nil {
				g.edit.problem = m.recordGlobalFailure("aiProviders.save", err)
				return
			}
			g.providers = list
			g.edit = globalProviderDialog{}
			if previousID != "" && previousID != id {
				m.rereadProviders()
			}
			m.loadGlobalProviders()
		})
	})
}

// globalProviderKeyWrite is one account secret the dialog's save writes to the key store.
type globalProviderKeyWrite struct {
	accountID string
	secret    string
}

// saveGlobalProviderKeys writes the dialog's key changes — the provider's keys follow a renamed
// ID, the accounts the user removed lose their secrets, and the accounts they typed get theirs —
// and returns the function that puts the store back. Every value the save is about to change is
// read first, so a write that fails part way through can restore each one.
func saveGlobalProviderKeys(
	ctx context.Context,
	store *credentials.ProviderKeyStore,
	id, previousID string,
	writes []globalProviderKeyWrite,
	deletes []string,
) (func(context.Context) error, error) {
	oldID := previousID
	if oldID == "" {
		oldID = id
	}
	moved := oldID != id
	if !moved && len(writes) == 0 && len(deletes) == 0 {
		return nil, nil
	}

	type savedSecret struct {
		accountID string
		secret    string
		had       bool
	}
	accounts := make([]string, 0, len(writes)+len(deletes))
	for _, kw := range writes {
		accounts = append(accounts, kw.accountID)
	}
	for _, accountID := range deletes {
		if !slices.Contains(accounts, accountID) {
			accounts = append(accounts, accountID)
		}
	}
	saved := make([]savedSecret, 0, len(accounts))
	for _, accountID := range accounts {
		secret, ok, err := store.Get(ctx, oldID, accountID)
		if err != nil {
			return nil, err
		}
		saved = append(saved, savedSecret{accountID: accountID, secret: secret, had: ok})
	}
	undo := func(ctx context.Context) error {
		var failures []error
		for _, entry := range saved {
			var uerr error
			if entry.had {
				uerr = store.Set(ctx, id, entry.accountID, entry.secret)
			} else {
				uerr = store.Delete(ctx, id, entry.accountID)
			}
			if uerr != nil {
				failures = append(failures, uerr)
			}
		}
		if moved {
			if rerr := store.RenameProvider(ctx, id, oldID); rerr != nil {
				failures = append(failures, rerr)
			}
		}
		return errors.Join(failures...)
	}

	if moved {
		if rerr := store.RenameProvider(ctx, oldID, id); rerr != nil {
			return undo, rerr
		}
	}
	for _, kw := range writes {
		if werr := store.Set(ctx, id, kw.accountID, kw.secret); werr != nil {
			return undo, werr
		}
	}
	for _, accountID := range deletes {
		if derr := store.Delete(ctx, id, accountID); derr != nil {
			return undo, derr
		}
	}
	return undo, nil
}

func (m *Model) toggleGlobalProviderEnabled(id string, on bool) {
	src := m.globalProvidersSource()
	g := &m.globalProviders
	if src == nil || g.busy(id) {
		return
	}
	var target *agents.GlobalProvider
	for i := range g.providers {
		if g.providers[i].ID == id {
			cp := g.providers[i]
			target = &cp
			break
		}
	}
	if target == nil || target.IsEnabled() == on {
		return
	}
	enabled := on
	target.Enabled = &enabled
	if g.pending == nil {
		g.pending = map[string]int{}
	}
	g.pending[id]++
	m.record("aiWindow.globalProviders.toggle")
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(userAction(m.ctx, "globalProviders.toggle"), callTimeout)
		defer cancel()
		list, err := src.SaveGlobalProvider(ctx, *target, id)
		m.post(func() {
			g.pending[id]--
			if err != nil {
				g.notice = m.recordGlobalFailure("aiProviders.save", err)
				return
			}
			g.providers = list
		})
	})
}

func (m *Model) askRemoveGlobalProvider(id, name string) {
	if m.globalProviders.edit.saving {
		return
	}
	m.globalProviders.confirmRemove = globalProviderConfirmRemove{open: true, id: id, name: name}
}

func (m *Model) confirmRemoveGlobalProvider() {
	src := m.globalProvidersSource()
	g := &m.globalProviders
	if g.edit.saving {
		return
	}
	id := g.confirmRemove.id
	g.confirmRemove = globalProviderConfirmRemove{}
	if src == nil || id == "" {
		return
	}
	g.edit = globalProviderDialog{}
	g.clearTransientSecrets()
	if g.pending == nil {
		g.pending = map[string]int{}
	}
	g.pending[id]++
	keyStore := m.opts.ProviderKeys
	m.record("aiWindow.globalProviders.remove")
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(userAction(m.ctx, "globalProviders.remove"), callTimeout)
		defer cancel()
		if keyStore != nil {
			release, err := keyStore.BeginEdit()
			if err != nil {
				m.post(func() {
					g.pending[id]--
					g.notice = m.recordGlobalFailure("aiProviders.remove", err)
				})
				return
			}
			defer release()
		}
		list, err := src.RemoveGlobalProvider(ctx, id)
		if err == nil && keyStore != nil {
			if derr := keyStore.DeleteProvider(ctx, id); derr != nil {
				err = derr
			}
		}
		m.post(func() {
			g.pending[id]--
			if err != nil {
				g.notice = m.recordGlobalFailure("aiProviders.remove", err)
				return
			}
			g.providers = list
			m.loadGlobalProviders()
		})
	})
}

func (m *Model) duplicateGlobalProviderFromDialog() {
	d := &m.globalProviders.edit
	if !d.open || d.saving || d.editingID == "" {
		return
	}
	base := d.id + "-copy"
	candidate := base
	for i := 2; ; i++ {
		taken := false
		for _, p := range m.globalProviders.providers {
			if p.ID == candidate {
				taken = true
				break
			}
		}
		if !taken {
			break
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	d.editingID = ""
	d.id = candidate
	d.name = d.name + " Copy"
	d.accounts = nil
	d.activeAccount = ""
	d.icon = nil
	d.iconPath = ""
	d.pendingIconBytes = nil
	d.pendingIconBitmap = gfx.Icon{}
	d.problem = ""
	m.record("aiWindow.globalProviders.duplicate")
}

// revealGlobalRowKey reads and temporarily shows a provider's active key on the list row.
func (m *Model) revealGlobalRowKey(providerID, accountID string) {
	g := &m.globalProviders
	if g.busy(providerID) {
		return
	}
	key := providerID + "/" + accountID
	if g.revealedRowKey == key {
		g.clearTransientSecrets()
		return
	}
	keyStore := m.opts.ProviderKeys
	if keyStore == nil {
		return
	}
	m.record("aiWindow.globalProviders.revealKey")
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(m.ctx, callTimeout)
		defer cancel()
		secret, ok, err := keyStore.Get(ctx, providerID, accountID)
		m.post(func() {
			if g.busy(providerID) {
				return
			}
			if _, exists := m.globalProviderByID(providerID); !exists {
				return
			}
			if err != nil {
				g.notice = m.recordGlobalFailure("providerKeys.get", err)
				return
			}
			if ok {
				g.revealedRowKey = key
				g.revealedRowSecret = secret
			}
		})
	})
}

// copyGlobalKey reads an account's key from the store (or draft) and copies it to the clipboard.
func (m *Model) copyGlobalKey(providerID, accountID, draftSecret string) {
	clipboard := m.opts.Clipboard
	if clipboard == nil || m.globalProviders.busy(providerID) {
		return
	}
	m.record("aiWindow.globalProviders.copyKey")
	if strings.TrimSpace(draftSecret) != "" {
		if err := clipboard(draftSecret); err != nil {
			m.globalProviders.notice = m.recordGlobalFailure("clipboard.write", err)
			return
		}
		m.globalProviders.copiedKey = providerID + "/" + accountID
		return
	}
	keyStore := m.opts.ProviderKeys
	if keyStore == nil {
		return
	}
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(m.ctx, callTimeout)
		defer cancel()
		secret, ok, err := keyStore.Get(ctx, providerID, accountID)
		if err == nil && ok {
			err = clipboard(secret)
		}
		m.post(func() {
			if err != nil {
				m.globalProviders.notice = m.recordGlobalFailure("clipboard.write", err)
				return
			}
			if ok {
				m.globalProviders.copiedKey = providerID + "/" + accountID
			}
		})
	})
}

// revealDialogAccount toggles plaintext visibility for one account inside the edit modal.
func (m *Model) revealDialogAccount(index int) {
	d := &m.globalProviders.edit
	if !d.open || d.saving || index < 0 || index >= len(d.accounts) {
		return
	}
	acct := &d.accounts[index]
	if acct.revealed {
		acct.revealed = false
		return
	}
	if acct.secret != "" || acct.isNew || m.opts.ProviderKeys == nil || d.editingID == "" {
		acct.revealed = true
		return
	}
	providerID, accountID := d.editingID, acct.id
	keyStore := m.opts.ProviderKeys
	m.record("aiWindow.globalProviders.revealKey")
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(m.ctx, callTimeout)
		defer cancel()
		secret, ok, err := keyStore.Get(ctx, providerID, accountID)
		m.post(func() {
			cur := &m.globalProviders.edit
			if !cur.open || cur.saving || cur.editingID != providerID {
				return
			}
			if err != nil {
				cur.problem = m.recordGlobalFailure("providerKeys.get", err)
				return
			}
			if index < len(cur.accounts) && cur.accounts[index].id == accountID {
				if ok {
					cur.accounts[index].secret = secret
					cur.accounts[index].masked = credentials.MaskKey(secret)
				}
				cur.accounts[index].revealed = true
			}
		})
	})
}

func (m *Model) addDialogAccount() {
	d := &m.globalProviders.edit
	if !d.open || d.saving {
		return
	}
	id := fmt.Sprintf("key-%d", len(d.accounts)+1)
	for {
		exists := false
		for _, a := range d.accounts {
			if a.id == id {
				exists = true
				break
			}
		}
		if !exists {
			break
		}
		id += "x"
	}
	d.accounts = append(d.accounts, globalAccountDraft{
		id:       id,
		protocol: d.protocol,
		editing:  true,
		dirty:    true,
		isNew:    true,
		revealed: true,
	})
	if d.activeAccount == "" {
		d.activeAccount = id
	}
}

// resolveDialogKeys builds a protocol -> secret lookup for probing from the current dialog draft
// and (for unchanged accounts) the ProviderKeyStore.
func (m *Model) resolveDialogKeys(ctx context.Context, d globalProviderDialog) map[string]string {
	out := map[string]string{}
	if d.editingID == "" && len(d.accounts) == 0 {
		if k := strings.TrimSpace(d.newKey); k != "" {
			for _, proto := range agents.WireProtocols {
				out[proto] = k
			}
		}
		return out
	}
	// Active account takes precedence; protocol-specific accounts match their own protocol.
	order := make([]globalAccountDraft, 0, len(d.accounts))
	for _, a := range d.accounts {
		if !a.removed && a.id == d.activeAccount {
			order = append(order, a)
		}
	}
	for _, a := range d.accounts {
		if !a.removed && a.id != d.activeAccount {
			order = append(order, a)
		}
	}
	for _, acct := range order {
		secret := strings.TrimSpace(acct.secret)
		if secret == "" && !acct.isNew && m.opts.ProviderKeys != nil && d.editingID != "" {
			if loaded, ok, err := m.opts.ProviderKeys.Get(ctx, d.editingID, acct.id); err == nil && ok {
				secret = strings.TrimSpace(loaded)
			}
		}
		if secret == "" {
			continue
		}
		if acct.protocol != "" {
			if _, exists := out[acct.protocol]; !exists {
				out[acct.protocol] = secret
			}
		} else {
			for _, proto := range agents.WireProtocols {
				if _, exists := out[proto]; !exists {
					out[proto] = secret
				}
			}
		}
	}
	return out
}

func (d globalProviderDialog) probeSnapshot() globalProviderDialog {
	d.accounts = slices.Clone(d.accounts)
	d.baseURLs = maps.Clone(d.baseURLs)
	return d
}

// detectGlobalProviderProtocols probes all four base protocols from the edit modal.
func (m *Model) detectGlobalProviderProtocols() {
	d := &m.globalProviders.edit
	if !d.open || d.saving || d.detecting || m.opts.ProbeKernel == nil {
		return
	}
	baseURL := strings.TrimSpace(d.currentURL())
	if !isValidGlobalEndpoint(baseURL) {
		d.problem = "desktop.aiWindow.globalProviders.problem.urlInvalid"
		return
	}
	var endpoints []ai.DetectEndpoint
	for _, proto := range agents.WireProtocols {
		if u := strings.TrimSpace(d.baseURLs[proto]); u != "" && isValidGlobalEndpoint(u) {
			endpoints = append(endpoints, ai.DetectEndpoint{Protocol: proto, BaseURL: u})
		}
	}
	trial := strings.TrimSpace(d.trialModel)
	if trial == "" {
		for _, mod := range d.models {
			if mod.Selected {
				trial = mod.ID
				break
			}
		}
		if trial == "" && len(d.models) > 0 {
			trial = d.models[0].ID
		}
	}
	d.probeSeq++
	seq := d.probeSeq
	d.detecting, d.detectErr, d.problem = true, "", ""
	snap := d.probeSnapshot()
	kernel := m.opts.ProbeKernel
	m.record("aiWindow.globalProviders.detect")

	m.spawn(func() {
		ctx, cancel := context.WithTimeout(userAction(m.ctx, "globalProviders.detect"), 45*callTimeout/30)
		defer cancel()
		keys := m.resolveDialogKeys(ctx, snap)
		rows, err := ai.DetectProtocols(ctx, kernel, baseURL, endpoints, trial, func(proto string) string {
			// A protocol without an endpoint of its own is probed against the active tab's
			// endpoint, which may belong to another operator: its key stays out of that probe.
			if globalModelEndpoint(snap.baseURLs, snap.protocol, proto) == "" {
				return ""
			}
			return keys[proto]
		}, snap.skipTLSVerify)
		m.post(func() {
			cur := &m.globalProviders.edit
			if !cur.open || cur.probeSeq != seq {
				return
			}
			cur.detecting = false
			if err != nil {
				cur.detectErr = m.recordGlobalFailure("ai.providerProbe.detect", err)
				return
			}
			cur.detectionRows = rows
		})
	})
}

// adoptDetectedProtocols adopts the working protocol and endpoints from the latest detection table.
func (m *Model) adoptDetectedProtocols() {
	d := &m.globalProviders.edit
	if !d.open || d.saving {
		return
	}
	if d.baseURLs == nil {
		d.baseURLs = map[string]string{}
	}
	firstOK := ""
	for _, row := range d.detectionRows {
		if row.Result.Category == "ok" && !row.NeedsModel {
			if firstOK == "" {
				firstOK = row.Protocol
			}
			if row.BaseURL != "" {
				d.baseURLs[row.Protocol] = row.BaseURL
			}
		}
	}
	if firstOK != "" {
		d.protocol = firstOK
		m.record("aiWindow.globalProviders.adoptDetected")
	}
}

// fetchGlobalProviderModels lists models from the active protocol endpoint.
func (m *Model) fetchGlobalProviderModels() {
	d := &m.globalProviders.edit
	if !d.open || d.saving || d.fetchingModels || m.opts.ProbeKernel == nil {
		return
	}
	baseURL := strings.TrimSpace(d.currentURL())
	if !isValidGlobalEndpoint(baseURL) {
		d.problem = "desktop.aiWindow.globalProviders.problem.urlInvalid"
		return
	}
	d.probeSeq++
	seq := d.probeSeq
	d.fetchingModels, d.problem, d.fetched = true, "", nil
	snap := d.probeSnapshot()
	kernel := m.opts.ProbeKernel
	m.record("aiWindow.globalProviders.fetchModels")

	m.spawn(func() {
		ctx, cancel := context.WithTimeout(userAction(m.ctx, "globalProviders.fetchModels"), callTimeout)
		defer cancel()
		keys := m.resolveDialogKeys(ctx, snap)
		ans, err := ai.FetchProviderModels(ctx, kernel, snap.protocol, baseURL, keys[snap.protocol], snap.skipTLSVerify)
		m.post(func() {
			cur := &m.globalProviders.edit
			if !cur.open || cur.probeSeq != seq {
				return
			}
			cur.fetchingModels = false
			if err != nil {
				cur.problem = m.recordGlobalFailure("ai.providerProbe.listModels", err)
				return
			}
			if ans.Result.Category != "ok" {
				cur.problem = "probe:" + ans.Result.Category
				return
			}
			selectedBefore := map[string]bool{}
			for _, old := range cur.models {
				if old.Selected {
					selectedBefore[old.ID] = true
				}
			}
			next := make([]agents.GlobalModel, 0, len(ans.Models))
			for _, item := range ans.Models {
				next = append(next, agents.GlobalModel{
					ID:            item.ID,
					Name:          item.Name,
					ContextWindow: item.ContextWindow,
					Protocol:      snap.protocol,
					Selected:      selectedBefore[item.ID],
				})
			}
			cur.fetched = compareModels(cur.models, next)
			cur.models = next
			m.refreshGlobalDialogFamilies()
		})
	})
}

// modelsFetched is what a fetch of a provider's models changed: how many it lists, whether there was
// a list before it, and how many models are new to that list or gone from it.
type modelsFetched struct {
	total, added, gone int
	first              bool
}

// compareModels says how next, the models a provider lists now, differs from the list before it.
func compareModels(before, next []agents.GlobalModel) *modelsFetched {
	ids := func(models []agents.GlobalModel) map[string]bool {
		set := make(map[string]bool, len(models))
		for _, model := range models {
			set[model.ID] = true
		}
		return set
	}
	old, now := ids(before), ids(next)
	f := &modelsFetched{total: len(now), first: len(before) == 0}
	for id := range now {
		if !old[id] {
			f.added++
		}
	}
	for id := range old {
		if !now[id] {
			f.gone++
		}
	}
	return f
}

// globalModelEndpoint is the endpoint a model of modelProtocol is probed against: its own
// protocol's endpoint, or the active tab's when it speaks that tab's protocol. It is empty when
// the model speaks another protocol whose endpoint the user cleared; such a model must not fall
// back to the active tab's endpoint, since that host may be another operator's and would receive
// a key that was typed for this protocol's service.
func globalModelEndpoint(baseURLs map[string]string, activeProtocol, modelProtocol string) string {
	proto := modelProtocol
	if proto == "" {
		proto = activeProtocol
	}
	if ep := strings.TrimSpace(baseURLs[proto]); ep != "" {
		return ep
	}
	if proto == activeProtocol {
		return strings.TrimSpace(baseURLs[activeProtocol])
	}
	return ""
}

// testGlobalProviderModels tests each selected model (or the trial model) one by one.
func (m *Model) testGlobalProviderModels(selectedOnly bool) {
	d := &m.globalProviders.edit
	if !d.open || d.saving || d.testingModels || m.opts.ProbeKernel == nil {
		return
	}
	baseURL := strings.TrimSpace(d.currentURL())
	if !isValidGlobalEndpoint(baseURL) {
		d.problem = "desktop.aiWindow.globalProviders.problem.urlInvalid"
		return
	}
	var targets []agents.GlobalModel
	for _, mod := range d.models {
		if !selectedOnly || mod.Selected {
			targets = append(targets, mod)
		}
	}
	if len(targets) == 0 {
		if trial := strings.TrimSpace(d.trialModel); trial != "" {
			targets = append(targets, agents.GlobalModel{ID: trial, Protocol: d.protocol})
		}
	}
	if len(targets) == 0 {
		d.problem = "desktop.aiWindow.globalProviders.problem.modelRequired"
		return
	}
	// Every model is tested against its own protocol's endpoint: one of another protocol than
	// the active tab whose endpoint the user cleared is refused here, before any key leaves,
	// rather than sent to the active tab's endpoint and whatever operator runs it.
	for _, mod := range targets {
		if globalModelEndpoint(d.baseURLs, d.protocol, mod.Protocol) == "" {
			d.problem = "desktop.aiWindow.globalProviders.problem.endpointRequired"
			return
		}
	}
	d.probeSeq++
	seq := d.probeSeq
	d.testingModels, d.problem, d.modelsSummary = true, "", ""
	if d.modelResults == nil {
		d.modelResults = map[string]ai.ProbeOutcome{}
	}
	snap := d.probeSnapshot()
	kernel := m.opts.ProbeKernel
	m.record("aiWindow.globalProviders.testModels")

	m.spawn(func() {
		ctx, cancel := context.WithTimeout(userAction(m.ctx, "globalProviders.testModels"), 4*callTimeout)
		defer cancel()
		keys := m.resolveDialogKeys(ctx, snap)
		results := make(map[string]ai.ProbeOutcome, len(targets))
		working := 0
		for _, mod := range targets {
			if ctx.Err() != nil {
				break
			}
			proto := mod.Protocol
			if proto == "" {
				proto = snap.protocol
			}
			ep := globalModelEndpoint(snap.baseURLs, snap.protocol, mod.Protocol)
			if ep == "" {
				// The check before the probe only let models with an endpoint of their own
				// through, so this model cannot be tested.
				results[mod.ID] = ai.ProbeOutcome{Category: "noEndpoint"}
				continue
			}
			outcome, err := ai.TestProviderModel(ctx, kernel, proto, ep, mod.ID, keys[proto], snap.skipTLSVerify)
			if err != nil {
				results[mod.ID] = ai.ProbeOutcome{Category: "connectFailed"}
				continue
			}
			results[mod.ID] = outcome
			if outcome.Category == "ok" {
				working++
			}
		}
		total := len(targets)
		m.post(func() {
			cur := &m.globalProviders.edit
			if !cur.open || cur.probeSeq != seq {
				return
			}
			cur.testingModels = false
			if cur.modelResults == nil {
				cur.modelResults = map[string]ai.ProbeOutcome{}
			}
			for id, outcome := range results {
				cur.modelResults[id] = outcome
			}
			if working == total && total > 0 {
				cur.modelsSummary = fmt.Sprintf("all:%d", total)
			} else {
				cur.modelsSummary = fmt.Sprintf("part:%d:%d", working, total)
			}
		})
	})
}

func (m *Model) refreshGlobalDialogFamilies() {
	d := &m.globalProviders.edit
	if m.opts.ProbeKernel == nil || len(d.models) == 0 {
		d.latestIDs = nil
		return
	}
	ids := make([]string, len(d.models))
	for i, mod := range d.models {
		ids[i] = mod.ID
	}
	kernel := m.opts.ProbeKernel
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(m.ctx, callTimeout)
		defer cancel()
		families, err := kernel.ProviderModelFamilies(ctx, ids)
		if err != nil {
			return
		}
		latest := make(map[string]bool, len(families))
		for _, fam := range families {
			if len(fam.Models) > 0 {
				latest[fam.Models[0]] = true
			}
		}
		m.post(func() {
			if m.globalProviders.edit.open {
				m.globalProviders.edit.latestIDs = latest
			}
		})
	})
}

func (m *Model) fetchGlobalProviderIcon() {
	d := &m.globalProviders.edit
	if !d.open || d.saving || d.fetchingIcon || m.opts.ProbeKernel == nil {
		return
	}
	baseURL := strings.TrimSpace(d.currentURL())
	if !isValidGlobalEndpoint(baseURL) {
		d.iconErr = "desktop.aiWindow.globalProviders.problem.urlInvalid"
		return
	}
	d.fetchingIcon, d.iconErr = true, ""
	skipTLS := d.skipTLSVerify
	kernel := m.opts.ProbeKernel
	m.record("aiWindow.globalProviders.fetchIcon")
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(userAction(m.ctx, "globalProviders.fetchIcon"), callTimeout)
		defer cancel()
		data, err := ai.FetchProviderIcon(ctx, kernel, baseURL, skipTLS)
		var bmp gfx.Icon
		if err == nil {
			bmp, _ = decodeProviderBitmap(data)
		}
		m.post(func() {
			cur := &m.globalProviders.edit
			if !cur.open {
				return
			}
			cur.fetchingIcon = false
			if cur.saving {
				return
			}
			if err != nil {
				cur.iconErr = "desktop.aiWindow.globalProviders.iconFetchFailed"
				return
			}
			cur.pendingIconBytes = data
			cur.pendingIconBitmap = bmp
			cur.clearIcon = false
			cur.icon = &agents.GlobalIcon{Kind: "file", Format: "png"}
		})
	})
}

func (m *Model) chooseGlobalProviderIconFile() {
	if m.globalProviders.edit.saving {
		return
	}
	choose := m.opts.ChooseImageFile
	if choose == nil {
		return
	}
	title := i18n.Shared(m.lang(), "desktop.aiWindow.globalProviders.chooseImage")
	m.record("aiWindow.globalProviders.chooseIcon")
	m.spawn(func() {
		path, err := choose(title)
		if err != nil || path == "" {
			return
		}
		data, rerr := os.ReadFile(path)
		var bmp gfx.Icon
		valid := rerr == nil && len(data) > 0 && len(data) <= maxGlobalIconFileBytes && isRasterIconHeader(data)
		if valid {
			bmp, _ = decodeProviderBitmap(data)
		}
		m.post(func() {
			cur := &m.globalProviders.edit
			if !cur.open || cur.saving {
				return
			}
			if !valid {
				cur.iconErr = "desktop.aiWindow.globalProviders.iconInvalidFile"
				return
			}
			cur.iconErr = ""
			cur.pendingIconBytes = data
			cur.pendingIconBitmap = bmp
			cur.clearIcon = false
			cur.icon = &agents.GlobalIcon{Kind: "file", Format: "png"}
		})
	})
}

func isRasterIconHeader(b []byte) bool {
	if bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return true
	}
	if len(b) >= 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff {
		return true
	}
	if len(b) >= 4 && b[0] == 0 && b[1] == 0 && b[2] == 1 && b[3] == 0 {
		return true
	}
	if len(b) > 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")) {
		return true
	}
	return bytes.HasPrefix(b, []byte("GIF87a")) || bytes.HasPrefix(b, []byte("GIF89a"))
}

// globalIconBitmapIDPrefix keeps global provider icon bitmaps disjoint from plugin icons ("GPrv").
const globalIconBitmapIDPrefix uint64 = 0x4750727600000000

var globalIconBitmapSeq atomic.Uint64

func decodeProviderBitmap(data []byte) (gfx.Icon, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return gfx.Icon{}, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxGlobalIconDimension || cfg.Height > maxGlobalIconDimension {
		return gfx.Icon{}, errors.New("icon dimensions out of bounds")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return gfx.Icon{}, err
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	pix := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, a := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			off := (y*w + x) * 4
			// Viva bitmaps use BGRA premultiplied bytes.
			pix[off+0] = byte(b >> 8)
			pix[off+1] = byte(g >> 8)
			pix[off+2] = byte(r >> 8)
			pix[off+3] = byte(a >> 8)
		}
	}
	id := globalIconBitmapIDPrefix | globalIconBitmapSeq.Add(1)
	return gfx.Icon{
		ViewBox:    float32(w),
		ViewHeight: float32(h),
		Bitmap:     &gfx.Bitmap{ID: id, Width: w, Height: h, Pix: pix},
	}, nil
}

func (g *globalProvidersModel) cachedFileIcon(path string) (gfx.Icon, bool) {
	if path == "" {
		return gfx.Icon{}, false
	}
	if g.iconCache == nil {
		g.iconCache = map[string]gfx.Icon{}
	}
	if bmp, ok := g.iconCache[path]; ok {
		return bmp, bmp.Bitmap != nil
	}
	if len(g.iconCache) >= maxGlobalIconCache {
		g.iconCache = map[string]gfx.Icon{}
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > maxGlobalIconFileBytes {
		g.iconCache[path] = gfx.Icon{}
		return gfx.Icon{}, false
	}
	bmp, err := decodeProviderBitmap(data)
	if err != nil {
		g.iconCache[path] = gfx.Icon{}
		return gfx.Icon{}, false
	}
	g.iconCache[path] = bmp
	return bmp, true
}

// importAgentProvider copies one custom provider from an installed agent's CLI config into Lithe's global list.
func (m *Model) importAgentProvider(agentKey string, srcProvider agents.ModelProvider) {
	src := m.globalProvidersSource()
	g := &m.globalProviders
	if src == nil || g.importDialog.busy || !isValidGlobalEndpoint(srcProvider.BaseURL) {
		return
	}
	protocol := mapCLIProtocolToWire(srcProvider.Protocol)
	id := srcProvider.ID
	if !isValidGlobalProviderID(id) {
		id = deriveProviderID(srcProvider.Name)
	}
	candidate := id
	for i := 2; ; i++ {
		taken := false
		for _, p := range g.providers {
			if p.ID == candidate {
				taken = true
				break
			}
		}
		if !taken {
			break
		}
		candidate = fmt.Sprintf("%s-%d", id, i)
	}
	name := srcProvider.Name
	if name == "" {
		name = srcProvider.ID
	}
	var models []agents.GlobalModel
	if srcProvider.Model != "" {
		models = append(models, agents.GlobalModel{ID: srcProvider.Model, Protocol: protocol, Selected: true})
	}
	enabled := true
	entry := agents.GlobalProvider{
		ID:       candidate,
		Name:     name,
		BaseURL:  srcProvider.BaseURL,
		Protocol: protocol,
		Enabled:  &enabled,
		Models:   models,
	}
	g.importDialog.busy = true
	g.importDialog.err = ""
	importKey := agentKey + "/" + srcProvider.ID
	m.record("aiWindow.globalProviders.import")
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(userAction(m.ctx, "globalProviders.import"), callTimeout)
		defer cancel()
		list, err := src.SaveGlobalProvider(ctx, entry, "")
		m.post(func() {
			g.importDialog.busy = false
			if err != nil {
				g.importDialog.err = m.recordGlobalFailure("aiProviders.save", err)
				return
			}
			if g.importDialog.imported == nil {
				g.importDialog.imported = map[string]bool{}
			}
			g.importDialog.imported[importKey] = true
			g.providers = list
		})
	})
}

func mapCLIProtocolToWire(proto string) string {
	lower := strings.ToLower(strings.TrimSpace(proto))
	switch {
	case strings.Contains(lower, "response"):
		return agents.WireProtocolResponses
	case strings.Contains(lower, "anthropic"), strings.Contains(lower, "claude"):
		return agents.WireProtocolAnthropicMessages
	case strings.Contains(lower, "gemini"), strings.Contains(lower, "google"):
		return agents.WireProtocolGeminiGenerateContent
	default:
		return agents.WireProtocolChatCompletions
	}
}

func formatContextTokens(tokens uint64) string {
	if tokens == 0 {
		return ""
	}
	if tokens >= 1_000_000 {
		v := float64(tokens) / 1_000_000
		if v == float64(int(v)) {
			return fmt.Sprintf("%dM", int(v))
		}
		return fmt.Sprintf("%.1fM", v)
	}
	if tokens >= 1_000 {
		return strconv.FormatUint(tokens/1_000, 10) + "K"
	}
	return strconv.FormatUint(tokens, 10)
}

// applyGlobalModel writes a model from Lithe's global provider list into an agent's CLI
// configuration via Core (agentProviders.useGlobalModel). The active API key is read from
// ProviderKeyStore on the background goroutine and passed directly to Core without logging.
func (m *Model) applyGlobalModel(agent, providerID, modelID string) {
	src := m.opts.GlobalProviders
	if src == nil || agent == "" || providerID == "" || modelID == "" {
		return
	}
	item := fieldKey(agent, agents.ProviderOpSetModel)
	p := &m.providers
	if p.busy(item) {
		return
	}
	provider, ok := m.globalProviderByID(providerID)
	if !ok {
		return
	}
	wire := ""
	if owner, ok := m.providers.providersAgent(agent); ok {
		wire = matchedGlobalWire(owner, provider, modelID)
	}
	accountID := provider.AccountForWire(wire)
	keyStore := m.opts.ProviderKeys
	var applied agents.GlobalModelApplied
	p.run(m, item, "agentProviders.useGlobalModel", func(ctx context.Context, _ Source) error {
		var secret string
		if keyStore != nil && accountID != "" {
			if s, ok, err := keyStore.Get(ctx, providerID, accountID); err == nil && ok {
				secret = s
			}
		}
		var err error
		applied, err = src.UseGlobalModel(ctx, agent, providerID, modelID, secret)
		return err
	}, func() {
		m.record("aiWindow.providers.useGlobalModel")
		m.showReplaced(agent, applied.Replaced)
		title := i18n.SharedFormat(m.lang(), "desktop.aiWindow.toast.written", map[string]string{"agents": m.agentName(agent)})
		if m.hasBackup(agent) {
			m.written(title)
			return
		}
		if p.toasts == nil {
			p.toasts = map[string]string{}
		}
		p.toasts[agent] = title
	})
}

// globalProviderByID returns a copy of the global provider with id from the last read list.
func (m *Model) globalProviderByID(id string) (agents.GlobalProvider, bool) {
	for _, gp := range m.globalProviders.providers {
		if gp.ID == id {
			return gp, true
		}
	}
	return agents.GlobalProvider{}, false
}

// The command accepts 512 IDs per array; an agent can activate up to 1024.
const (
	globalActivationPage  = 512
	maxActiveGlobalModels = 1024
)

// Avoid starting a multi-request activation that cannot fit. Core remains
// authoritative for the current snapshot and the CLI's retained model.
func (m *Model) activationBatchFits(owner agents.ProvidersAgent, changes []globalActivation) bool {
	total := len(owner.ActiveGlobalModels)
	for _, change := range changes {
		total += len(change.activate)
		if total > maxActiveGlobalModels {
			return false
		}
		if owner.ListKeptBy != agents.ListKeptByCLI || !owner.Supports(agents.ProviderOpSetProviderModels) {
			continue
		}
		// A model without a protocol pin occupies a slot on every wire.
		provider, _ := m.globalProviderByID(change.providerID)
		pins := make(map[string]string, len(provider.Models))
		for _, model := range provider.Models {
			pins[model.ID] = model.Protocol
		}
		counts := make(map[string]int)
		for _, key := range owner.ActiveGlobalModels {
			id, model, _ := strings.Cut(key, "/")
			if wire, listed := pins[model]; id == change.providerID && listed {
				counts[wire]++
			}
		}
		for _, model := range change.activate {
			counts[pins[model]]++
		}
		for wire, count := range counts {
			if wire != "" {
				count += counts[""]
			}
			if count > globalActivationPage {
				return false
			}
		}
	}
	return true
}

// globalActivation is one provider's part of an activation change: the models of providerID to
// activate and deactivate for an agent, and the account whose key goes with the CLI's entry.
type globalActivation struct {
	providerID string
	accountID  string
	activate   []string
	deactivate []string
}

// newGlobalActivation starts the activation change of providerID for agent, choosing the account
// whose key Core hands to the plugin when it writes the CLI's entry of the provider.
func (m *Model) newGlobalActivation(agent, providerID string) globalActivation {
	a := globalActivation{providerID: providerID}
	provider, ok := m.globalProviderByID(providerID)
	if !ok {
		return a
	}
	wire := ""
	if owner, ok := m.providers.providersAgent(agent); ok {
		wire = globalEntryWire(owner, provider)
	}
	a.accountID = provider.AccountForWire(wire)
	return a
}

// activateGlobalModels sends activation changes of global provider models for agent to Core in the
// background with items marked busy, one provider after the other, stopping at the first that
// fails. Each provider's active key is read from ProviderKeyStore on the background goroutine and
// passed only to Core, never logged.
func (m *Model) activateGlobalModels(agent string, items []string, changes []globalActivation, action string) {
	src := m.opts.GlobalProviders
	if src == nil || agent == "" || len(changes) == 0 {
		return
	}
	keyStore := m.opts.ProviderKeys
	var pages []globalActivation
	for _, change := range changes {
		for len(change.activate)+len(change.deactivate) > 0 {
			page := change
			page.activate = change.activate[:min(len(change.activate), globalActivationPage)]
			page.deactivate = change.deactivate[:min(len(change.deactivate), globalActivationPage)]
			pages = append(pages, page)
			change.activate = change.activate[len(page.activate):]
			change.deactivate = change.deactivate[len(page.deactivate):]
		}
	}
	m.providers.runMany(m, items, len(pages), "agentProviders.activateGlobalModels", func(ctx context.Context, _ Source) error {
		for _, change := range pages {
			if err := ctx.Err(); err != nil {
				return err
			}
			var secret string
			if keyStore != nil && change.accountID != "" {
				if s, ok, err := keyStore.Get(ctx, change.providerID, change.accountID); err == nil && ok {
					secret = s
				}
			}
			if _, err := src.ActivateGlobalModels(ctx, agent, change.providerID, change.activate, change.deactivate, secret); err != nil {
				return err
			}
		}
		return nil
	}, func() { m.record(action) })
}
