package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// Custom Search Everywhere providers (plan API-08): a backend registers a
// provider bound to one of its session functions. Registration records only the
// binding; the host queries the function on demand after search debounce and
// validates/ranks every reply through Core (`plugins.searchProviders.decode`).
const (
	methodRegisterSearchProvider = pluginhost.MethodPrefix + "workspace/registerSearchProvider"

	// maxSearchProvidersPerPlugin bounds registrations per plugin per workspace context.
	maxSearchProvidersPerPlugin = 8
	// searchProviderQueryTimeout bounds one live search query to a plugin provider.
	searchProviderQueryTimeout = 1500 * time.Millisecond
	// searchProviderActivateTimeout bounds invoking a function-targeted search item.
	searchProviderActivateTimeout = 15 * time.Second
	// defaultSearchProviderIcon is used when the registration omits icon.
	defaultSearchProviderIcon = "search"
)

// SearchProviderInfo describes one active plugin-contributed Search Everywhere provider.
type SearchProviderInfo struct {
	// Key uniquely identifies the registration in a workspace (`pluginID + "\x00" + id`).
	Key          string
	PluginID     string
	ID           string
	Title        string
	Icon         string
	IncludeInAll bool
}

// SearchProviderItem pairs one Core-validated search item with the provider and
// session that produced it, so activation verifies ownership before invoking anything.
type SearchProviderItem struct {
	ProviderKey   string
	ProviderTitle string
	ProviderIcon  string
	PluginID      string
	SessionID     string
	ContextID     string
	Item          core.PluginSearchItem
}

type searchProviderDecoder interface {
	DecodePluginSearchResults(ctx context.Context, query string, limit int, result json.RawMessage) ([]core.PluginSearchItem, error)
}

type searchProviderBinding struct {
	pluginID     string
	sessionID    string
	contextID    string
	root         string
	reference    json.RawMessage
	id           string
	title        string
	function     string
	icon         string
	includeInAll bool
}

func (b *searchProviderBinding) key() string { return b.pluginID + "\x00" + b.id }

func (b *searchProviderBinding) info() SearchProviderInfo {
	return SearchProviderInfo{
		Key:          b.key(),
		PluginID:     b.pluginID,
		ID:           b.id,
		Title:        b.title,
		Icon:         b.icon,
		IncludeInAll: b.includeInAll,
	}
}

type searchProviderBindings struct {
	mu   sync.Mutex
	list []*searchProviderBinding
}

// registerSearchProviders attaches workspace/registerSearchProvider to a window.
func (s *Service) registerSearchProviders() error {
	s.searchProviders = &searchProviderBindings{}
	return s.HostServices.Register(methodRegisterSearchProvider, s.handleRegisterSearchProvider)
}

func (s *Service) handleRegisterSearchProvider(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	var request struct {
		Context      ContextRef `json:"context"`
		ID           string     `json:"id"`
		Title        string     `json:"title"`
		Function     string     `json:"function"`
		Icon         string     `json:"icon"`
		IncludeInAll *bool      `json:"includeInAll"`
	}
	if err := decodeStrict(params, &request); err != nil {
		return nil, invalidParams(err)
	}
	caller, workspace, refusal := s.workspaceRequest(ctx, request.Context)
	if refusal != nil {
		return nil, refusal
	}
	session := s.Host.Running(caller.PluginID)
	if session == nil || session.Session.ID != caller.SessionID || !session.hasFunction(request.Function) {
		return nil, failure(CodePreconditionFailed, "The function is not registered on this session.")
	}
	icon := strings.TrimSpace(request.Icon)
	if icon == "" {
		icon = defaultSearchProviderIcon
	}
	includeInAll := true
	if request.IncludeInAll != nil {
		includeInAll = *request.IncludeInAll
	}
	title := strings.TrimSpace(request.Title)
	if title == "" {
		return nil, failure("plugin.host.invalidParams", "A search provider title must be non-empty.")
	}

	binding := &searchProviderBinding{
		pluginID:     caller.PluginID,
		sessionID:    caller.SessionID,
		contextID:    workspace.ContextID,
		root:         workspace.Path,
		reference:    mustMarshal(workspace.ContextRef),
		id:           request.ID,
		title:        title,
		function:     request.Function,
		icon:         icon,
		includeInAll: includeInAll,
	}

	s.searchProviders.mu.Lock()
	count := 0
	for _, existing := range s.searchProviders.list {
		if existing.pluginID == binding.pluginID && existing.contextID == binding.contextID {
			if existing.id == binding.id {
				s.searchProviders.mu.Unlock()
				return nil, failure(CodePreconditionFailed, "A search provider with this ID is already registered in this context.")
			}
			count++
		}
	}
	if count >= maxSearchProvidersPerPlugin {
		s.searchProviders.mu.Unlock()
		return nil, failure(CodeLimitExceeded, "The plugin has reached the search provider limit for this context.")
	}
	s.searchProviders.list = append(s.searchProviders.list, binding)
	s.searchProviders.mu.Unlock()

	id := s.resources.add(caller, workspace.ContextID, func() {
		s.searchProviders.mu.Lock()
		s.searchProviders.list = slices.DeleteFunc(s.searchProviders.list, func(candidate *searchProviderBinding) bool {
			return candidate == binding
		})
		s.searchProviders.mu.Unlock()
		if s.OnSearchProvidersChanged != nil {
			s.OnSearchProvidersChanged(binding.root)
		}
	})
	if s.OnSearchProvidersChanged != nil {
		s.OnSearchProvidersChanged(binding.root)
	}
	return marshalResult(map[string]string{"subscriptionID": id})
}

// SearchProviders returns the active search providers registered for root in
// deterministic order (by Title, PluginID, then ID).
func (s *Service) SearchProviders(root string) []SearchProviderInfo {
	if s == nil || s.searchProviders == nil || root == "" {
		return nil
	}
	workspace, ok := s.Contexts.ByPath(root)
	if !ok {
		return nil
	}
	s.searchProviders.mu.Lock()
	out := make([]SearchProviderInfo, 0, len(s.searchProviders.list))
	for _, binding := range s.searchProviders.list {
		if binding.contextID == workspace.ContextID {
			out = append(out, binding.info())
		}
	}
	s.searchProviders.mu.Unlock()
	slices.SortFunc(out, func(a, b SearchProviderInfo) int {
		if cmp := strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.PluginID, b.PluginID); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// ErrNoSearchProvider reports that a provider registration is no longer active.
var ErrNoSearchProvider = errors.New("search provider is no longer registered")

// QuerySearchProvider invokes one registered provider with query/limit/locale
// under the host timeout and decodes/ranks the answer through Core.
func (s *Service) QuerySearchProvider(ctx context.Context, root, providerKey, query string, limit int, locale string) ([]SearchProviderItem, error) {
	if s == nil || s.searchProviders == nil {
		return nil, ErrNoSearchProvider
	}
	workspace, ok := s.Contexts.ByPath(root)
	if !ok {
		return nil, ErrNoSearchProvider
	}
	var binding *searchProviderBinding
	s.searchProviders.mu.Lock()
	for _, candidate := range s.searchProviders.list {
		if candidate.contextID == workspace.ContextID && candidate.key() == providerKey {
			binding = candidate
			break
		}
	}
	s.searchProviders.mu.Unlock()
	if binding == nil {
		return nil, ErrNoSearchProvider
	}
	session := s.Host.Running(binding.pluginID)
	if session == nil || session.Session.ID != binding.sessionID {
		return nil, ErrBackendUnavailable
	}
	decoder, ok := s.kernel.(searchProviderDecoder)
	if !ok {
		return nil, errors.New("search provider decoder is unavailable on kernel")
	}
	arg, err := json.Marshal(struct {
		Query  string `json:"query"`
		Limit  int    `json:"limit"`
		Locale string `json:"locale,omitempty"`
	}{Query: query, Limit: limit, Locale: locale})
	if err != nil {
		return nil, err
	}
	answer, err := session.Call(ctx, binding.function, arg, binding.reference, searchProviderQueryTimeout)
	if err != nil {
		return nil, err
	}
	decoded, err := decoder.DecodePluginSearchResults(ctx, query, limit, answer)
	if err != nil {
		return nil, err
	}
	items := make([]SearchProviderItem, 0, len(decoded))
	for _, item := range decoded {
		items = append(items, SearchProviderItem{
			ProviderKey:   binding.key(),
			ProviderTitle: binding.title,
			ProviderIcon:  binding.icon,
			PluginID:      binding.pluginID,
			SessionID:     binding.sessionID,
			ContextID:     binding.contextID,
			Item:          item,
		})
	}
	return items, nil
}

// ActivateSearchItem invokes a function-targeted search item on its owning plugin
// backend after re-verifying the context, session identity, and function ownership.
func (s *Service) ActivateSearchItem(ctx context.Context, root string, item SearchProviderItem) error {
	if s == nil || item.Item.Target.Kind != "function" {
		return errors.New("search item does not target a plugin function")
	}
	workspace, ok := s.Contexts.ByPath(root)
	if !ok || workspace.ContextID != item.ContextID {
		return ErrContextExpired
	}
	session := s.Host.Running(item.PluginID)
	if session == nil || session.Session.ID != item.SessionID {
		return ErrBackendUnavailable
	}
	if !session.hasFunction(item.Item.Target.Function) {
		return errors.New("target function is not registered on the plugin session")
	}
	payload := struct {
		ItemID string          `json:"itemID"`
		Data   json.RawMessage `json:"data,omitempty"`
	}{
		ItemID: item.Item.ID,
		Data:   item.Item.Target.Data,
	}
	arg, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	ref := mustMarshal(workspace.ContextRef)
	_, err = session.Call(ctx, item.Item.Target.Function, arg, ref, searchProviderActivateTimeout)
	return err
}
