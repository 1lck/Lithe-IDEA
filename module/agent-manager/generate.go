package main

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

const (
	// generateFunction is the exported plugin function (ai.generate v1) that other plugins
	// can invoke over lithe/host/functions/invoke for one-shot text generation.
	generateFunction = "ai.generate"
	// commitGenerateFunction is the API-42 ui.commitActions function that drafts a commit
	// message from the workspace's staged changes.
	commitGenerateFunction = "commit.generate"

	maxGeneratePromptBytes = 32_000
	maxGenerateSystemBytes = 16_000
	defaultCommitDiffChars = 32_000
)

type generateRequest struct {
	Prompt          string `json:"prompt"`
	System          string `json:"system,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
	ProviderID      string `json:"providerId,omitempty"`
	Model           string `json:"model,omitempty"`
}

type commitActionRequest struct {
	ActionID string `json:"actionID"`
	Message  string `json:"message"`
	Language string `json:"language"`
}

type globalProviderLister interface {
	ListGlobalProviders(ctx context.Context) ([]agents.GlobalProvider, error)
}

type providerKeyGetter interface {
	Get(ctx context.Context, providerID, accountID string) (string, bool, error)
}

// generateText serves the exported ai.generate v1 plugin function.
func (m *module) generateText(params json.RawMessage, call *lithe.Context) (any, error) {
	var req generateRequest
	if len(params) > 0 {
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, lithe.NewPluginError("ai.invalidRequest", "Invalid generation request.")
		}
	}
	if strings.TrimSpace(req.Prompt) == "" || len(req.Prompt) > maxGeneratePromptBytes {
		return nil, lithe.NewPluginError("ai.invalidRequest", "Prompt must be non-empty and at most 32000 bytes.")
	}
	if len(req.System) > maxGenerateSystemBytes {
		return nil, lithe.NewPluginError("ai.invalidRequest", "System instruction must be at most 16000 bytes.")
	}
	effort := strings.TrimSpace(req.ReasoningEffort)
	if effort == "" {
		effort = "default"
	}
	ctx, done := callContext(call)
	defer done()
	provider, err := m.resolveGenerationProvider(ctx, strings.TrimSpace(req.ProviderID), strings.TrimSpace(req.Model))
	if err != nil {
		return nil, pluginGenerationError(err)
	}
	text, err := ai.DraftCompletion(ctx, m.aiClient, provider, ai.CompletionOptions{ReasoningEffort: effort}, req.System, req.Prompt)
	if err != nil {
		return nil, pluginGenerationError(err)
	}
	return map[string]any{"text": text}, nil
}

// generateCommitMessage serves the API-42 commit.generate action: it reads the workspace's
// staged changes through lithe/host/git/stagedChanges, drafts a commit message with the
// active provider, and returns {message, token} so Lithe verifies the index did not move.
func (m *module) generateCommitMessage(params json.RawMessage, call *lithe.Context) (any, error) {
	if call == nil || call.WorkspaceContext() == nil {
		return nil, lithe.NewPluginError("commit.noWorkspace", "Commit message generation requires a workspace context.")
	}
	var req commitActionRequest
	if len(params) > 0 {
		if err := json.Unmarshal(params, &req); err != nil {
			return nil, lithe.NewPluginError("commit.invalidRequest", "Invalid commit action request.")
		}
	}
	ctx, done := callContext(call)
	defer done()
	staged, err := call.Host().Git().StagedChanges(*call.WorkspaceContext(), defaultCommitDiffChars)
	if err != nil {
		return nil, pluginGenerationError(err)
	}
	files, err := commitEvidenceFromStaged(staged)
	if err != nil {
		return nil, err
	}
	provider, err := m.resolveGenerationProvider(ctx, "", "")
	if err != nil {
		return nil, pluginGenerationError(err)
	}
	options := ai.NewCommitOptions(commitLanguage(req.Language), false, "")
	message, err := ai.DraftCommitMessage(ctx, m.aiClient, provider, options, files)
	if err != nil {
		return nil, pluginGenerationError(err)
	}
	return map[string]any{"message": message, "token": staged.Token}, nil
}

func callContext(call *lithe.Context) (context.Context, func()) {
	if call == nil || call.Cancellation() == nil {
		return context.Background(), func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	call.Cancellation().OnCancel(cancel)
	return ctx, cancel
}

func commitLanguage(code string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(code)), "zh") {
		return "simplifiedChinese"
	}
	return "english"
}

func commitEvidenceFromStaged(staged *lithe.StagedChanges) ([]ai.EvidenceFile, error) {
	if staged == nil {
		return nil, lithe.NewPluginError("commit.empty", "There are no staged changes.")
	}
	var files []ai.EvidenceFile
	for _, repo := range staged.Repositories {
		for _, file := range repo.Files {
			switch file.Omitted {
			case "sensitive":
				return nil, lithe.NewPluginError("commit.sensitiveFile", "Refusing to send a potentially sensitive staged file to an AI provider.")
			case "binary":
				continue
			case "":
				if strings.TrimSpace(file.Diff) == "" {
					continue
				}
				original := file.OriginalCharacters
				if original == 0 {
					original = len([]rune(file.Diff))
				}
				files = append(files, ai.EvidenceFile{
					Path:               file.Path,
					ChangeKind:         file.ChangeKind,
					Diff:               file.Diff,
					OriginalCharacters: &original,
				})
			}
		}
	}
	if len(files) == 0 {
		return nil, lithe.NewPluginError("commit.empty", "There are no staged text diffs to generate a commit message from.")
	}
	return files, nil
}

func (m *module) resolveGenerationProvider(ctx context.Context, providerID, model string) (ai.Provider, error) {
	var lister globalProviderLister
	if m.kernel != nil {
		lister = m.kernel
	}
	var keys providerKeyGetter
	if m.providerKeys != nil {
		keys = m.providerKeys
	}
	return resolveModuleProvider(ctx, m.aiClient, lister, keys, providerID, model)
}

func resolveModuleProvider(ctx context.Context, k ai.Kernel, lister globalProviderLister, keys providerKeyGetter, providerID, model string) (ai.Provider, error) {
	if lister != nil {
		providers, err := lister.ListGlobalProviders(ctx)
		if err != nil {
			return ai.Provider{}, err
		}
		if providerID != "" {
			for _, candidate := range providers {
				if candidate.ID == providerID {
					return buildGlobalProvider(ctx, candidate, keys, model)
				}
			}
			return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableMissing}
		}
		for _, candidate := range providers {
			if !candidate.IsEnabled() {
				continue
			}
			if resolved, err := buildGlobalProvider(ctx, candidate, keys, model); err == nil {
				return resolved, nil
			}
		}
	} else if providerID != "" {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableMissing}
	}
	return ai.Choose(ctx, k, ai.Sources())
}

func buildGlobalProvider(ctx context.Context, p agents.GlobalProvider, keys providerKeyGetter, model string) (ai.Provider, error) {
	if !p.IsEnabled() {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableMissing}
	}
	if globalGenerationWire(p, "") == "" {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableProtocol}
	}
	models := globalGenerationModels(p)
	if model == "" {
		model = globalGenerationDefaultModel(p, models)
	}
	if model == "" {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableModel}
	}
	modelWire := ""
	for _, candidate := range p.Models {
		if candidate.ID == model {
			modelWire = candidate.Protocol
			break
		}
	}
	wire := globalGenerationWire(p, modelWire)
	if wire == "" {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableProtocol}
	}
	account := p.AccountForWire(wire)
	if account == "" || keys == nil {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableKey}
	}
	key, ok, err := keys.Get(ctx, p.ID, account)
	if err != nil || !ok || key == "" {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableKey}
	}
	name := p.Name
	if name == "" {
		name = p.ID
	}
	endpoint := p.EndpointForProtocol(wire)
	return ai.Provider{
		Source: "global", Name: name, Endpoint: endpoint, Model: model,
		Protocol: wire, Authentication: ai.ProtocolAuthentication(wire), APIKey: key,
		SkipTLSVerify: p.SkipTLSVerify,
	}, nil
}

func globalGenerationWire(p agents.GlobalProvider, modelWire string) string {
	if modelWire != "" {
		if ai.GenerationProtocol(modelWire) && p.EndpointForProtocol(modelWire) != "" {
			return modelWire
		}
		return ""
	}
	if ai.GenerationProtocol(p.Protocol) && p.BaseURL != "" {
		return p.Protocol
	}
	for _, ep := range p.Endpoints {
		if ai.GenerationProtocol(ep.Protocol) && ep.BaseURL != "" {
			return ep.Protocol
		}
	}
	return ""
}

func globalGenerationModels(p agents.GlobalProvider) []agents.GlobalModel {
	selected := false
	for _, m := range p.Models {
		selected = selected || m.Selected
	}
	var out []agents.GlobalModel
	for _, m := range p.Models {
		if (m.Selected || !selected) && globalGenerationWire(p, m.Protocol) != "" {
			out = append(out, m)
		}
	}
	return out
}

func globalGenerationDefaultModel(p agents.GlobalProvider, models []agents.GlobalModel) string {
	for _, m := range models {
		if m.ID == p.TrialModel {
			return m.ID
		}
	}
	if len(models) > 0 {
		return models[0].ID
	}
	return ""
}

func pluginGenerationError(err error) error {
	var pluginErr *lithe.PluginError
	var unavailable *ai.UnavailableError
	var status *ai.HTTPError
	var coreErr *core.Error
	switch {
	case errors.As(err, &pluginErr):
		return err
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, ai.ErrTimeout):
		return lithe.NewPluginError("ai.timeout", "The AI provider did not answer in time.")
	case errors.Is(err, ai.ErrNoProvider):
		return lithe.NewPluginError("ai.noProvider", "No AI provider is configured.")
	case errors.As(err, &unavailable):
		return lithe.NewPluginError("ai.providerUnavailable", "The selected AI provider is unavailable: "+unavailable.Reason+".")
	case errors.Is(err, ai.ErrResponseTooLarge):
		return lithe.NewPluginError("ai.responseTooLarge", "The AI provider's answer was too large.")
	case errors.As(err, &status):
		return lithe.NewPluginError("ai.httpError", "The AI provider refused the request with HTTP status "+strconv.Itoa(status.Status)+".")
	case errors.As(err, &coreErr):
		return lithe.NewPluginError("ai.rejected", "The AI request was refused: "+coreErr.Message+".")
	default:
		return lithe.NewPluginError("ai.failed", "The AI provider returned no usable answer.")
	}
}
