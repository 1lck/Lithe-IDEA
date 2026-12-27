// Package versions tells which agent CLIs are behind. The plugin of an agent looks up the newest
// version: it knows where the CLI is published and which channel an installation follows. This
// package decides when a plugin is asked, checks its answers and keeps them in memory. Nothing asks
// in the background.
package versions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	// freshFor is how long an answer is not asked for again on its own, retryAfter how long a
	// failure is not.
	freshFor   = 6 * time.Hour
	retryAfter = 15 * time.Minute
	// exchangeTimeout is the plugin's budget to reach the place the CLI is published, checkTimeout
	// ours for the plugin.
	exchangeTimeout = 20 * time.Second
	checkTimeout    = 30 * time.Second
	maxResponse     = 1 << 20
	maxPageURL      = 2048
	// maxExactInteger is the largest integer every JSON reader takes exactly.
	maxExactInteger = 1<<53 - 1
)

// Versions implements agents.Executor: it answers agents.cliVersions and hands the other commands on.
type Versions struct {
	next    agents.Executor
	plugins *adapter.Plugins
	now     func() time.Time

	mu   sync.Mutex
	kept map[installation]*state
}

// installation is what an answer is about. Another plugin version may look elsewhere.
type installation struct{ agent, pluginVersion, toolPath string }

type state struct {
	latest *agents.LatestVersion
	// failure is of the last check, nil when it succeeded; latest is then of the check before.
	failure *agents.CheckFailure
	// checking is closed when the running check ends, nil without one.
	checking chan struct{}
}

// New answers agents.cliVersions over next.
func New(next agents.Executor, plugins *adapter.Plugins) *Versions {
	return &Versions{next: next, plugins: plugins, now: time.Now, kept: map[installation]*state{}}
}

// Execute runs one command of agents.Client.
func (v *Versions) Execute(ctx context.Context, command string, payload, result any) error {
	if command == "agents.cliVersions" {
		return agents.Handle(ctx, payload, result, v.read)
	}
	return v.next.Execute(ctx, command, payload, result)
}

type request struct {
	Agents []agents.CLIVersionQuery `json:"agents"`
	Check  string                   `json:"check"`
}

func (r request) validate() error {
	invalid := func(format string, args ...any) error {
		return agents.Refuse(coreapi.CodeInvalidRequest, agents.CodeInvalidVersionQuery, fmt.Sprintf(format, args...))
	}
	switch r.Check {
	case "", agents.CheckCached, agents.CheckIfStale, agents.CheckNow:
	default:
		return invalid("check is cached, ifStale or now.")
	}
	if len(r.Agents) == 0 || len(r.Agents) > agents.MaxVersionQueries {
		return invalid("agents names 1 to %d agents.", agents.MaxVersionQueries)
	}
	seen := map[string]bool{}
	for i, query := range r.Agents {
		switch {
		case seen[query.Agent]:
			return invalid("agents[%d].agent names an agent twice.", i)
		case query.InstalledVersion != "" && !agents.ValidVersion(query.InstalledVersion):
			return invalid("agents[%d].installedVersion is not a version.", i)
		case query.ToolPath != "" && !agents.ValidToolPath(query.ToolPath):
			return invalid("agents[%d].toolPath is not an absolute path.", i)
		}
		seen[query.Agent] = true
	}
	return nil
}

func (v *Versions) read(ctx context.Context, asked request) (agents.CLIVersions, error) {
	answer := agents.CLIVersions{Agents: []agents.CLIVersion{}, Updates: []agents.CLIUpdate{}}
	if err := asked.validate(); err != nil {
		return answer, err
	}
	connected := v.plugins.Agents()
	found := make([]*adapter.Agent, len(asked.Agents))
	for i, query := range asked.Agents {
		if found[i] = connected.Find(query.Agent); found[i] == nil {
			return answer, agents.Refuse(coreapi.CodeEntryNotFound, agents.CodeUnknownAgent, "No configured plugin declares this agent.")
		}
	}
	checks := asked.Check == agents.CheckIfStale || asked.Check == agents.CheckNow
	if checks {
		var running sync.WaitGroup
		for i, agent := range found {
			if agent.Declared.LatestVersion != nil && agent.MayRun {
				running.Go(func() { v.check(ctx, agent, asked.Agents[i], asked.Check == agents.CheckNow) })
			}
		}
		running.Wait()
		if err := ctx.Err(); err != nil {
			return answer, err
		}
	}
	for i, agent := range found {
		view := v.view(agent, asked.Agents[i])
		if checks && agent.Declared.LatestVersion != nil && !agent.MayRun {
			view.CheckFailed = &agents.CheckFailure{Code: agents.CodeRunNotGranted, AtMs: v.now().UnixMilli()}
		}
		if view.UpdateAvailable && agent.MayRun && agent.Update != nil {
			answer.Updates = append(answer.Updates, agents.CLIUpdate{Agent: view.Agent, DisplayName: view.DisplayName,
				From: view.InstalledVersion, To: view.Latest.Version, Arguments: agent.Update.Arguments})
		}
		answer.Agents = append(answer.Agents, view)
	}
	return answer, nil
}

func (v *Versions) view(agent *adapter.Agent, query agents.CLIVersionQuery) agents.CLIVersion {
	view := agents.CLIVersion{Agent: agent.Key, PluginID: agent.PluginID, AgentID: agent.AgentID, DisplayName: agent.DisplayName,
		ChecksLatestVersion: agent.Declared.LatestVersion != nil, MayRun: agent.MayRun, InstalledVersion: query.InstalledVersion, Update: agent.Update}
	v.mu.Lock()
	defer v.mu.Unlock()
	kept := v.kept[installationOf(agent, query)]
	if kept == nil || !view.ChecksLatestVersion {
		return view
	}
	view.CheckFailed = kept.failure
	if kept.latest != nil {
		latest := *kept.latest
		latest.Stale = v.elapsed(latest.CheckedAtMs) >= freshFor
		view.Latest = &latest
		if query.InstalledVersion != "" {
			view.Comparison = compare(query.InstalledVersion, latest.Version)
			view.UpdateAvailable = view.Comparison == agents.VersionOlder
		}
	}
	return view
}

func installationOf(agent *adapter.Agent, query agents.CLIVersionQuery) installation {
	return installation{agent.Key, agent.PluginVersion, query.ToolPath}
}

func (v *Versions) elapsed(sinceMs int64) time.Duration { return v.now().Sub(time.UnixMilli(sinceMs)) }

// check asks the plugin of agent, or waits for whoever is asking it.
func (v *Versions) check(ctx context.Context, agent *adapter.Agent, query agents.CLIVersionQuery, always bool) {
	about := installationOf(agent, query)
	v.mu.Lock()
	kept := v.kept[about]
	if kept == nil {
		kept = &state{}
		v.kept[about] = kept
	}
	if running := kept.checking; running != nil {
		v.mu.Unlock()
		select {
		case <-running:
		case <-ctx.Done():
		}
		return
	}
	fresh := kept.latest != nil && v.elapsed(kept.latest.CheckedAtMs) < freshFor
	resting := kept.failure != nil && v.elapsed(kept.failure.AtMs) < retryAfter
	if !always && (fresh || resting) {
		v.mu.Unlock()
		return
	}
	done := make(chan struct{})
	kept.checking = done
	v.mu.Unlock()

	latest, failure := v.ask(agent, query)

	v.mu.Lock()
	defer v.mu.Unlock()
	at := v.now().UnixMilli()
	if failure == "" {
		latest.CheckedAtMs = at
		kept.latest, kept.failure = latest, nil
	} else {
		kept.failure = &agents.CheckFailure{Code: failure, AtMs: at}
	}
	kept.checking = nil
	close(done)
}

// ask is one call of the plugin; failure is a code of agents.CheckFailure, "" with an answer.
func (v *Versions) ask(agent *adapter.Agent, query agents.CLIVersionQuery) (latest *agents.LatestVersion, failure string) {
	params := map[string]any{"agentID": agent.AgentID, "timeoutMilliseconds": exchangeTimeout.Milliseconds(), "maximumResponseBytes": maxResponse}
	if query.InstalledVersion != "" {
		params["installedVersion"] = query.InstalledVersion
	}
	if query.ToolPath != "" {
		params["toolPath"] = query.ToolPath
	}
	var answer json.RawMessage
	if err := v.plugins.Call(agent.PluginID, agent.Declared.LatestVersion.Function, params, &answer, checkTimeout); err != nil {
		var refused *adapter.Failure
		if errors.As(err, &refused) && refused.Code == adapter.Unavailable {
			return nil, agents.CodeBackendUnavailable
		}
		return nil, agents.CodeLatestVersionFailed
	}
	if latest = decode(answer); latest == nil {
		return nil, agents.CodeInvalidLatest
	}
	return latest, ""
}

// decode is the version a plugin answered, nil when the answer breaks the contract.
func decode(data []byte) *agents.LatestVersion {
	var answer struct {
		Format          string
		Version         *int
		Latest          string
		PublishedAtMs   *int64
		ReleaseNotesURL *string `json:"releaseNotesUrl"`
	}
	reader := json.NewDecoder(bytes.NewReader(data))
	reader.DisallowUnknownFields()
	if reader.Decode(&answer) != nil || answer.Format != "litheAgentLatestVersion" || answer.Version == nil || *answer.Version != 0 ||
		!agents.ValidVersion(answer.Latest) {
		return nil
	}
	latest := &agents.LatestVersion{Version: answer.Latest}
	if at := answer.PublishedAtMs; at != nil {
		if *at < 1 || *at > maxExactInteger {
			return nil
		}
		latest.PublishedAtMs = *at
	}
	if page := answer.ReleaseNotesURL; page != nil {
		if !validPageURL(*page) {
			return nil
		}
		latest.ReleaseNotesURL = *page
	}
	return latest
}

// validPageURL says the user can be sent to page: https, with a host and without credentials.
func validPageURL(page string) bool {
	rest, secure := strings.CutPrefix(page, "https://")
	if !secure || len(page) > maxPageURL || strings.ContainsFunc(page, func(r rune) bool { return r == '#' || unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return false
	}
	authority := rest
	if end := strings.IndexAny(rest, "/?"); end >= 0 {
		authority = rest[:end]
	}
	host, _, _ := strings.Cut(authority, ":")
	if v6, bracketed := strings.CutPrefix(authority, "["); bracketed {
		host, _, _ = strings.Cut(v6, "]")
	}
	return host != "" && !strings.Contains(authority, "@")
}
