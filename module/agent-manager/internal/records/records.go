// Package records is what Lithe knows of the sessions agent CLIs recorded on this machine: their
// lists, texts and usage, and what the user set about them. The plugin of an agent reads its files;
// package sessions keeps what comes out of them.
//
// It answers the agentSessions.* and agentUsage.* commands of agents.Client and hands the others on
// to Core.
package records

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

// Records implements agents.Executor.
type Records struct {
	core    agents.Executor
	plugins *adapter.Plugins
	// failed records what went wrong without failing a command.
	failed func(operation string, err error)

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
	store *sessions.Store
	cache string
	adapter.Place
}

// New is the records over core, as the plugins read them.
func New(core agents.Executor, plugins *adapter.Plugins, failed func(operation string, err error)) *Records {
	return &Records{core: core, plugins: plugins, failed: failed, syncing: make(chan struct{}, 1)}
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
		return agents.Handle(ctx, payload, result, r.configure)
	case "agentSessions.sync":
		return agents.Handle(ctx, payload, result, r.sync)
	case "agentSessions.forget":
		return agents.Handle(ctx, payload, result, r.forget)
	case "agentSessions.list":
		return agents.Handle(ctx, payload, result, r.list)
	case "agentSessions.search":
		return agents.Handle(ctx, payload, result, r.search)
	case "agentSessions.read":
		return agents.Handle(ctx, payload, result, r.read)
	case "agentSessions.page":
		return agents.Handle(ctx, payload, result, r.page)
	case "agentSessions.stats":
		return agents.Handle(ctx, payload, result, r.stats)
	case "agentSessions.calls":
		return agents.Handle(ctx, payload, result, r.calls)
	case "agentSessions.subagents":
		return agents.Handle(ctx, payload, result, r.subagents)
	case "agentSessions.resume":
		return agents.Handle(ctx, payload, result, r.resume)
	case "agentSessions.export":
		return agents.Handle(ctx, payload, result, r.export)
	case "agentSessions.archive":
		return agents.Handle(ctx, payload, result, r.archive)
	case "agentSessions.files":
		return agents.Handle(ctx, payload, result, r.files)
	case "agentUsage.read":
		return agents.Handle(ctx, payload, result, r.readSettings)
	case "agentUsage.setPrice":
		return agents.Handle(ctx, payload, result, r.setPrice)
	case "agentUsage.setAlert":
		return agents.Handle(ctx, payload, result, r.setAlert)
	case "agentUsage.setCurrency":
		return agents.Handle(ctx, payload, result, r.setCurrency)
	case "agentUsage.setGateway":
		return agents.Handle(ctx, payload, result, r.setGateway)
	case "agentUsage.setModelAlias":
		return agents.Handle(ctx, payload, result, r.setModelAlias)
	case "agentUsage.refreshRateLimits":
		return agents.Handle(ctx, payload, result, r.refreshRateLimits)
	case "agentUsage.refreshExchangeRates":
		return agents.Handle(ctx, payload, result, r.refreshExchangeRates)
	case "agentUsage.rateLimitHistory":
		return agents.Handle(ctx, payload, result, r.rateLimitHistory)
	}
	err := r.core.Execute(ctx, command, payload, result)
	if view, ok := result.(*agents.ProvidersView); ok && err == nil {
		r.windows.keep(view)
	}
	return err
}

// nothing is the answer of a command that only does something.
type nothing struct{}

func (r *Records) configure(ctx context.Context, config agents.RecordsConfig) (agents.RecordsConfigured, error) {
	var answer agents.RecordsConfigured
	if !filepath.IsAbs(config.CacheDirectory) || !filepath.IsAbs(config.UserHome) ||
		config.DataDirectory != "" && (!filepath.IsAbs(config.DataDirectory) || config.DataDirectory == config.CacheDirectory) {
		return answer, agents.Refuse(coreapi.CodeInvalidRequest, "agentSessions.invalidDirectory",
			"The cache directory, data directory and user home must be absolute paths, and the data directory is not the cache directory.")
	}
	release, err := r.exclusive(ctx)
	if err != nil {
		return answer, err
	}
	defer release()
	before := r.place.Load()
	next := place{cache: filepath.Clean(config.CacheDirectory), Place: adapter.Place{Home: config.UserHome, Environment: config.Environment}}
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
	next.store.SetModelAliases(r.kept.settings.ModelAliases)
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
		return nil, agents.Refuse(coreapi.CodeEntryNotFound, "", "Could not read the price table.")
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
	return nil, agents.Refuse(coreapi.CodeInvalidRequest, "agentSessions.notConfigured", "The agent session cache is not configured.")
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
