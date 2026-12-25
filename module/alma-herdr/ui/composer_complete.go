package ui

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/theme"
)

type completionKind uint8

const (
	completeNone completionKind = iota
	completeSlash
	completeMention
)

type completionTrigger struct {
	kind  completionKind
	start int    // byte index of '/' or '@' in draft
	query string // text after '/' or '@'
	key   string // stable identity for Esc dismissal
}

type completionItem struct {
	kind   completionKind
	insert string // full token to substitute (e.g. "/compact " or "@ui/chat.go ")
	label  string // display title (e.g. "/compact" or "chat.go")
	args   string // optional argument hint (e.g. "<[model]>")
	detail string // second-line description or relative directory
	isDir  bool
}

const (
	maxSlashCompletionItems   = 200
	maxMentionCompletionItems = 50
)

// detectCompletion checks whether the end of draft is an active '/' command
// (at the start of the message) or '@' file/folder mention token.
func detectCompletion(draft string) completionTrigger {
	if draft == "" {
		return completionTrigger{}
	}
	trimmedLeft := strings.TrimLeft(draft, " \t")
	if strings.HasPrefix(trimmedLeft, "/") {
		start := len(draft) - len(trimmedLeft)
		rest := draft[start+1:]
		if !strings.ContainsAny(rest, " \t\r\n") {
			return completionTrigger{
				kind:  completeSlash,
				start: start,
				query: rest,
				key:   "/" + rest,
			}
		}
	}
	if at := strings.LastIndexByte(draft, '@'); at >= 0 {
		if at == 0 || draft[at-1] == ' ' || draft[at-1] == '\t' || draft[at-1] == '\n' {
			rest := draft[at+1:]
			if !strings.ContainsAny(rest, " \t\r\n") {
				return completionTrigger{
					kind:  completeMention,
					start: at,
					query: rest,
					key:   "@" + rest,
				}
			}
		}
	}
	return completionTrigger{}
}

func applyCompletion(draft string, trig completionTrigger, item completionItem) string {
	if trig.kind == completeNone || trig.start < 0 || trig.start > len(draft) {
		return draft
	}
	return draft[:trig.start] + item.insert
}

func (a *App) completionItems(sess core.Session, ps *paneState) (completionTrigger, []completionItem) {
	if sess.External {
		return completionTrigger{}, nil
	}
	trig := detectCompletion(ps.draft)
	if trig.kind == completeNone {
		ps.compDismissed = ""
		ps.compIndex = 0
		return completionTrigger{}, nil
	}
	if ps.compDismissed == trig.key {
		return completionTrigger{}, nil
	}
	if ps.compQuery != trig.key {
		ps.compQuery = trig.key
		ps.compIndex = 0
	}

	var items []completionItem
	switch trig.kind {
	case completeSlash:
		items = filterSlashCommands(sess.Agent, a.sessionCwd(sess), trig.query)
	case completeMention:
		items = filterMentionFiles(a.sessionCwd(sess), trig.query)
	}
	if len(items) == 0 {
		return trig, nil
	}
	if ps.compIndex < 0 {
		ps.compIndex = 0
	}
	if ps.compIndex >= len(items) {
		ps.compIndex = len(items) - 1
	}
	return trig, items
}

func (a *App) sessionCwd(sess core.Session) string {
	if sess.Cwd != "" {
		return sess.Cwd
	}
	if a.opts.Workspace != "" {
		return a.opts.Workspace
	}
	for _, ws := range a.backend.Workspaces() {
		if ws.ID == sess.WorkspaceID && ws.Folder != "" {
			return ws.Folder
		}
	}
	return ""
}

func (a *App) handleCompletionKey(sess core.Session, ps *paneState, ev gfx.KeyEvent) gfx.EventResult {
	trig, items := a.completionItems(sess, ps)
	if len(items) == 0 {
		return gfx.EventResult{}
	}
	switch ev.Key {
	case gfx.KeyUp:
		if ps.compIndex > 0 {
			ps.compIndex--
		} else {
			ps.compIndex = len(items) - 1
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyDown:
		ps.compIndex = (ps.compIndex + 1) % len(items)
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyEscape:
		ps.compDismissed = trig.key
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.KeyTab:
		ps.draft = applyCompletion(ps.draft, trig, items[ps.compIndex])
		ps.compDismissed = ""
		ps.compIndex = 0
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func (a *App) renderCompletionPopup(p theme.Palette, sess core.Session, ps *paneState) {
	trig, items := a.completionItems(sess, ps)
	if len(items) == 0 {
		return
	}

	header := "Commands"
	if trig.kind == completeMention {
		header = "Files"
	}
	cmdAccent := gfx.RGB(29, 99, 184)
	if p.Dark {
		cmdAccent = gfx.RGB(106, 169, 248)
	}

	ui.Column().
		Self(ui.Start).
		Width(328).
		MaxWidthPercent(100).
		Radius(theme.RadiusPopup).
		Background(p.Popover).
		Border(1, p.Border).
		Shadow(gfx.ShadowMD).
		PadSides(6, 6, 6, 6).
		Gap(2).
		Children(func() {
			ui.Text(header).
				FontSize(theme.FontMeta).
				Weight(gfx.WeightMedium).
				Color(p.MutedForeground).
				PadSides(2, 8, 4, 8)

			ui.Scroll().FillWidth().MaxHeight(268).Children(func() {
				ui.Column().FillWidth().Gap(2).Children(func() {
					for i, item := range items {
						idx, it := i, item
						active := idx == ps.compIndex
						ui.Key("comp-" + it.insert)
						row := ui.ButtonBase("Insert "+it.label).
							FillWidth().
							PadSides(7, 10, 7, 10).
							Radius(theme.RadiusRow).
							Items(ui.Center).
							Gap(10)
						if active {
							row = row.Background(p.Selected)
						} else {
							row = row.Hover(ui.Look{}.Background(p.Hover))
						}
						row.Children(func() {
							ic := iconTerminal
							if it.kind == completeMention {
								ic = iconFileText
								if it.isDir {
									ic = iconFolder
								}
							}
							ui.Icon(ic).Size(13, 13).Color(p.MutedForeground.WithAlpha(0.85)).Shrink(0)
							ui.Column().Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
									lblCol := cmdAccent
									if it.kind == completeMention {
										lblCol = p.Foreground
									}
									ui.Text(it.label).
										FontSize(theme.FontControl).
										Weight(gfx.WeightMedium).
										Mono().
										Color(lblCol).
										Ellipsis().
										Shrink(1).
										MinWidth(0)
									if it.args != "" {
										ui.Text(it.args).
											FontSize(theme.FontMeta).
											Mono().
											Color(p.MutedForeground).
											Ellipsis().
											Shrink(1).
											MinWidth(0)
									}
								})
								if it.detail != "" {
									ui.Text(it.detail).
										FontSize(theme.FontMeta).
										Mono().
										Color(p.ControlForeground).
										Ellipsis().
										FillWidth().
										MinWidth(0)
								}
							})
						})
						if row.Clicked() {
							ps.draft = applyCompletion(ps.draft, trig, it)
							ps.compDismissed = ""
							ps.compIndex = 0
						}
					}
				})
			})
		})
}

// --- Slash command catalog & disk discovery ---

type slashCmd struct {
	name   string
	args   string
	detail string
}

func builtinSlashCommands(agent core.AgentKind) []slashCmd {
	switch agent {
	case core.AgentClaude:
		return []slashCmd{
			{"model", "<[model]>", "Switch model for this session"},
			{"clear", "", "Clear the conversation context in place"},
			{"compact", "<[instructions]>", "Manually compact the session context"},
			{"resume", "<[session]>", "Resume a previous conversation"},
			{"rename", "<name>", "Rename the current session"},
			{"plan", "", "Toggle plan mode"},
			{"review", "<[target]>", "Review code changes"},
			{"security-review", "", "Run a security review of pending changes"},
			{"pr-comments", "", "View pull request comments"},
			{"status", "", "Show session, account, and model status"},
			{"context", "", "Inspect current context window usage"},
			{"cost", "", "Show token usage and estimated cost"},
			{"usage", "", "Show plan usage limits"},
			{"stats", "", "Show usage statistics"},
			{"copy", "", "Copy the last response to clipboard"},
			{"export", "<[file]>", "Export conversation to a file"},
			{"rewind", "", "Rewind conversation and/or code changes"},
			{"add-dir", "<path>", "Add a working directory to this session"},
			{"init", "", "Initialize CLAUDE.md project guide"},
			{"memory", "", "Edit Claude memory files"},
			{"agents", "", "Manage custom subagents"},
			{"skills", "", "List available skills"},
			{"mcp", "", "Manage MCP servers and tools"},
			{"hooks", "", "Manage hook configurations"},
			{"permissions", "", "View or update tool permissions"},
			{"sandbox", "", "Configure sandbox mode"},
			{"config", "", "Open Claude Code settings"},
			{"output-style", "<[style]>", "Set output style"},
			{"statusline", "", "Configure status line display"},
			{"ide", "", "Manage IDE integrations"},
			{"plugin", "", "Manage Claude Code plugins"},
			{"tasks", "", "List and manage background tasks"},
			{"todos", "", "List current todo items"},
			{"vim", "", "Toggle Vim editing mode"},
			{"doctor", "", "Check Claude Code installation health"},
			{"release-notes", "", "View Claude Code release notes"},
			{"login", "", "Switch or sign in to Anthropic account"},
			{"logout", "", "Sign out of Anthropic account"},
			{"help", "", "Show available commands"},
			{"exit", "", "Exit the session"},
		}
	case core.AgentCodex:
		return []slashCmd{
			{"model", "<[model]>", "Switch model and reasoning effort"},
			{"new", "", "Start a new session"},
			{"clear", "", "Clear the conversation context in place"},
			{"compact", "<[instructions]>", "Manually compact the session context"},
			{"resume", "<[session]>", "Resume a previous conversation"},
			{"rename", "<name>", "Rename the current session"},
			{"diff", "", "Show git diff of workspace changes"},
			{"review", "<[target]>", "Review current changes"},
			{"plan", "", "Switch to plan mode"},
			{"approvals", "", "Change command approval policy"},
			{"permissions", "", "Inspect or update permissions"},
			{"sandbox", "", "Inspect sandbox settings"},
			{"mention", "<[path]>", "Attach a workspace file"},
			{"skills", "", "List available skills"},
			{"mcp", "", "Inspect configured MCP servers"},
			{"status", "", "Show session and rate-limit status"},
			{"ps", "", "List running background processes"},
			{"undo", "", "Undo the last turn's file edits"},
			{"init", "", "Create AGENTS.md in this repository"},
			{"personality", "", "Configure assistant response style"},
			{"experimental", "", "Toggle experimental features"},
			{"feedback", "", "Send feedback to the Codex team"},
			{"logout", "", "Sign out of Codex"},
			{"help", "", "Show available commands"},
			{"quit", "", "Exit Codex"},
		}
	case core.AgentOmp:
		return []slashCmd{
			{"model", "", "Switch model for this session"},
			{"switch", "<[model]>", "Switch model for this session only"},
			{"new", "", "Start a new session"},
			{"clear", "", "Clear the conversation context in place"},
			{"compact", "<[instructions]>", "Manually compact the session context"},
			{"handoff", "<[focus instructions]>", "Hand off context to a fresh session"},
			{"plan", "", "Toggle plan mode"},
			{"review", "<[target]>", "Review code changes"},
			{"diff", "", "Show workspace diff"},
			{"status", "", "Show session status"},
			{"context", "", "Inspect context usage"},
			{"cost", "", "Show session token usage and cost"},
			{"resume", "<[session]>", "Resume a previous session"},
			{"sessions", "", "Browse recent sessions"},
			{"tree", "", "Navigate session branch tree"},
			{"fork", "", "Fork conversation from current point"},
			{"copy", "", "Copy last assistant message"},
			{"export", "<[file]>", "Export session transcript"},
			{"reload", "", "Reload skills, prompts, and extensions"},
			{"skills", "", "List loaded skills"},
			{"tools", "", "Toggle active tools"},
			{"mcp", "", "Manage MCP servers"},
			{"settings", "", "Open omp settings"},
			{"theme", "<[name]>", "Switch terminal theme"},
			{"hotkeys", "", "Show keyboard shortcuts"},
			{"login", "", "Log in to model provider"},
			{"logout", "", "Log out of model provider"},
			{"help", "", "Show available commands"},
			{"quit", "", "Exit omp"},
		}
	case core.AgentPi:
		return []slashCmd{
			{"model", "<[model]>", "Switch model for this session"},
			{"new", "", "Start a new session"},
			{"clear", "", "Clear the conversation context in place"},
			{"compact", "<[instructions]>", "Manually compact the session context"},
			{"resume", "<[session]>", "Resume a previous session"},
			{"sessions", "", "Browse recent sessions"},
			{"tree", "", "Navigate session tree"},
			{"fork", "", "Fork conversation"},
			{"copy", "", "Copy last assistant message"},
			{"export", "<[file]>", "Export session transcript"},
			{"reload", "", "Reload skills and extensions"},
			{"skills", "", "List loaded skills"},
			{"settings", "", "Open pi settings"},
			{"theme", "<[name]>", "Switch theme"},
			{"hotkeys", "", "Show keyboard shortcuts"},
			{"login", "", "Log in to provider"},
			{"logout", "", "Log out of provider"},
			{"help", "", "Show available commands"},
			{"quit", "", "Exit pi"},
		}
	default: // Antigravity
		return []slashCmd{
			{"model", "<[model]>", "Switch model for this session"},
			{"compact", "", "Compact conversation context"},
			{"clear", "", "Clear the conversation context in place"},
			{"new", "", "Start a new session"},
			{"plan", "", "Enter structured planning mode"},
			{"grill-me", "", "Align on design decisions via interview"},
			{"goal", "", "Run a thorough goal-driven session"},
			{"boost", "", "Deep thinking and multi-angle verification"},
			{"teamwork", "", "Coordinate a team of autonomous agents"},
			{"swarm", "", "Launch parallel swarm workers"},
			{"schedule", "", "Set a timer or recurring schedule"},
			{"browser", "", "Automate web browsing tasks"},
			{"learn", "", "Persist lessons into agent rules/skills"},
			{"review", "<[target]>", "Review code changes"},
			{"status", "", "Show session status"},
			{"skills", "", "List available skills"},
			{"mcp", "", "Inspect MCP servers"},
			{"help", "", "Show available commands"},
		}
	}
}

type slashCacheKey struct {
	agent core.AgentKind
	cwd   string
}

type cachedSlash struct {
	at   time.Time
	cmds []slashCmd
}

var (
	slashCacheMu sync.Mutex
	slashCache   = map[slashCacheKey]cachedSlash{}
)

// readDocDescription extracts a concise description from YAML frontmatter
// ("description: ...") or the first non-empty line of a markdown file.
func readDocDescription(path, fallback string) string {
	f, err := os.Open(path)
	if err != nil {
		return fallback
	}
	defer f.Close()
	buf := make([]byte, 2048)
	n, _ := f.Read(buf)
	if n <= 0 {
		return fallback
	}
	text := string(buf[:n])
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			line := strings.TrimSpace(lines[i])
			if line == "---" {
				break
			}
			if after, ok := strings.CutPrefix(line, "description:"); ok {
				desc := strings.TrimSpace(after)
				desc = strings.Trim(desc, `"'`)
				if desc != "" && desc != "|" && desc != ">" {
					return desc
				}
				if i+1 < len(lines) {
					next := strings.TrimSpace(lines[i+1])
					if next != "" && next != "---" {
						return next
					}
				}
			}
		}
	}
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimLeft(line, "#"))
		if line != "" && line != "---" {
			return line
		}
	}
	return fallback
}

func customSlashCommands(agent core.AgentKind, cwd string) []slashCmd {
	key := slashCacheKey{agent: agent, cwd: cwd}
	slashCacheMu.Lock()
	if c, ok := slashCache[key]; ok && time.Since(c.at) < 15*time.Second {
		slashCacheMu.Unlock()
		return c.cmds
	}
	slashCacheMu.Unlock()

	var cmds []slashCmd
	seen := map[string]bool{}
	add := func(name, detail string) {
		name = strings.TrimSpace(strings.TrimPrefix(name, "/"))
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		cmds = append(cmds, slashCmd{name: name, detail: detail})
	}
	scanMD := func(root, fallback string) {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			return
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return nil
			}
			rel = strings.TrimSuffix(filepath.ToSlash(rel), filepath.Ext(rel))
			name := strings.ReplaceAll(rel, "/", ":")
			add(name, readDocDescription(path, fallback))
			return nil
		})
	}
	scanSkills := func(root, fallback string) {
		entries, err := os.ReadDir(root)
		if err != nil {
			return
		}
		for _, e := range entries {
			// Follow symlinks: many skill managers symlink skill directories.
			skillMD := filepath.Join(root, e.Name(), "SKILL.md")
			if _, err := os.Stat(skillMD); err == nil {
				add(e.Name(), readDocDescription(skillMD, fallback))
			}
		}
	}

	home, _ := os.UserHomeDir()
	// 1. Project-local commands & skills first
	if cwd != "" {
		scanMD(filepath.Join(cwd, ".claude", "commands"), "Project command")
		scanMD(filepath.Join(cwd, ".codex", "prompts"), "Project prompt")
		scanMD(filepath.Join(cwd, ".omp", "commands"), "Project command")
		scanMD(filepath.Join(cwd, ".pi", "commands"), "Project command")
		scanSkills(filepath.Join(cwd, ".agents", "skills"), "Project skill")
		scanSkills(filepath.Join(cwd, ".claude", "skills"), "Project skill")
		scanSkills(filepath.Join(cwd, ".codex", "skills"), "Project skill")
		scanSkills(filepath.Join(cwd, ".omp", "skills"), "Project skill")
		scanSkills(filepath.Join(cwd, ".pi", "skills"), "Project skill")
	}

	// 2. Agent-specific & shared user commands and skills
	if home != "" {
		switch agent {
		case core.AgentClaude:
			scanMD(filepath.Join(home, ".claude", "commands"), "User command")
			scanSkills(filepath.Join(home, ".claude", "skills"), "Skill")
		case core.AgentCodex:
			scanMD(filepath.Join(home, ".codex", "prompts"), "User prompt")
			scanSkills(filepath.Join(home, ".codex", "skills"), "Skill")
		case core.AgentOmp:
			scanMD(filepath.Join(home, ".omp", "agent", "commands"), "User command")
			scanMD(filepath.Join(home, ".omp", "agent", "prompts"), "User prompt")
			scanSkills(filepath.Join(home, ".omp", "agent", "skills"), "Skill")
		case core.AgentPi:
			scanMD(filepath.Join(home, ".pi", "agent", "commands"), "User command")
			scanMD(filepath.Join(home, ".pi", "agent", "prompts"), "User prompt")
			scanSkills(filepath.Join(home, ".pi", "agent", "skills"), "Skill")
		case core.AgentAgy:
			scanMD(filepath.Join(home, ".gemini", "config", "commands"), "User command")
			scanSkills(filepath.Join(home, ".gemini", "config", "skills"), "Skill")
			scanSkills(filepath.Join(home, ".gemini", "antigravity-cli", "builtin", "skills"), "Built-in skill")
		}
		// Shared cross-agent skill directories
		scanSkills(filepath.Join(home, ".agents", "skills"), "Skill")
		scanSkills(filepath.Join(home, ".config", "alma", "skills"), "Alma skill")
	}

	slashCacheMu.Lock()
	slashCache[key] = cachedSlash{at: time.Now(), cmds: cmds}
	slashCacheMu.Unlock()
	return cmds
}

func filterSlashCommands(agent core.AgentKind, cwd, query string) []completionItem {
	q := strings.ToLower(strings.TrimSpace(query))
	all := make([]slashCmd, 0, 64)
	seen := map[string]bool{}
	for _, c := range builtinSlashCommands(agent) {
		seen[c.name] = true
		all = append(all, c)
	}
	for _, c := range customSlashCommands(agent, cwd) {
		if !seen[c.name] {
			seen[c.name] = true
			all = append(all, c)
		}
	}

	type scored struct {
		item  completionItem
		score int
	}
	var matches []scored
	for _, c := range all {
		nameL := strings.ToLower(c.name)
		detailL := strings.ToLower(c.detail)
		score := 0
		switch {
		case q == "":
			score = 1
		case strings.HasPrefix(nameL, q):
			score = 3
		case strings.Contains(nameL, q):
			score = 2
		case strings.Contains(detailL, q):
			score = 1
		default:
			continue
		}
		matches = append(matches, scored{
			item: completionItem{
				kind:   completeSlash,
				insert: "/" + c.name + " ",
				label:  "/" + c.name,
				args:   c.args,
				detail: c.detail,
			},
			score: score,
		})
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score > matches[j].score })
	if len(matches) > maxSlashCompletionItems {
		matches = matches[:maxSlashCompletionItems]
	}
	out := make([]completionItem, len(matches))
	for i, m := range matches {
		out[i] = m.item
	}
	return out
}

// --- Workspace file discovery for @ mentions ---

type fileEntry struct {
	rel   string
	base  string
	dir   string
	isDir bool
}

type cachedFiles struct {
	at    time.Time
	files []fileEntry
}

var (
	fileCacheMu sync.Mutex
	fileCache   = map[string]cachedFiles{}
)

var skipMentionDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	".artifacts":   true,
	"target":       true,
	"dist":         true,
	"build":        true,
	"vendor":       true,
	".venv":        true,
	"__pycache__":  true,
	".next":        true,
	".cache":       true,
}

func workspaceFiles(cwd string) []fileEntry {
	if cwd == "" {
		return nil
	}
	fileCacheMu.Lock()
	if c, ok := fileCache[cwd]; ok && time.Since(c.at) < 10*time.Second {
		fileCacheMu.Unlock()
		return c.files
	}
	fileCacheMu.Unlock()

	const maxFiles = 4000
	var out []fileEntry
	_ = filepath.WalkDir(cwd, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == cwd {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if skipMentionDirs[name] || (strings.HasPrefix(name, ".") && name != ".github" && name != ".claude" && name != ".agents") {
				return filepath.SkipDir
			}
		}
		rel, err := filepath.Rel(cwd, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if strings.Count(rel, "/") > 8 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		if dir == "." {
			dir = ""
		}
		out = append(out, fileEntry{
			rel:   rel,
			base:  name,
			dir:   dir,
			isDir: d.IsDir(),
		})
		if len(out) >= maxFiles {
			return filepath.SkipAll
		}
		return nil
	})

	fileCacheMu.Lock()
	fileCache[cwd] = cachedFiles{at: time.Now(), files: out}
	fileCacheMu.Unlock()
	return out
}

func filterMentionFiles(cwd, query string) []completionItem {
	files := workspaceFiles(cwd)
	if len(files) == 0 {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(query))
	type scored struct {
		item  completionItem
		score int
	}
	var matches []scored
	for _, f := range files {
		baseL := strings.ToLower(f.base)
		relL := strings.ToLower(f.rel)
		score := 0
		switch {
		case q == "":
			if f.dir == "" {
				score = 2
			} else {
				score = 1
			}
		case strings.HasPrefix(baseL, q):
			score = 4
		case strings.Contains(baseL, q):
			score = 3
		case strings.HasPrefix(relL, q):
			score = 2
		case strings.Contains(relL, q):
			score = 1
		default:
			continue
		}
		if !f.isDir {
			score++ // slightly prefer files over directories on ties
		}
		insert := "@" + f.rel + " "
		if f.isDir {
			insert = "@" + f.rel + "/"
		}
		matches = append(matches, scored{
			item: completionItem{
				kind:   completeMention,
				insert: insert,
				label:  f.base,
				detail: f.dir,
				isDir:  f.isDir,
			},
			score: score,
		})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return len(matches[i].item.insert) < len(matches[j].item.insert)
	})
	if len(matches) > maxMentionCompletionItems {
		matches = matches[:maxMentionCompletionItems]
	}
	out := make([]completionItem, len(matches))
	for i, m := range matches {
		out[i] = m.item
	}
	return out
}
