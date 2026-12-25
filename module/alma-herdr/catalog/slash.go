package catalog

// Port of origin src/lib/herdr/agentCommands.ts: what "/" offers in a
// pane's composer.

import (
	"regexp"
	"sort"
	"strings"
)

// SlashCommand is HerdrSlashCommand.
type SlashCommand struct {
	Name        string
	Description string
	Hint        string
	// Source: builtin | command | skill | prompt.
	Source string
}

func builtin(name, desc string, hint ...string) SlashCommand {
	c := SlashCommand{Name: name, Description: desc, Source: "builtin"}
	if len(hint) > 0 {
		c.Hint = hint[0]
	}
	return c
}

var claudeCommands = []SlashCommand{
	builtin("compact", "Clear the conversation but keep a summary in context", "<instructions>"),
	builtin("clear", "Clear the conversation and free up context"),
	builtin("context", "Show how the context is used"),
	builtin("cost", "Show the cost and duration of this session"),
	builtin("init", "Write a CLAUDE.md with notes on the codebase"),
	builtin("review", "Review a pull request", "<pr>"),
	builtin("security-review", "Review the changes on this branch for security issues"),
	builtin("pr-comments", "Get the comments on a GitHub pull request", "<pr>"),
	builtin("add-dir", "Add a working directory", "<path>"),
	builtin("model", "Switch to another model", "<model>"),
}

var codexCommands = []SlashCommand{
	builtin("model", "Choose what model and reasoning effort to use"),
	builtin("permissions", "Choose what Codex is allowed to do"),
	builtin("review", "Review any changes and find issues"),
	builtin("new", "Start a new chat during a conversation"),
	builtin("resume", "Resume a saved chat"),
	builtin("fork", "Fork the current chat"),
	builtin("init", "Create an AGENTS.md file with instructions for Codex"),
	builtin("compact", "Summarize the conversation to prevent hitting the context limit"),
	builtin("diff", "Show git diff (including untracked files)"),
	builtin("mention", "Mention a file"),
	builtin("status", "Show current session configuration and token usage"),
	builtin("mcp", "List configured MCP tools"),
	builtin("quit", "Exit Codex"),
}

var piCommands = []SlashCommand{
	builtin("model", "Select model", "<provider/model>"),
	builtin("thinking", "Set thinking level", "<level>"),
	builtin("new", "Start a new session"),
	builtin("resume", "Resume a different session"),
	builtin("compact", "Manually compact the session context"),
	builtin("tree", "Navigate the session tree"),
	builtin("fork", "Create a new fork from a previous user message"),
	builtin("clone", "Duplicate the current session at the current position"),
	builtin("session", "Show session info and stats"),
	builtin("name", "Set session display name"),
	builtin("settings", "Open settings menu"),
	builtin("scoped-models", "Enable or disable models for Ctrl+P cycling"),
	builtin("export", "Export the session"),
	builtin("copy", "Copy the last agent message to the clipboard"),
	builtin("reload", "Reload keybindings, extensions, skills, prompts and themes"),
	builtin("hotkeys", "Show all keyboard shortcuts"),
	builtin("quit", "Quit pi"),
}

// ompCommands are oh-my-pi's own, all of them: one that opens a full-screen
// view of omp's is answered on the pane's screen (CommandShowsOnScreen).
var ompCommands = []SlashCommand{
	builtin("model", "Switch model for this session"),
	builtin("switch", "Switch model for this session only", "[model]"),
	builtin("new", "Start a new session"),
	builtin("clear", "Clear the conversation context in place, keeping the session"),
	builtin("compact", "Manually compact the session context"),
	builtin("handoff", "Summarize the session into a handoff document and compact in place", "[focus instructions]"),
	builtin("resume", "Resume a different session", "[session id]"),
	builtin("retry", "Retry the last failed agent turn"),
	builtin("plan", "Toggle plan mode (agent plans before executing)", "[prompt]"),
	builtin("goal", "Toggle goal mode (persistent autonomous objective for this session)"),
	builtin("btw", "Ask a side question", "[question]"),
	builtin("queue", "Queue a message for after the agent yields", "<message>"),
	builtin("fast", "Toggle fast service"),
	builtin("context", "Show estimated context usage breakdown"),
	builtin("usage", "Show provider usage and limits"),
	builtin("todo", "View or modify the agent's todo list"),
	builtin("rename", "Rename the current session (omit title to generate)", "[title]"),
	builtin("export", "Export session to HTML file", "[path]"),
	builtin("restart", "Restart omp with the same launch flags, resuming this session"),
	builtin("effort", "Set reasoning effort (thinking level) for this session", "[level]"),
	builtin("loop", "Toggle loop mode: the next prompt re-submits after every yield", "[count]"),
	builtin("guided-goal", "Have the agent interview you in chat, then set up goal mode"),
	builtin("plan-review", "Re-open the plan review for the latest plan (plan mode only)"),
	builtin("vibe", "Toggle vibe mode (persistent fast/good worker sessions; read-only toolset)"),
	builtin("ultrafast", "Toggle Ultrafast service on supported OpenAI-family models"),
	builtin("slow", "Toggle slow mode (flex tier, lower priority)"),
	builtin("skillful", "Toggle listing available skills in the system prompt (session only)"),
	builtin("extended-context", "Toggle extended context windows"),
	builtin("computer", "Toggle computer use for this session"),
	builtin("advisor", "Toggle the advisor (a second model that reviews each turn and injects notes)"),
	builtin("force", "Force next turn to use a specific tool", "<tool>"),
	builtin("schedule", "Send a prompt later: after a duration, at a time, or when the rate limit resets"),
	builtin("pause", "Freeze all agents (main, subagents, advisor) until resumed"),
	builtin("tan", "Run a full background agent on tangential work"),
	builtin("cleanse", "Detect and fix project diagnostics with parallel subagents"),
	builtin("omfg", "Forge a rule from a complaint to stop a recurring behavior"),
	builtin("ratchet", "Build (or reuse) an eval for an LLM flow, then hillclimb it unattended"),
	builtin("commit", "Commit only the changes this agent and its subagents made"),
	builtin("prewalk", "Arm, restart, or cancel a one-shot model handoff"),
	builtin("modelpreset", "Save and switch model presets (role models + thinking level)"),
	builtin("sampling", "Show or set sampling overrides for this session (provider support varies)"),
	builtin("fresh", "Reset provider stream state without changing the local transcript"),
	builtin("shake", "Drop heavy content from context (tool results, large blocks)"),
	builtin("delete", "Delete the current session and start a new one"),
	builtin("branch", "Rewind to a previous message in a new session, keeping this one unchanged"),
	builtin("fork", "Fork this session, or open it in a multiplexer pane or window"),
	builtin("tree", "Navigate session tree (switch branches)"),
	builtin("pin", "Pin or unpin a session at the top of the resume list"),
	builtin("unpin", "Unpin a session from the top of the resume list"),
	builtin("move", "Move the current session to a different directory", "<path>"),
	builtin("wt", "Move this session into a new worktree, changes included"),
	builtin("add-dir", "Add a workspace directory to this session (multi-root)", "<path>"),
	builtin("remove-dir", "Remove a workspace directory from this session", "<path>"),
	builtin("dirs", "List this session's workspace directories"),
	builtin("session", "Session management commands"),
	builtin("jobs", "Show async background jobs status"),
	builtin("tools", "Show tools currently visible to the agent"),
	builtin("memory", "Inspect and operate memory maintenance"),
	builtin("secrets", "Manage saved and session secrets (list, add, rm)"),
	builtin("mcp", "Manage MCP servers (add, list, remove, test)"),
	builtin("ssh", "Manage SSH hosts (add, list, remove)"),
	builtin("skills", "Search, install, and update registry skills; review learned skills"),
	builtin("plugins", "View and manage installed plugins"),
	builtin("marketplace", "Manage marketplace plugin sources and installed plugins"),
	builtin("reload-plugins", "Reload plugin skills, commands, agents, and MCP"),
	builtin("extensions", "Open Extension Control Center dashboard"),
	builtin("agents", "Open the agents hub (per-agent model, prewalk, and advisor)"),
	builtin("hub", "Open the live Agent Hub (subagents, including finished ones)"),
	builtin("git", "Open the git UI (split diff viewer, staging, commit composer)"),
	builtin("local", "Open a session local:// file in $EDITOR (picker when no name given)", "[name]"),
	builtin("copy", "Pick text or code from the conversation to copy"),
	builtin("open", "Open the last link from the conversation in your browser"),
	builtin("dump", "Copy session transcript to clipboard (and write LLM request JSON to tmp)"),
	builtin("share", "Share session via an encrypted link (share server or secret gist)"),
	builtin("collab", "Share this session live via a relay"),
	builtin("join", "Join a shared collab session"),
	builtin("leave", "Leave the collab session"),
	builtin("trace", "Open this session's trace in the stats dashboard"),
	builtin("stats", "Launch the local stats dashboard"),
	builtin("security", "Plan, run, inspect, import, and compare security scans"),
	builtin("live", "Start Codex-backed realtime voice mode"),
	builtin("record", "Start or stop recording this screen to a replayable file (omp play)"),
	builtin("browser", "Toggle browser eval-prelude headless vs visible mode"),
	builtin("forget-approvals", "Forget every file and folder approval Ask and remember has recorded"),
	builtin("debug", "Open debug tools selector"),
	builtin("settings", "Open settings menu"),
	builtin("setup", "Open provider setup"),
	builtin("login", "Login with OAuth provider"),
	builtin("logout", "Logout from OAuth provider"),
	builtin("hotkeys", "Show all keyboard shortcuts"),
	builtin("changelog", "Show changelog entries"),
	builtin("quit", "Quit omp"),
}

// agyCommands are Antigravity CLI's own (agy 1.5.20's "/" list); its
// skills follow them in agy's list but are each user's own.
var agyCommands = []SlashCommand{
	builtin("add-dir", "Add a directory to the workspace"),
	builtin("agents", "List available custom agents"),
	builtin("artifact", "View and review artifacts"),
	builtin("btw", "Ask a side question without interrupting the current task"),
	builtin("changelog", "Show release notes and changes"),
	builtin("clear", "Clear conversation and start a new one"),
	builtin("codesearch", "Search code in the workspace (usage: /codesearch <query>)"),
	builtin("config", "Open settings panel"),
	builtin("context", "Visualize current context usage"),
	builtin("copy", "Copy the last planner response to the clipboard, the n-th with '/copy n', or the /btw answer with '/copy btw'"),
	builtin("credits", "Show remaining G1 credits and purchase link"),
	builtin("diff", "View uncommitted changes and per-turn diffs"),
	builtin("effort", "Set the reasoning effort"),
	builtin("exit", "Exit the CLI"),
	builtin("feedback", "Submit qualitative feedback to improve the agent"),
	builtin("fork", "Create a branch of the current conversation at this point, optionally specifying a project ID to fork into"),
	builtin("help", "Show available commands and keybindings"),
	builtin("hooks", "Manage hook configurations for tool events"),
	builtin("keybindings", "Set custom keybindings"),
	builtin("logout", "Log out"),
	builtin("mcp", "Manage MCP servers"),
	builtin("model", "Set a model, or run a single prompt on another model"),
	builtin("open", "Open a file or view opened/edited files"),
	builtin("permissions", "Manage tool permissions"),
	builtin("plugin", "Manage, discover, install, uninstall, enable, and disable plugins"),
	builtin("projects", "Create and edit projects"),
	builtin("record", "Dictate a prompt using your microphone"),
	builtin("remote-control", "Turn on remote control for this session (off to disable)"),
	builtin("rename", "Rename the current conversation"),
	builtin("resume", "Browse and resume past conversations"),
	builtin("rewind", "Rewind conversation to a previous message"),
	builtin("skills", "List available skills"),
	builtin("statusline", "Toggle the statusline"),
	builtin("tasks", "View background tasks"),
	builtin("thinking", "Toggle streaming the model's full thinking in the transcript"),
	builtin("title", "Toggle custom terminal window title"),
	builtin("usage", "View model quota usage"),
	builtin("voice", "Dictate a prompt or talk with the agent by voice"),
	builtin("goal", "Run until the specified goal is completely finished."),
	builtin("compact", "Compact the conversation now (summarize history to free up the context window)."),
	builtin("schedule", "Run an instruction on a recurring schedule or as a one-time timer."),
	builtin("browser", "Invoke a browser agent for web tasks."),
	builtin("plan", "Plan carefully before executing a task."),
	builtin("grill-me", "Interview me to align on a plan."),
	builtin("teamwork", "Invoke a team of agents to autonomously tackle large projects."),
	builtin("learn", "Reflect on recent successes or corrections to capture reusable skills or rules."),
	builtin("boost", "Invoke the Boost multi-agent orchestrator for complex tasks."),
}

// BuiltinSlashCommands is what the "/" list of agent has by itself.
func BuiltinSlashCommands(agent string) []SlashCommand {
	switch agent {
	case "claude":
		return claudeCommands
	case "codex":
		return codexCommands
	case "pi":
		return piCommands
	case "omp":
		return ompCommands
	case "agy":
		return agyCommands
	}
	return nil
}

// MergeSlashCommands is mergeSlashCommands.
func MergeSlashCommands(builtins, own []SlashCommand) []SlashCommand {
	mine := map[string]bool{}
	for _, c := range own {
		mine[c.Name] = true
	}
	out := make([]SlashCommand, 0, len(builtins)+len(own))
	for _, c := range builtins {
		if !mine[c.Name] {
			out = append(out, c)
		}
	}
	return append(out, own...)
}

var reSlashQuery = regexp.MustCompile(`^/([\w:.-]*)$`)

var reMentionQuery = map[string]*regexp.Regexp{
	"$": regexp.MustCompile(`(^|\s)\$([\w:.-]*)$`),
	"@": regexp.MustCompile(`(^|\s)@([\w:.-]*)$`),
}

// MentionSigil is what the agent's composer lists mentions after (GET
// /api/herdr/commands?kind=mentions): "$" for codex's skills (Discord:
// xsw), "@" for Claude Code's subagents (X: @Michael25651150); "" for an
// agent with none.
func MentionSigil(agent string) string {
	switch agent {
	case "codex":
		return "$"
	case "claude":
		return "@"
	}
	return ""
}

// MentionQueryOf is MentionQuery for sigil ("$" or "@"): an "@name" at the
// end of text, after a space or at its start, as Claude Code's composer
// lists its subagents on "@" (a mail address's "@" is not one).
func MentionQueryOf(sigil, text string) (query string, at int, ok bool) {
	re := reMentionQuery[sigil]
	if re == nil {
		return "", 0, false
	}
	m := re.FindStringSubmatchIndex(text)
	if m == nil {
		return "", 0, false
	}
	return text[m[4]:m[5]], m[4] - 1, true
}

// MatchMentions is the mention list narrowed to query. Claude Code's
// subagents match by name only, "agent-" typed in front or not: "@" starts
// many a word that is no agent, and a description matching it would take
// the Return that sends.
func MatchMentions(sigil string, list []SlashCommand, query string) []SlashCommand {
	if sigil != "@" {
		return MatchSlashCommands(list, query)
	}
	q := strings.ToLower(query)
	if len(q) >= 6 && q[:6] == "agent-" {
		q = q[6:]
	}
	var out []SlashCommand
	for _, c := range MatchSlashCommands(list, q) {
		if strings.Contains(strings.ToLower(c.Name), q) {
			out = append(out, c)
		}
	}
	return out
}

// MentionText is what a picked mention puts in the message: "$skill" for
// codex, "@agent-<name>" for Claude Code, the form it takes typed or
// pasted (its parser reads @agent-<name> and @"<name> (agent)").
func MentionText(sigil, name string) string {
	if sigil == "@" {
		return "@agent-" + name
	}
	return sigil + name
}

// SlashQuery is slashQuery; ok is false when text isn't just a command name.
func SlashQuery(text string) (string, bool) {
	m := reSlashQuery.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// MatchSlashCommands is matchSlashCommands.
func MatchSlashCommands(commands []SlashCommand, query string) []SlashCommand {
	q := strings.ToLower(query)
	if q == "" {
		return commands
	}
	rank := func(c SlashCommand) int {
		n := strings.ToLower(c.Name)
		if strings.HasPrefix(n, q) {
			return 0
		}
		for _, part := range strings.Split(n, ":") {
			if strings.HasPrefix(part, q) {
				return 0
			}
		}
		if strings.Contains(n, q) {
			return 1
		}
		if strings.Contains(strings.ToLower(c.Description), q) {
			return 2
		}
		return 3
	}
	type ranked struct {
		c SlashCommand
		r int
	}
	var list []ranked
	for _, c := range commands {
		if r := rank(c); r < 3 {
			list = append(list, ranked{c, r})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].r < list[j].r })
	out := make([]SlashCommand, len(list))
	for i, x := range list {
		out[i] = x.c
	}
	return out
}
