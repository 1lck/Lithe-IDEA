// Package records is what Lithe knows of the sessions agent CLIs recorded on this machine: their
// lists, texts and usage, and what the user set about them. The plugin of an agent reads its files;
// package sessions keeps what comes out of them.
//
// It answers the agentSessions.* and agentUsage.* commands of agents.Client and hands the others on
// to Core.
package records

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

// Call calls a function an agent plugin serves and reads its answer into result. With nil params it
// only makes sure that the plugin runs and has the function. A refusal is a *PluginFailure.
type Call func(plugin, function string, params, result any, timeout time.Duration) error

// PluginFailure is why an agent plugin did not do what it was asked.
type PluginFailure struct{ Code, Message string }

func (f *PluginFailure) Error() string { return f.Message }

// Records implements agents.Executor.
type Records struct {
	core agents.Executor
	call Call
	// failed records what went wrong without failing a command.
	failed func(operation string, err error)

	catalog atomic.Pointer[catalog]
	place   atomic.Pointer[place]
	prices  atomic.Pointer[sessions.PriceTable]
	windows contextWindows
	titles  titleCache
	// syncing has room for whoever reads the agents' files into the cache or drops records. Lists and
	// searches go on meanwhile.
	syncing chan struct{}

	mu sync.Mutex
	// listed is the price table of models.dev, nil without one. prices adds those the user set.
	listed *sessions.PriceTable
	limits map[string]rateSnapshot
	kept   userData
}

// place is where the records are and what the directories of the agents are resolved against.
type place struct {
	store       *sessions.Store
	cache, home string
	environment map[string]string
}

// New is the records over core, with the plugins that call reaches.
func New(core agents.Executor, call Call, failed func(operation string, err error)) *Records {
	r := &Records{core: core, call: call, failed: failed, syncing: make(chan struct{}, 1)}
	r.catalog.Store(&catalog{})
	return r
}

func refusal(code coreapi.ErrorCode, details, message string) error {
	return &coreapi.Error{Code: code, Details: details, Message: message}
}

// detailsOf is the stable name of a refusal, "" for any other error.
func detailsOf(err error) string {
	var refused *coreapi.Error
	if errors.As(err, &refused) {
		return refused.Details
	}
	return ""
}

// Execute runs one command of agents.Client.
func (r *Records) Execute(ctx context.Context, command string, payload, result any) error {
	switch command {
	case "agentSessions.configure":
		return handle(ctx, payload, result, r.configure)
	case "agentSessions.sync":
		return handle(ctx, payload, result, r.sync)
	case "agentSessions.forget":
		return handle(ctx, payload, result, r.forget)
	case "agentSessions.list":
		return handle(ctx, payload, result, r.list)
	case "agentSessions.search":
		return handle(ctx, payload, result, r.search)
	case "agentSessions.read":
		return handle(ctx, payload, result, r.read)
	case "agentSessions.page":
		return handle(ctx, payload, result, r.page)
	case "agentSessions.stats":
		return handle(ctx, payload, result, r.stats)
	case "agentSessions.calls":
		return handle(ctx, payload, result, r.calls)
	case "agentSessions.subagents":
		return handle(ctx, payload, result, r.subagents)
	case "agentSessions.resume":
		return handle(ctx, payload, result, r.resume)
	case "agentSessions.export":
		return handle(ctx, payload, result, r.export)
	case "agentSessions.archive":
		return handle(ctx, payload, result, r.archive)
	case "agentSessions.files":
		return handle(ctx, payload, result, r.files)
	case "agentUsage.read":
		return handle(ctx, payload, result, r.readSettings)
	case "agentUsage.setPrice":
		return handle(ctx, payload, result, r.setPrice)
	case "agentUsage.setAlert":
		return handle(ctx, payload, result, r.setAlert)
	case "agentUsage.setCurrency":
		return handle(ctx, payload, result, r.setCurrency)
	case "agentUsage.setGateway":
		return handle(ctx, payload, result, r.setGateway)
	case "agentUsage.refreshRateLimits":
		return handle(ctx, payload, result, r.refreshRateLimits)
	case "agentUsage.refreshExchangeRates":
		return handle(ctx, payload, result, r.refreshExchangeRates)
	case "agentUsage.rateLimitHistory":
		return handle(ctx, payload, result, r.rateLimitHistory)
	}
	err := r.core.Execute(ctx, command, payload, result)
	if view, ok := result.(*agents.ProvidersView); ok && err == nil {
		r.windows.keep(view)
	}
	return err
}

// nothing is the answer of a command that only does something.
type nothing struct{}

// handle runs work with the payload and the result in its own types, or through JSON when the caller
// has others.
func handle[Q, A any](ctx context.Context, payload, result any, work func(context.Context, Q) (A, error)) error {
	request, ok := payload.(Q)
	if !ok && convertJSON(payload, &request) != nil {
		return refusal(coreapi.CodeInvalidRequest, "agents.invalidPayload", "Invalid agent command payload")
	}
	answer, err := work(ctx, request)
	if err != nil || result == nil {
		return err
	}
	if target, ok := result.(*A); ok {
		*target = answer
		return nil
	}
	return convertJSON(answer, result)
}

func convertJSON(from, to any) error {
	data, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, to)
}

func (r *Records) configure(ctx context.Context, config agents.RecordsConfig) (agents.RecordsConfigured, error) {
	var answer agents.RecordsConfigured
	if !filepath.IsAbs(config.CacheDirectory) || !filepath.IsAbs(config.UserHome) ||
		config.DataDirectory != "" && (!filepath.IsAbs(config.DataDirectory) || config.DataDirectory == config.CacheDirectory) {
		return answer, refusal(coreapi.CodeInvalidRequest, "agentSessions.invalidDirectory",
			"The cache directory, data directory and user home must be absolute paths, and the data directory is not the cache directory.")
	}
	release, err := r.exclusive(ctx)
	if err != nil {
		return answer, err
	}
	defer release()
	before := r.place.Load()
	next := place{cache: filepath.Clean(config.CacheDirectory), home: config.UserHome, environment: config.Environment}
	moved := before == nil || before.cache != next.cache
	if moved {
		if next.store, err = sessions.Open(ctx, next.cache); err != nil {
			return answer, err
		}
	} else {
		next.store = before.store
	}
	r.mu.Lock()
	if r.kept.directory != config.DataDirectory {
		r.kept = r.openUserData(config.DataDirectory)
	}
	if moved {
		r.limits = r.readLimits(next.cache)
	}
	next.store.SetGateways(r.kept.settings.Gateways)
	r.listed = nil
	if config.PricesFile != "" {
		if table, err := readPriceFile(config.PricesFile); err == nil {
			r.listed, answer.PricedModels = table, table.Models()
		} else {
			answer.PricesError = string(codeOf(err))
			r.failed("agent_prices", err)
		}
	}
	r.applyPrices()
	r.mu.Unlock()
	r.place.Store(&next)
	if moved && before != nil {
		r.titles.forget("")
		return answer, before.store.Close()
	}
	return answer, nil
}

func codeOf(err error) coreapi.ErrorCode {
	var failed *coreapi.Error
	if errors.As(err, &failed) {
		return failed.Code
	}
	return coreapi.CodeUnknown
}

func readPriceFile(path string) (*sessions.PriceTable, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, refusal(coreapi.CodeEntryNotFound, "", "Could not read the price table.")
	}
	return sessions.ReadPrices(data)
}

// applyPrices makes the prices every cost uses. r.mu is held.
func (r *Records) applyPrices() { r.prices.Store(r.listed.WithCustom(r.kept.settings.Prices)) }

// exclusive waits until nobody else changes the cache.
func (r *Records) exclusive(ctx context.Context) (release func(), err error) {
	select {
	case r.syncing <- struct{}{}:
		return func() { <-r.syncing }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (r *Records) at() (*place, error) {
	if at := r.place.Load(); at != nil {
		return at, nil
	}
	return nil, refusal(coreapi.CodeInvalidRequest, "agentSessions.notConfigured", "The agent session cache is not configured.")
}

// optional is a time or a count a command leaves out with 0.
func optional(value int64) *int64 {
	if value == 0 {
		return nil
	}
	return &value
}

func value[T any](optional *T) T {
	if optional == nil {
		var zero T
		return zero
	}
	return *optional
}
