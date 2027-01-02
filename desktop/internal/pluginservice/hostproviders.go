package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// Editor language-feature providers: a plugin adds a feature the file's language server does not
// supply. The host routes only the feature types it presents (routedProviderTypes, which Core is told
// at session start and on every registration); Core refuses a registration of any other type, so
// nothing is registered that the host would never call. Each routed type fills one function in the
// binding (providerFunctionFields), and its answer is shown through the same presentation as a
// language server's, only when no language server serves the document, since the server comes first.
// Color and line decorations are independent presentation layers and compose with both sources.
const (
	methodRegisterEditorProviders = pluginhost.MethodPrefix + "editor/registerProviders"

	// editorProviderTimeout bounds one provider call.
	editorProviderTimeout = 15 * time.Second
	// maxEditorProviderBindings is the most registrations one plugin keeps across contexts.
	maxEditorProviderBindings = 32
	// Decorations run alongside language services; bound their process fan-out and latency.
	decorationConcurrency = 8
)

// routedProviderTypes are the provider types this host routes, in the order Core is told them.
var routedProviderTypes = core.EditorHost.ProviderTypes

// providerFunctionFields is the binding field each routed provider type fills. Its keys are exactly
// routedProviderTypes: a type routed without a field would be accepted and never called, and a field
// without a routed type would be refused by Core.
var providerFunctionFields = map[string]func(*editorProviderBinding) *string{
	"definition":       func(b *editorProviderBinding) *string { return &b.definition },
	"hover":            func(b *editorProviderBinding) *string { return &b.hover },
	"completion":       func(b *editorProviderBinding) *string { return &b.completion },
	"foldingRange":     func(b *editorProviderBinding) *string { return &b.foldingRange },
	"codeLens":         func(b *editorProviderBinding) *string { return &b.codeLens },
	"semanticTokens":   func(b *editorProviderBinding) *string { return &b.semanticTokens },
	"colorDecorations": func(b *editorProviderBinding) *string { return &b.colorDecorations },
	"lineDecorations":  func(b *editorProviderBinding) *string { return &b.lineDecorations },
	"documentLink":     func(b *editorProviderBinding) *string { return &b.documentLink },
}

// editorProviderDecoder is the part of Core that validates provider messages.
type editorProviderDecoder interface {
	DecodeEditorProviders(ctx context.Context, payload any) (json.RawMessage, error)
}

// documentPathResolver is the part of Core that turns file URIs into native paths.
type documentPathResolver interface {
	PluginDocumentPaths(ctx context.Context, uris []string, platform string) ([]*string, error)
}

type editorProviderBinding struct {
	pluginID  string
	sessionID string
	contextID string
	reference json.RawMessage
	id        string
	// subscriptionID is published with the binding under editorProviderBindings.mu.
	subscriptionID string
	// definition, hover and completion are the functions that answer those requests; empty when not declared.
	definition string
	hover      string
	completion string
	// semanticTokens is the function that answers token requests, and tokenTypes/tokenModifiers its legend.
	semanticTokens   string
	tokenTypes       []string
	tokenModifiers   []string
	colorDecorations string
	lineDecorations  string
	// decorations holds the legend and budget of each decorationKind this registration answers.
	decorations map[string]decorationBinding
	// triggers are the characters that ask for completion as they are typed.
	triggers []string
	// codeLens is the function that answers code lens requests.
	codeLens     string
	foldingRange string
	foldTimeout  time.Duration
	// documentLink is the function that answers document link requests.
	documentLink string
	languages    map[string]bool
	extensions   map[string]bool
	names        map[string]bool
}

type editorProviderBindings struct {
	mu   sync.Mutex
	list []*editorProviderBinding
}

// registerEditorProviders attaches the provider registration method to a window.
func (s *Service) registerEditorProviders() error {
	s.providers2 = &editorProviderBindings{}
	return s.HostServices.Register(methodRegisterEditorProviders, s.handleRegisterEditorProviders)
}

func (s *Service) handleRegisterEditorProviders(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	var request struct {
		Context  ContextRef `json:"context"`
		ID       string     `json:"id"`
		Selector struct {
			Languages      []string `json:"languages"`
			FileExtensions []string `json:"fileExtensions"`
			FileNames      []string `json:"fileNames"`
		} `json:"selector"`
		Providers map[string]struct {
			Function          string   `json:"function"`
			TriggerCharacters []string `json:"triggerCharacters"`
			Legend            struct {
				TokenTypes     []string `json:"tokenTypes"`
				TokenModifiers []string `json:"tokenModifiers"`
			} `json:"legend"`
			ColorLegend json.RawMessage `json:"colorLegend"`
			StyleLegend json.RawMessage `json:"styleLegend"`
		} `json:"providers"`
	}
	if err := decodeStrict(params, &request); err != nil {
		return nil, invalidParams(err)
	}
	caller, workspace, refusal := s.workspaceRequest(ctx, request.Context)
	if refusal != nil {
		return nil, refusal
	}
	session := s.Host.Running(caller.PluginID)
	if session == nil || session.Session.ID != caller.SessionID {
		return nil, failure(CodePreconditionFailed, "The backend session is not running.")
	}
	// Core owns the registration ID, function ID, selector, and legend rules and refuses a
	// malformed one here, before any function is looked up on the session.
	decoder, ok := s.kernel.(editorProviderDecoder)
	if !ok {
		return nil, failure(pluginhost.CodeHostFailure, "Editor providers need the Core that validates their registrations.")
	}
	value, err := editorRegistrationValue(params)
	if err != nil {
		return nil, invalidParams(err)
	}
	decoded, err := decoder.DecodeEditorProviders(ctx, map[string]any{"kind": "registration", "value": value, "types": routedProviderTypes})
	if err != nil {
		return nil, editorProviderDecodeFailure(err)
	}
	var normalized struct {
		Registration struct {
			Providers map[string]struct {
				BudgetMs int `json:"budgetMs"`
			} `json:"providers"`
		} `json:"registration"`
	}
	if err := json.Unmarshal(decoded, &normalized); err != nil {
		return nil, invalidParams(err)
	}
	foldBudget := time.Duration(normalized.Registration.Providers["foldingRange"].BudgetMs) * time.Millisecond
	binding := &editorProviderBinding{
		pluginID: caller.PluginID, sessionID: caller.SessionID, contextID: workspace.ContextID,
		reference: mustMarshal(workspace.ContextRef), id: request.ID,
		languages: map[string]bool{}, extensions: map[string]bool{}, names: map[string]bool{},
		decorations: map[string]decorationBinding{},
	}
	for kind, provider := range request.Providers {
		// Core already checked kind against routedProviderTypes, which matches providerFunctionFields.
		field := providerFunctionFields[kind]
		if field == nil {
			return nil, failure(pluginhost.CodeHostFailure, "The host has no binding field for the "+kind+" provider type.")
		}
		if !session.hasFunction(provider.Function) {
			return nil, failure(CodePreconditionFailed, "The function is not registered on this session.")
		}
		*field(binding) = provider.Function
		switch kind {
		case "semanticTokens":
			binding.tokenTypes = provider.Legend.TokenTypes
			binding.tokenModifiers = provider.Legend.TokenModifiers
		case "foldingRange":
			if foldBudget <= 0 {
				return nil, failure(CodePreconditionFailed, "Core did not provide the folding range budget.")
			}
			binding.foldTimeout = foldBudget
		case colorDecorationKind.name, lineDecorationKind.name:
			budget := time.Duration(normalized.Registration.Providers[kind].BudgetMs) * time.Millisecond
			if budget <= 0 {
				return nil, failure(CodePreconditionFailed, "Core did not provide the "+kind+" budget.")
			}
			legend := provider.ColorLegend
			if kind == lineDecorationKind.name {
				legend = provider.StyleLegend
			}
			binding.decorations[kind] = decorationBinding{legend: legend, timeout: budget}
		case "completion":
			binding.triggers = provider.TriggerCharacters
		}
	}
	for _, language := range request.Selector.Languages {
		binding.languages[strings.ToLower(language)] = true
	}
	for _, extension := range request.Selector.FileExtensions {
		binding.extensions[strings.ToLower(strings.TrimPrefix(extension, "."))] = true
	}
	for _, name := range request.Selector.FileNames {
		binding.names[strings.ToLower(name)] = true
	}
	id, retired, refusal := s.publishEditorProvider(ctx, caller, workspace, session, binding)
	if refusal != nil {
		return nil, refusal
	}
	for _, previous := range retired {
		s.resources.dispose(pluginhost.Caller{PluginID: previous.pluginID, SessionID: previous.sessionID}, previous.subscriptionID)
	}
	s.editorProvidersChanged(workspace.Path, binding)
	return marshalResult(map[string]string{"subscriptionID": id})
}

// editorProviderDecodeFailure translates Core's registration rejection into the host error contract:
// Core's not_supported becomes plugin.host.unsupportedOption with details.option, and any other
// refusal becomes plugin.host.invalidParams.
func editorProviderDecodeFailure(err error) *pluginhost.Failure {
	var coreErr *core.Error
	if errors.As(err, &coreErr) && coreErr.Code == core.CodeNotSupported {
		var details json.RawMessage
		if coreErr.Details != "" {
			details = detailsOf(map[string]any{"option": coreErr.Details})
		}
		return &pluginhost.Failure{Code: CodeUnsupportedOption, Message: coreErr.Message, Details: details}
	}
	return failure(CodeInvalidParams, err.Error())
}

// publishEditorProvider commits both owners and the resource together. Lock order is context,
// host, session, providers, then resources; owner teardown invokes disposal after unlocking.
// A detached request cannot retire a replacement backend, and context close cannot miss a late
// lease. Only the confirmed current backend can retire its predecessors' editor registrations.
func (s *Service) publishEditorProvider(ctx context.Context, caller pluginhost.Caller, workspace WorkspaceContext, session *BackendSession, binding *editorProviderBinding) (string, []*editorProviderBinding, *pluginhost.Failure) {
	s.Contexts.mu.Lock()
	defer s.Contexts.mu.Unlock()
	currentContext := s.Contexts.byPath[workspace.Path]
	if currentContext == nil || currentContext.ContextRef != workspace.ContextRef {
		return "", nil, contextFailure(ErrContextExpired)
	}
	s.Host.mu.Lock()
	defer s.Host.mu.Unlock()
	if s.Host.sessions[caller.PluginID] != session || session.Session.ID != caller.SessionID {
		return "", nil, failure(CodePreconditionFailed, "The backend session is no longer current.")
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.ended {
		return "", nil, failure(CodePreconditionFailed, "The backend session is not running.")
	}
	for _, field := range providerFunctionFields {
		if function := *field(binding); function != "" && !session.functions[function] {
			return "", nil, failure(CodePreconditionFailed, "The provider function is no longer registered.")
		}
	}
	if ctx.Err() != nil {
		return "", nil, failure(pluginhost.CodeCancelled, "The request was cancelled.")
	}
	s.providers2.mu.Lock()
	defer s.providers2.mu.Unlock()
	count := 0
	for _, existing := range s.providers2.list {
		if existing.pluginID != caller.PluginID || existing.sessionID != caller.SessionID {
			continue
		}
		count++
		if existing.contextID == binding.contextID && existing.id == binding.id {
			return "", nil, failure(CodePreconditionFailed, "The registration ID is already registered in this context.")
		}
	}
	if count >= maxEditorProviderBindings {
		return "", nil, failure(CodePreconditionFailed, "The plugin has too many editor provider registrations.")
	}
	var retired []*editorProviderBinding
	s.providers2.list = slices.DeleteFunc(s.providers2.list, func(existing *editorProviderBinding) bool {
		if existing.pluginID == caller.PluginID && existing.sessionID != caller.SessionID {
			retired = append(retired, existing)
			return true
		}
		return false
	})
	binding.subscriptionID = s.resources.add(caller, workspace.ContextID, func() {
		s.providers2.mu.Lock()
		s.providers2.list = removeProviderBinding(s.providers2.list, binding)
		s.providers2.mu.Unlock()
		s.editorProvidersChanged(workspace.Path, binding)
	})
	s.providers2.list = append(s.providers2.list, binding)
	return binding.subscriptionID, retired, nil
}

// withdrawEditorProviderFunctions releases only registrations that refer to the withdrawn
// functions. Other resources and other provider registrations of the session keep working.
func (s *Service) withdrawEditorProviderFunctions(pluginID, sessionID string, removed []string) {
	if s.providers2 == nil || len(removed) == 0 {
		return
	}
	s.providers2.mu.Lock()
	var subscriptions []string
	s.providers2.list = slices.DeleteFunc(s.providers2.list, func(binding *editorProviderBinding) bool {
		if binding.pluginID != pluginID || binding.sessionID != sessionID {
			return false
		}
		for _, field := range providerFunctionFields {
			if function := *field(binding); function != "" && slices.Contains(removed, function) {
				if binding.subscriptionID != "" {
					subscriptions = append(subscriptions, binding.subscriptionID)
				}
				return true
			}
		}
		return false
	})
	s.providers2.mu.Unlock()
	caller := pluginhost.Caller{PluginID: pluginID, SessionID: sessionID}
	for _, id := range subscriptions {
		s.resources.dispose(caller, id)
	}
}

// editorProvidersChanged asks the owning window to refresh decorations when a provider is
// registered or withdrawn. The service never calls the editor from this handler's thread.
func (s *Service) editorProvidersChanged(root string, binding *editorProviderBinding) {
	if binding.foldingRange != "" || binding.semanticTokens != "" {
		if window, ok := s.workbench.(interface {
			EditorLanguageProvidersChanged(string, func(string, string) bool, bool, bool)
		}); ok {
			window.EditorLanguageProvidersChanged(root, binding.matchesDocument, binding.foldingRange != "", binding.semanticTokens != "")
		}
	}
	if binding.colorDecorations != "" {
		if window, ok := s.workbench.(interface{ EditorColorDecorationsChanged(string) }); ok {
			window.EditorColorDecorationsChanged(root)
		}
	}
	if binding.lineDecorations != "" {
		if window, ok := s.workbench.(interface{ EditorLineDecorationsChanged(string) }); ok {
			window.EditorLineDecorationsChanged(root)
		}
	}
}

func removeProviderBinding(list []*editorProviderBinding, target *editorProviderBinding) []*editorProviderBinding {
	kept := list[:0]
	for _, binding := range list {
		if binding != target {
			kept = append(kept, binding)
		}
	}
	return kept
}

// matchesDocument reports whether a document is in a provider's selector.
func (b *editorProviderBinding) matchesDocument(languageID, name string) bool {
	if languageID != "" && b.languages[strings.ToLower(languageID)] {
		return true
	}
	lower := strings.ToLower(name)
	if b.names[lower] {
		return true
	}
	extension := strings.TrimPrefix(filepath.Ext(lower), ".")
	return extension != "" && b.extensions[extension]
}

// HasDefinitionProvider reports whether a plugin's definition provider serves the document.
func (s *Service) HasDefinitionProvider(root, path, languageID string) bool {
	return s.definitionBinding(root, path, languageID) != nil
}

func (s *Service) definitionBinding(root, path, languageID string) *editorProviderBinding {
	if s == nil || s.providers2 == nil {
		return nil
	}
	workspace, ok := s.Contexts.ByPath(root)
	if !ok {
		return nil
	}
	name := filepath.Base(path)
	s.providers2.mu.Lock()
	defer s.providers2.mu.Unlock()
	for _, binding := range s.providers2.list {
		if binding.contextID == workspace.ContextID && binding.definition != "" && binding.matchesDocument(languageID, name) {
			return binding
		}
	}
	return nil
}

// languageBinding finds the first matching binding for a routed language feature, or nil.
func (s *Service) languageBinding(root, path, languageID, kind string) *editorProviderBinding {
	if s == nil || s.providers2 == nil {
		return nil
	}
	workspace, ok := s.Contexts.ByPath(root)
	if !ok {
		return nil
	}
	name := filepath.Base(path)
	s.providers2.mu.Lock()
	defer s.providers2.mu.Unlock()
	for _, binding := range s.providers2.list {
		if binding.contextID == workspace.ContextID && *providerFunctionFields[kind](binding) != "" && binding.matchesDocument(languageID, name) {
			return binding
		}
	}
	return nil
}

// HasFoldingProvider reports whether the document has a matching registration.
func (s *Service) HasFoldingProvider(root, path, languageID string) bool {
	return s.languageBinding(root, path, languageID, "foldingRange") != nil
}

// PluginFoldingRanges asks the owning session and returns Core's normalized line ranges.
func (s *Service) PluginFoldingRanges(ctx context.Context, root, path, languageID, documentID string, version int) ([]core.FoldingRange, error) {
	binding := s.languageBinding(root, path, languageID, "foldingRange")
	if binding == nil {
		return nil, ErrBackendUnavailable
	}
	session := s.Host.Running(binding.pluginID)
	if session == nil || session.Session.ID != binding.sessionID {
		return nil, ErrBackendUnavailable
	}
	argument := mustMarshal(map[string]any{"document": map[string]any{"documentID": documentID, "version": version}})
	answer, err := session.Call(ctx, binding.foldingRange, argument, binding.reference, binding.foldTimeout)
	if err != nil {
		return nil, err
	}
	decoder, ok := s.kernel.(editorProviderDecoder)
	if !ok {
		return nil, errors.New("folding providers need the Core result decoder")
	}
	decoded, err := decoder.DecodeEditorProviders(ctx, map[string]any{"kind": "result", "type": "foldingRange", "value": answer})
	if err != nil {
		return nil, err
	}
	var result struct {
		Result struct{ Ranges []core.FoldingRange }
	}
	if err := json.Unmarshal(decoded, &result); err != nil {
		return nil, err
	}
	return result.Result.Ranges, nil
}

// HasHoverProvider reports whether a plugin's hover provider serves the document.
func (s *Service) HasHoverProvider(root, path, languageID string) bool {
	return s.languageBinding(root, path, languageID, "hover") != nil
}

// HoverPart is one piece of Core-normalized hover content in display order.
type HoverPart struct {
	Kind  string
	Value string
}

// PluginHover asks the document's hover provider for the text at a zero-based UTF-16 position. The
// answer is normalised by Core into contents; an empty string means nothing to show.
func (s *Service) PluginHover(ctx context.Context, root, path, languageID, documentID string, version, line, column int) ([]HoverPart, error) {
	binding := s.languageBinding(root, path, languageID, "hover")
	if binding == nil {
		return nil, nil
	}
	session := s.Host.Running(binding.pluginID)
	if session == nil || session.Session.ID != binding.sessionID {
		return nil, ErrBackendUnavailable
	}
	argument := mustMarshal(map[string]any{
		"document": map[string]any{"documentID": documentID, "version": version},
		"position": map[string]int{"line": line, "character": column},
	})
	answer, err := session.Call(ctx, binding.hover, argument, binding.reference, editorProviderTimeout)
	if err != nil {
		return nil, err
	}
	decoder, ok := s.kernel.(editorProviderDecoder)
	if !ok {
		return nil, errors.New("editor providers need the Core that normalises their answers")
	}
	decoded, err := decoder.DecodeEditorProviders(ctx, map[string]any{"kind": "result", "type": "hover", "value": answer})
	if err != nil {
		return nil, err
	}
	var result struct {
		Result struct{ Contents []HoverPart }
	}
	if err := json.Unmarshal(decoded, &result); err != nil {
		return nil, err
	}
	return result.Result.Contents, nil
}

// completionBinding is the binding of the document whose completion provider answers, or nil.
func (s *Service) completionBinding(root, path, languageID string) *editorProviderBinding {
	if s == nil || s.providers2 == nil {
		return nil
	}
	workspace, ok := s.Contexts.ByPath(root)
	if !ok {
		return nil
	}
	name := filepath.Base(path)
	s.providers2.mu.Lock()
	defer s.providers2.mu.Unlock()
	for _, binding := range s.providers2.list {
		if binding.contextID == workspace.ContextID && binding.completion != "" && binding.matchesDocument(languageID, name) {
			return binding
		}
	}
	return nil
}

// HasCompletionProvider reports whether a plugin completes the document: a registered provider, or
// snippets declared for its language.
func (s *Service) HasCompletionProvider(root, path, languageID string) bool {
	return s.HasRunningCompletionProvider(root, path, languageID) || s.hasSnippets(languageID)
}

// HasRunningCompletionProvider reports whether a backend registered a completion provider for the
// document.
func (s *Service) HasRunningCompletionProvider(root, path, languageID string) bool {
	return s.completionBinding(root, path, languageID) != nil
}

// PluginCompletions asks the completion provider for the items at a zero-based UTF-16 position and
// adds the declared snippets that fit linePrefix, the text of the line before it. Core normalises
// both. Snippets come without a backend, so they may accompany the error of a provider.
func (s *Service) PluginCompletions(ctx context.Context, root, path, languageID, documentID string, version, line, column int, linePrefix string) ([]core.PluginSemanticCompletionItem, error) {
	items, providerErr := s.providerCompletions(ctx, root, path, languageID, documentID, version, line, column)
	snippets, err := s.snippetCompletions(ctx, languageID, line, column, linePrefix)
	return append(items, snippets...), errors.Join(providerErr, err)
}

func (s *Service) providerCompletions(ctx context.Context, root, path, languageID, documentID string, version, line, column int) ([]core.PluginSemanticCompletionItem, error) {
	binding := s.completionBinding(root, path, languageID)
	if binding == nil {
		return nil, nil
	}
	session := s.Host.Running(binding.pluginID)
	if session == nil || session.Session.ID != binding.sessionID {
		return nil, ErrBackendUnavailable
	}
	argument := mustMarshal(map[string]any{
		"document": map[string]any{"documentID": documentID, "version": version},
		"position": map[string]int{"line": line, "character": column},
	})
	answer, err := session.Call(ctx, binding.completion, argument, binding.reference, editorProviderTimeout)
	if err != nil {
		return nil, err
	}
	decoder, ok := s.kernel.(editorProviderDecoder)
	if !ok {
		return nil, errors.New("editor providers need the Core that normalises their answers")
	}
	decoded, err := decoder.DecodeEditorProviders(ctx, map[string]any{"kind": "result", "type": "completion", "value": answer})
	if err != nil {
		return nil, err
	}
	var result struct {
		Result completionItems `json:"result"`
	}
	if err := json.Unmarshal(decoded, &result); err != nil {
		return nil, err
	}
	return result.Result.items()
}

// MergeDefinitions has Core keep the server's and the plugins' definition locations that belong to the
// answer, with the server's first and duplicates and the covering location dropped. Both lists are
// LSP-shaped locations, one-based only in the editor, never here.
func (s *Service) MergeDefinitions(ctx context.Context, documentURI string, line, column int, server, plugin []core.PluginSemanticLocation) ([]core.PluginSemanticLocation, error) {
	if len(plugin) == 0 {
		return server, nil
	}
	decoder, ok := s.kernel.(editorProviderDecoder)
	if !ok {
		return append(append([]core.PluginSemanticLocation(nil), server...), plugin...), nil
	}
	decoded, err := decoder.DecodeEditorProviders(ctx, map[string]any{
		"kind": "mergeDefinitions",
		"value": map[string]any{
			"documentUri": documentURI,
			"position":    map[string]int{"line": line, "character": column},
			"server":      lspLocations(server),
			"plugin":      lspLocations(plugin),
		},
	})
	if err != nil {
		return nil, err
	}
	var kept struct {
		Server []int `json:"server"`
		Plugin []int `json:"plugin"`
	}
	if err := json.Unmarshal(decoded, &kept); err != nil {
		return nil, err
	}
	merged := make([]core.PluginSemanticLocation, 0, len(kept.Server)+len(kept.Plugin))
	for _, index := range kept.Server {
		if index >= 0 && index < len(server) {
			merged = append(merged, server[index])
		}
	}
	for _, index := range kept.Plugin {
		if index >= 0 && index < len(plugin) {
			merged = append(merged, plugin[index])
		}
	}
	return merged, nil
}

// lspLocations converts located ranges to LSP Location objects for Core's merge.
func lspLocations(locations []core.PluginSemanticLocation) []map[string]any {
	out := make([]map[string]any, 0, len(locations))
	for _, location := range locations {
		out = append(out, map[string]any{
			"uri": location.URI,
			"range": map[string]any{
				"start": map[string]int{"line": location.Range.Start.Line, "character": location.Range.Start.UTF16Column},
				"end":   map[string]int{"line": location.Range.End.Line, "character": location.Range.End.UTF16Column},
			},
		})
	}
	return out
}

// PluginDefinitions asks the document's definition provider for the locations of the symbol at a
// zero-based UTF-16 position. The answer is normalised by Core; a locations answer that is not a file
// is kept only when it is a URI the host can open.
func (s *Service) PluginDefinitions(ctx context.Context, root, path, languageID, documentID string, version, line, column int) ([]core.PluginSemanticLocation, error) {
	binding := s.definitionBinding(root, path, languageID)
	if binding == nil {
		return nil, nil
	}
	session := s.Host.Running(binding.pluginID)
	if session == nil || session.Session.ID != binding.sessionID {
		return nil, ErrBackendUnavailable
	}
	argument := mustMarshal(map[string]any{
		"document": map[string]any{"documentID": documentID, "version": version},
		"position": map[string]int{"line": line, "character": column},
	})
	answer, err := session.Call(ctx, binding.definition, argument, binding.reference, editorProviderTimeout)
	if err != nil {
		return nil, err
	}
	decoder, ok := s.kernel.(editorProviderDecoder)
	if !ok {
		return nil, errors.New("editor providers need the Core that normalises their answers")
	}
	decoded, err := decoder.DecodeEditorProviders(ctx, map[string]any{"kind": "result", "type": "definition", "value": answer})
	if err != nil {
		return nil, err
	}
	var result struct {
		Result struct {
			Locations []struct {
				URI   string `json:"uri"`
				Range struct {
					Start struct{ Line, Character int } `json:"start"`
					End   struct{ Line, Character int } `json:"end"`
				} `json:"range"`
			} `json:"locations"`
		} `json:"result"`
	}
	if err := json.Unmarshal(decoded, &result); err != nil {
		return nil, err
	}
	locations := make([]core.PluginSemanticLocation, 0, len(result.Result.Locations))
	uris := make([]string, 0, len(result.Result.Locations))
	for _, location := range result.Result.Locations {
		uris = append(uris, location.URI)
	}
	resolver, ok := s.kernel.(documentPathResolver)
	if !ok {
		return nil, errors.New("editor providers need the Core that resolves document paths")
	}
	paths, err := resolver.PluginDocumentPaths(ctx, uris, core.DocumentPathPlatform())
	if err != nil {
		return nil, err
	}
	for index, location := range result.Result.Locations {
		item := core.PluginSemanticLocation{
			URI: location.URI,
			Range: core.PluginDocumentRange{
				Start: core.PluginDocumentPosition{Line: location.Range.Start.Line, UTF16Column: location.Range.Start.Character},
				End:   core.PluginDocumentPosition{Line: location.Range.End.Line, UTF16Column: location.Range.End.Character},
			},
		}
		if index < len(paths) && paths[index] != nil {
			item.FilePath = *paths[index]
		}
		locations = append(locations, item)
	}
	return locations, nil
}

// decorationKind is a provider type whose answers of every matching plugin are drawn together,
// rather than the first one that serves the document.
type decorationKind struct {
	name string
	// legendField is the field Core reads the registered legend from, and merge its merge command.
	legendField string
	merge       string
}

var (
	colorDecorationKind = decorationKind{name: "colorDecorations", legendField: "colorLegend", merge: "mergeColorDecorations"}
	lineDecorationKind  = decorationKind{name: "lineDecorations", legendField: "styleLegend", merge: "mergeLineDecorations"}
)

// decorationBinding is how one registration answers a decorationKind.
type decorationBinding struct {
	legend  json.RawMessage
	timeout time.Duration
}

// decorationBindings returns every registration that can decorate this document.
func (s *Service) decorationBindings(kind decorationKind, root, path, languageID string) []*editorProviderBinding {
	if s == nil || s.providers2 == nil {
		return nil
	}
	workspace, ok := s.Contexts.ByPath(root)
	if !ok {
		return nil
	}
	name, function := filepath.Base(path), providerFunctionFields[kind.name]
	s.providers2.mu.Lock()
	defer s.providers2.mu.Unlock()
	var bindings []*editorProviderBinding
	for _, binding := range s.providers2.list {
		if binding.contextID == workspace.ContextID && *function(binding) != "" && binding.matchesDocument(languageID, name) {
			bindings = append(bindings, binding)
		}
	}
	return bindings
}

// HasColorDecorationsProvider reports whether any registered provider colors this document.
func (s *Service) HasColorDecorationsProvider(root, path, languageID string) bool {
	return len(s.decorationBindings(colorDecorationKind, root, path, languageID)) > 0
}

// HasLineDecorationsProvider reports whether any registered provider decorates lines of this document.
func (s *Service) HasLineDecorationsProvider(root, path, languageID string) bool {
	return len(s.decorationBindings(lineDecorationKind, root, path, languageID)) > 0
}

// PluginColorDecorations asks all matching providers for foreground colors and lets Core resolve
// overlap precedence and attach each color legend's light and dark values.
func (s *Service) PluginColorDecorations(ctx context.Context, root, path, languageID, documentID string, version int) ([]core.PluginColorDecoration, error) {
	var payload struct {
		Decorations []core.PluginColorDecoration `json:"decorations"`
	}
	err := s.mergedDecorations(ctx, colorDecorationKind, root, path, languageID, documentID, version, &payload)
	return payload.Decorations, err
}

// PluginLineDecorations asks all matching providers for line backgrounds and gutter bars and lets
// Core pick the color of each line.
func (s *Service) PluginLineDecorations(ctx context.Context, root, path, languageID, documentID string, version int) (core.PluginLineDecorations, error) {
	var payload core.PluginLineDecorations
	err := s.mergedDecorations(ctx, lineDecorationKind, root, path, languageID, documentID, version, &payload)
	return payload, err
}

// mergedDecorations asks the matching providers of kind concurrently, validates each answer with
// Core and decodes Core's merge of them into merged. A provider that fails leaves the others in
// place, so merged and the returned error can both be set.
func (s *Service) mergedDecorations(ctx context.Context, kind decorationKind, root, path, languageID, documentID string, version int, merged any) error {
	bindings := s.decorationBindings(kind, root, path, languageID)
	if len(bindings) == 0 {
		return nil
	}
	decoder, ok := s.kernel.(editorProviderDecoder)
	if !ok {
		return errors.New("editor providers need the Core that normalises their answers")
	}
	type sourceResult struct {
		value map[string]any
		err   error
	}
	results := make([]sourceResult, len(bindings))
	var wait sync.WaitGroup
	call := func(index int) {
		binding := bindings[index]
		decoration := binding.decorations[kind.name]
		callCtx, cancel := context.WithTimeout(ctx, decoration.timeout)
		defer cancel()
		session := s.Host.Running(binding.pluginID)
		if session == nil || session.Session.ID != binding.sessionID {
			results[index].err = ErrBackendUnavailable
			return
		}
		argument := mustMarshal(map[string]any{"document": map[string]any{"documentID": documentID, "version": version}})
		answer, err := session.Call(callCtx, *providerFunctionFields[kind.name](binding), argument, binding.reference, decoration.timeout)
		if err != nil {
			results[index].err = err
			return
		}
		normalized, err := decoder.DecodeEditorProviders(ctx, map[string]any{
			"kind": "result", "type": kind.name, "value": answer, kind.legendField: decoration.legend,
		})
		if err != nil {
			results[index].err = err
			return
		}
		var payload struct {
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(normalized, &payload); err != nil {
			results[index].err = err
			return
		}
		if len(payload.Result) == 0 {
			results[index].err = errors.New("Core returned an empty " + kind.name + " result")
			return
		}
		results[index].value = map[string]any{
			"sourceId":       binding.pluginID + "/" + binding.id,
			kind.legendField: decoration.legend,
			"value":          payload.Result,
		}
	}
	jobs := make(chan int)
	for range min(decorationConcurrency, len(bindings)) {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for index := range jobs {
				call(index)
			}
		}()
	}
	for index := range bindings {
		jobs <- index
	}
	close(jobs)
	wait.Wait()
	var sources []map[string]any
	var failures []error
	for _, result := range results {
		if result.err != nil {
			failures = append(failures, result.err)
			continue
		}
		sources = append(sources, result.value)
	}
	if len(sources) == 0 {
		return errors.Join(failures...)
	}
	answer, err := decoder.DecodeEditorProviders(ctx, map[string]any{
		"kind": kind.merge, "value": map[string]any{"sources": sources},
	})
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	if err := json.Unmarshal(answer, merged); err != nil {
		return errors.Join(append(failures, err)...)
	}
	return errors.Join(failures...)
}

// HasSemanticTokensProvider reports whether a plugin's semantic tokens provider serves the document.
func (s *Service) HasSemanticTokensProvider(root, path, languageID string) bool {
	return s.languageBinding(root, path, languageID, "semanticTokens") != nil
}

// SemanticTokensProviderID distinguishes registration changes at the same document revision.
func (s *Service) SemanticTokensProviderID(root, path, languageID string) string {
	if b := s.languageBinding(root, path, languageID, "semanticTokens"); b != nil {
		return b.subscriptionID
	}
	return ""
}

// SemanticTokens is the decoded answer of a semantic tokens provider: the token types and modifiers of its
// registered legend, and the tokens with their positions made absolute.
type SemanticTokens struct {
	Types     []string
	Modifiers []string
	// Tokens are zero-based: line, UTF-16 start column, length, type index, modifier bit set.
	Tokens []SemanticTokenSpan
}

// SemanticTokenSpan is one token of a provider's answer.
type SemanticTokenSpan struct {
	Line, StartChar, Length, Type int
	Modifiers                     uint32
}

// PluginSemanticTokens asks the provider for the document's tokens, has Core normalise the answer to the
// LSP relative encoding, and expands it into absolute positions.
func (s *Service) PluginSemanticTokens(ctx context.Context, root, path, languageID, documentID string, version int) (SemanticTokens, error) {
	binding := s.languageBinding(root, path, languageID, "semanticTokens")
	if binding == nil {
		return SemanticTokens{}, nil
	}
	session := s.Host.Running(binding.pluginID)
	if session == nil || session.Session.ID != binding.sessionID {
		return SemanticTokens{}, ErrBackendUnavailable
	}
	argument := mustMarshal(map[string]any{"document": map[string]any{"documentID": documentID, "version": version}})
	answer, err := session.Call(ctx, binding.semanticTokens, argument, binding.reference, editorProviderTimeout)
	if err != nil {
		return SemanticTokens{}, err
	}
	decoder, ok := s.kernel.(editorProviderDecoder)
	if !ok {
		return SemanticTokens{}, errors.New("editor providers need the Core that normalises their answers")
	}
	legend := map[string]any{"tokenTypes": binding.tokenTypes, "tokenModifiers": binding.tokenModifiers}
	decoded, err := decoder.DecodeEditorProviders(ctx, map[string]any{"kind": "result", "type": "semanticTokens", "value": answer, "legend": legend})
	if err != nil {
		return SemanticTokens{}, err
	}
	var result struct {
		Result struct {
			Data []int `json:"data"`
		} `json:"result"`
	}
	if err := json.Unmarshal(decoded, &result); err != nil {
		return SemanticTokens{}, err
	}
	return SemanticTokens{Types: binding.tokenTypes, Modifiers: binding.tokenModifiers, Tokens: expandRelativeTokens(result.Result.Data)}, nil
}

// expandRelativeTokens reads the LSP relative encoding: five integers per token, a line delta, a start delta
// (relative to the previous token only on the same line), a length, a type and a modifier bit set.
func expandRelativeTokens(data []int) []SemanticTokenSpan {
	var tokens []SemanticTokenSpan
	line, start := 0, 0
	for index := 0; index+5 <= len(data); index += 5 {
		deltaLine, deltaStart := data[index], data[index+1]
		if deltaLine < 0 || deltaStart < 0 || data[index+2] <= 0 || data[index+3] < 0 || data[index+4] < 0 {
			continue
		}
		line += deltaLine
		if deltaLine == 0 {
			start += deltaStart
		} else {
			start = deltaStart
		}
		tokens = append(tokens, SemanticTokenSpan{Line: line, StartChar: start, Length: data[index+2], Type: data[index+3], Modifiers: uint32(data[index+4])})
	}
	return tokens
}

// CompletionTriggers returns the characters a plugin's completion provider asks for completion on, or nil.
func (s *Service) CompletionTriggers(root, path, languageID string) []string {
	binding := s.completionBinding(root, path, languageID)
	if binding == nil {
		return nil
	}
	return binding.triggers
}
