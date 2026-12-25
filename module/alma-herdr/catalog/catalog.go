// Package catalog says what each coding agent's CLI offers: the models and
// thinking levels it can run on, what it starts on, the commands its "/"
// lists and the skills or subagents its "$" and "@" do. All of it is read
// from the CLI itself or from the files it reads, never guessed.
//
// Ported from Alma's Herdr (github.com/yetone/alma, MIT; see LICENSE.alma):
// server-go/internal/herdr and desktop-native/internal/herdr, as of commit
// 6a762a702d8f. Keep the names, so that its later changes can be compared.
package catalog

import (
	"os"
	"path/filepath"
	"sync"
	"time"
)

// refreshAfter is how old an answer may be before asking reads it again,
// behind the one given.
const refreshAfter = 20 * time.Second

// Catalog answers at once with what it knows and reads the rest in the
// background: a CLI can take seconds to list its models, and a view asks on
// every paint. Safe for several goroutines.
type Catalog struct {
	// DataDir keeps the models the CLIs listed across restarts; "" for memory
	// alone.
	DataDir string
	// Changed, if set, is called from another goroutine when an answer changed.
	Changed func()

	models modelsState

	mu      sync.Mutex
	answers map[answerKey]*answer
	now     func() time.Time
	roots   func(cwd string) AgentConfigRoots
}

type answerKey struct{ kind, agent, cwd string }

type answer struct {
	at       time.Time
	busy     bool // being read
	done     bool // read whole at least once
	launch   AgentLaunch
	commands []SlashCommand
}

func (c *Catalog) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *Catalog) configRoots(cwd string) AgentConfigRoots {
	if c.roots != nil {
		return c.roots(cwd)
	}
	return liveConfigRoots(cwd)
}

// ask gives the last answer for key, and reads a new one behind it when it
// is old or there is none.
func (c *Catalog) ask(key answerKey, read func() answer) answer {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.answers == nil {
		c.answers = map[answerKey]*answer{}
	}
	a := c.answers[key]
	if a == nil {
		a = &answer{}
		c.answers[key] = a
	}
	if !a.busy && (!a.done || c.clock().Sub(a.at) >= refreshAfter) {
		a.busy = true
		go func() {
			got := read()
			got.done = true
			c.put(key, got)
		}()
	}
	return *a
}

// put keeps an answer; one not done yet is shown until the rest is read.
func (c *Catalog) put(key answerKey, got answer) {
	got.at, got.busy = c.clock(), !got.done
	c.mu.Lock()
	*c.answers[key] = got
	c.mu.Unlock()
	if c.Changed != nil {
		c.Changed()
	}
}

// Launch is what agent can be started on in cwd, and what it starts on by
// itself. Loading is set while its first list is being read.
func (c *Catalog) Launch(agent, cwd string) AgentLaunch {
	key := answerKey{"launch", agent, absOr(cwd)}
	a := c.ask(key, func() answer {
		l := c.readLaunch(agent, key.cwd, true)
		if l.Loading {
			// What it starts on shows at once; its list follows.
			c.put(key, answer{launch: l})
			l = c.readLaunch(agent, key.cwd, false)
			l.Loading = false
		}
		return answer{launch: l}
	})
	if !a.done {
		a.launch.Loading = true
	}
	return a.launch
}

func (c *Catalog) readLaunch(agent, cwd string, fast bool) AgentLaunch {
	roots := c.configRoots(cwd)
	models, loading := c.agentModels(agent, roots, fast)
	cur := AgentCurrentWithModels(agent, roots, models)
	spec := agentLaunches[agent]
	return AgentLaunch{
		Models: models, Efforts: spec.efforts, ModelArgs: spec.model, EffortArgs: spec.effort,
		CurrentModel: cur.Model, CurrentEffort: cur.Effort, Loading: loading,
	}
}

// Commands is agent's "/" list in cwd: its own commands, then the user's,
// the project's and the plugins'.
func (c *Catalog) Commands(agent, cwd string) []SlashCommand {
	key := answerKey{"commands", agent, absOr(cwd)}
	a := c.ask(key, func() answer {
		return answer{commands: MergeSlashCommands(BuiltinSlashCommands(agent), listAgentCommands(agent, c.commandRoots(key.cwd)))}
	})
	if !a.done {
		return BuiltinSlashCommands(agent)
	}
	return a.commands
}

// Mentions is agent's list after its MentionSigil: codex's skills, Claude
// Code's subagents.
func (c *Catalog) Mentions(agent, cwd string) []SlashCommand {
	if MentionSigil(agent) == "" {
		return nil
	}
	key := answerKey{"mentions", agent, absOr(cwd)}
	return c.ask(key, func() answer {
		if agent == "codex" {
			return answer{commands: codexSkills(c.commandRoots(key.cwd))}
		}
		return answer{commands: claudeAgents(c.commandRoots(key.cwd))}
	}).commands
}

func (c *Catalog) commandRoots(cwd string) commandRoots {
	r := c.configRoots(cwd)
	return commandRoots{home: rootsHome(r), cwd: r.Cwd, claudeConfigDir: absOr(r.Env["CLAUDE_CONFIG_DIR"]), codexHome: absOr(r.Env["CODEX_HOME"])}
}

func absOr(dir string) string {
	if filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return ""
}

// DefaultDataDir is where the lists are kept: this module's folder in the
// user's cache folder, "" when there is none.
func DefaultDataDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "alma-herdr")
}
