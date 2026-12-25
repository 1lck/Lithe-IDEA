package ui

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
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
	completeDollar // Codex $skill mentions
)

type completionTrigger struct {
	kind  completionKind
	start int    // byte index of '/', '@' or '$' in draft
	query string // text after trigger char
	key   string // stable identity for Esc dismissal
}

type completionItem struct {
	kind   completionKind
	insert string // full token to substitute (e.g. "/compact " or "@ui/chat.go ")
	label  string // display title (e.g. "/compact" or "chat.go")
	args   string // optional argument hint (e.g. "<[model]>")
	detail string // second-line description or relative directory
	isDir  bool
	isRole bool // subagent / skill badge in @ or $ popups
}

const (
	maxAlmaCommandItems       = 400 // matches Alma Herdr's 400-item catalog cap
	maxMentionCompletionItems = 60
	frontmatterReadBytes      = 8 * 1024
)

var (
	reSkillName  = regexp.MustCompile(`^[\w:.-]+$`)
	rePluginName = regexp.MustCompile(`^[\w.-]+$`)
	reAgentName  = regexp.MustCompile(`^[\w:.@-]+$`)
	reFMKeyVal   = regexp.MustCompile(`^([A-Za-z][\w-]*):\s*(.*)$`)
)

// detectCompletion checks whether the end of draft is an active '/' command
// (at the start of the message), '@' file/agent mention, or '$' skill mention.
func detectCompletion(draft string, agent core.AgentKind) completionTrigger {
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
	if agent == core.AgentCodex {
		if dl := strings.LastIndexByte(draft, '$'); dl >= 0 {
			if dl == 0 || draft[dl-1] == ' ' || draft[dl-1] == '\t' || draft[dl-1] == '\n' {
				rest := draft[dl+1:]
				if !strings.ContainsAny(rest, " \t\r\n") {
					return completionTrigger{
						kind:  completeDollar,
						start: dl,
						query: rest,
						key:   "$" + rest,
					}
				}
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
	trig := detectCompletion(ps.draft, sess.Agent)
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

	cwd := a.sessionCwd(sess)
	var items []completionItem
	switch trig.kind {
	case completeSlash:
		items = filterSlashCommands(sess.Agent, cwd, trig.query)
	case completeDollar:
		items = filterCodexSkills(cwd, trig.query)
	case completeMention:
		items = filterMentions(sess.Agent, cwd, trig.query)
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
	switch trig.kind {
	case completeMention:
		header = "Files & Mentions"
	case completeDollar:
		header = "Skills"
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
							switch {
							case it.kind == completeDollar || it.isRole:
								ic = iconSparkles
							case it.kind == completeMention && it.isDir:
								ic = iconFolder
							case it.kind == completeMention:
								ic = iconFileText
							}
							ui.Icon(ic).Size(13, 13).Color(p.MutedForeground.WithAlpha(0.85)).Shrink(0)
							ui.Column().Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
									lblCol := cmdAccent
									if it.kind == completeMention && !it.isRole {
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

// --- Alma-parity command, skill, plugin & subagent discovery ---

type slashCmd struct {
	name   string
	args   string
	detail string
	source string
}

type discoveryEnv struct {
	home            string
	cwd             string
	claudeConfigDir string
	codexHome       string
}

func currentDiscoveryEnv(cwd string) discoveryEnv {
	home, _ := os.UserHomeDir()
	return discoveryEnv{
		home:            home,
		cwd:             cwd,
		claudeConfigDir: os.Getenv("CLAUDE_CONFIG_DIR"),
		codexHome:       os.Getenv("CODEX_HOME"),
	}
}

type docMeta struct {
	name        string
	description string
	hint        string
	hasDescKey  bool
}

// parseDocMeta mirrors Alma's E_e frontmatter parser (8 KiB read, YAML
// frontmatter name/description/argument-hint, body fallback, 200-char cap).
func parseDocMeta(path string) docMeta {
	f, err := os.Open(path)
	if err != nil {
		return docMeta{}
	}
	defer f.Close()
	buf := make([]byte, frontmatterReadBytes)
	n, _ := f.Read(buf)
	if n <= 0 {
		return docMeta{}
	}
	raw := string(buf[:n])
	body := raw
	kv := map[string]string{}
	hasDesc := false

	if strings.HasPrefix(raw, "---\n") || strings.HasPrefix(raw, "---\r\n") {
		rest := raw[4:]
		if strings.HasPrefix(raw, "---\r\n") {
			rest = raw[5:]
		}
		if end := strings.Index(rest, "\n---"); end >= 0 {
			fm := rest[:end]
			afterEnd := rest[end+4:]
			if strings.HasPrefix(afterEnd, "\r\n") {
				body = afterEnd[2:]
			} else if strings.HasPrefix(afterEnd, "\n") {
				body = afterEnd[1:]
			} else {
				body = afterEnd
			}
			for _, line := range strings.Split(fm, "\n") {
				line = strings.TrimRight(line, "\r")
				if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "description:") {
					hasDesc = true
				}
				m := reFMKeyVal.FindStringSubmatch(line)
				if m == nil {
					continue
				}
				val := strings.TrimSpace(m[2])
				if val != "" && !strings.HasPrefix(val, "|") && !strings.HasPrefix(val, ">") {
					kv[strings.ToLower(m[1])] = unquoteYAML(val)
				}
			}
		}
	}

	desc := kv["description"]
	if desc == "" {
		for _, line := range strings.Split(body, "\n") {
			t := strings.TrimSpace(line)
			if t != "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "<!--") {
				desc = t
				break
			}
		}
	}
	if runes := []rune(desc); len(runes) > 200 {
		desc = string(runes[:200])
	}
	return docMeta{
		name:        kv["name"],
		description: desc,
		hint:        kv["argument-hint"],
		hasDescKey:  hasDesc,
	}
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

type mdEntry struct {
	name string
	file string
}

func isDirFollowSymlink(parent string, d fs.DirEntry) bool {
	if d.IsDir() {
		return true
	}
	if d.Type()&os.ModeSymlink == 0 {
		return false
	}
	info, err := os.Stat(filepath.Join(parent, d.Name()))
	return err == nil && info.IsDir()
}

// scanMarkdownDir mirrors Alma's vk(): skips dotfiles, recurses up to depth 3
// with ':' separators when recursive is true, and collects .md files.
func scanMarkdownDir(dir string, recursive bool, prefix string, depth int) []mdEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []mdEntry
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if isDirFollowSymlink(dir, e) {
			if recursive && depth < 3 {
				out = append(out, scanMarkdownDir(filepath.Join(dir, name), true, prefix+name+":", depth+1)...)
			}
			continue
		}
		if strings.HasSuffix(strings.ToLower(name), ".md") {
			base := name[:len(name)-3]
			out = append(out, mdEntry{
				name: prefix + base,
				file: filepath.Join(dir, name),
			})
		}
	}
	return out
}

// scanSkillDir mirrors Alma's _2(): skips dotfiles, follows symlinks to
// directories, and returns entries containing SKILL.md.
func scanSkillDir(dir string) []mdEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []mdEntry
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !isDirFollowSymlink(dir, e) {
			continue
		}
		skillFile := filepath.Join(dir, name, "SKILL.md")
		if _, err := os.Stat(skillFile); err == nil {
			out = append(out, mdEntry{name: name, file: skillFile})
		}
	}
	return out
}

// ancestorDirs mirrors Alma's wan(): walks from cwd up to filesystem root.
func ancestorDirs(cwd string) []string {
	if cwd == "" {
		return nil
	}
	cur, err := filepath.Abs(cwd)
	if err != nil {
		cur = filepath.Clean(cwd)
	}
	var out []string
	for {
		out = append(out, cur)
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return out
}

func isUnderDir(child, parent string) bool {
	c, err1 := filepath.Abs(child)
	p, err2 := filepath.Abs(parent)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(p, c)
	if err != nil {
		return false
	}
	return rel == "" || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))
}

type claudePlugin struct {
	dir  string
	name string
}

// discoverClaudePlugins mirrors Alma's rtt(): reads installed_plugins.json and
// settings.json (enabledPlugins), filters by projectPath, and resolves plugin names.
func discoverClaudePlugins(claudeDir, cwd string) []claudePlugin {
	data, err := os.ReadFile(filepath.Join(claudeDir, "plugins", "installed_plugins.json"))
	if err != nil {
		return nil
	}
	var installed struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if err := json.Unmarshal(data, &installed); err != nil || len(installed.Plugins) == 0 {
		return nil
	}

	enabled := map[string]bool{}
	if sData, err := os.ReadFile(filepath.Join(claudeDir, "settings.json")); err == nil {
		var settings struct {
			EnabledPlugins map[string]bool `json:"enabledPlugins"`
		}
		if json.Unmarshal(sData, &settings) == nil && settings.EnabledPlugins != nil {
			enabled = settings.EnabledPlugins
		}
	}

	type installRec struct {
		InstallPath string `json:"installPath"`
		ProjectPath string `json:"projectPath"`
	}

	var out []claudePlugin
	for key, raw := range installed.Plugins {
		if en, ok := enabled[key]; ok && !en {
			continue
		}
		var recs []installRec
		if err := json.Unmarshal(raw, &recs); err != nil {
			var single installRec
			if err := json.Unmarshal(raw, &single); err == nil {
				recs = []installRec{single}
			}
		}
		var picked *installRec
		for i := range recs {
			r := &recs[i]
			if r.InstallPath == "" {
				continue
			}
			if r.ProjectPath == "" || (cwd != "" && isUnderDir(cwd, r.ProjectPath)) {
				picked = r
				break
			}
		}
		if picked == nil {
			continue
		}
		name := strings.SplitN(key, "@", 2)[0]
		if pData, err := os.ReadFile(filepath.Join(picked.InstallPath, ".claude-plugin", "plugin.json")); err == nil {
			var pj struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(pData, &pj) == nil && rePluginName.MatchString(pj.Name) {
				name = pj.Name
			}
		}
		if rePluginName.MatchString(name) {
			out = append(out, claudePlugin{dir: picked.InstallPath, name: name})
		}
	}
	return out
}

func uniqueDirs(dirs ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		c := filepath.Clean(d)
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// discoverSlashCommands mirrors Alma's Ihi() per-agent discovery rules,
// scanning commands, prompts, skills (with symlinks & ancestor dirs), and
// installed Claude plugins up to 400 entries.
func discoverSlashCommands(agent core.AgentKind, env discoveryEnv) []slashCmd {
	var out []slashCmd
	addEntries := func(entries []mdEntry, source string, transform func(string) string) {
		for _, e := range entries {
			if len(out) >= maxAlmaCommandItems {
				return
			}
			meta := parseDocMeta(e.file)
			name := e.name
			if source == "skill" && meta.name != "" && reSkillName.MatchString(meta.name) {
				name = meta.name
			}
			if transform != nil {
				name = transform(name)
			}
			out = append(out, slashCmd{
				name:   name,
				args:   meta.hint,
				detail: meta.description,
				source: source,
			})
		}
	}

	switch agent {
	case core.AgentClaude:
		claudeDirs := uniqueDirs(env.claudeConfigDir, filepath.Join(env.home, ".claude"))
		if env.cwd != "" {
			addEntries(scanMarkdownDir(filepath.Join(env.cwd, ".claude", "commands"), true, "", 0), "command", nil)
			addEntries(scanSkillDir(filepath.Join(env.cwd, ".claude", "skills")), "skill", nil)
		}
		for _, dir := range claudeDirs {
			addEntries(scanMarkdownDir(filepath.Join(dir, "commands"), true, "", 0), "command", nil)
			addEntries(scanSkillDir(filepath.Join(dir, "skills")), "skill", nil)
		}
		for _, dir := range claudeDirs {
			for _, pl := range discoverClaudePlugins(dir, env.cwd) {
				prefix := func(n string) string { return pl.name + ":" + n }
				addEntries(scanMarkdownDir(filepath.Join(pl.dir, "commands"), true, "", 0), "command", prefix)
				addEntries(scanSkillDir(filepath.Join(pl.dir, "skills")), "skill", prefix)
			}
		}

	case core.AgentCodex:
		codexHome := env.codexHome
		if codexHome == "" && env.home != "" {
			codexHome = filepath.Join(env.home, ".codex")
		}
		if codexHome != "" {
			addEntries(scanMarkdownDir(filepath.Join(codexHome, "prompts"), false, "", 0), "prompt", func(n string) string {
				return "prompts:" + n
			})
		}

	case core.AgentPi:
		skillPrefix := func(n string) string { return "skill:" + n }
		if env.cwd != "" {
			addEntries(scanMarkdownDir(filepath.Join(env.cwd, ".pi", "prompts"), false, "", 0), "prompt", nil)
			addEntries(scanSkillDir(filepath.Join(env.cwd, ".pi", "skills")), "skill", skillPrefix)
		}
		if env.home != "" {
			addEntries(scanMarkdownDir(filepath.Join(env.home, ".pi", "agent", "prompts"), false, "", 0), "prompt", nil)
			addEntries(scanSkillDir(filepath.Join(env.home, ".pi", "agent", "skills")), "skill", skillPrefix)
		}
		homeAgents := filepath.Join(env.home, ".agents", "skills")
		if env.cwd != "" {
			for _, anc := range ancestorDirs(env.cwd) {
				dir := filepath.Join(anc, ".agents", "skills")
				if dir != homeAgents {
					addEntries(scanSkillDir(dir), "skill", skillPrefix)
				}
			}
		}
		if env.home != "" {
			addEntries(scanSkillDir(homeAgents), "skill", skillPrefix)
		}

	case core.AgentOmp:
		skillPrefix := func(n string) string { return "skill:" + n }
		scanRoot := func(root string) {
			addEntries(scanMarkdownDir(filepath.Join(root, "commands"), false, "", 0), "command", nil)
			addEntries(scanMarkdownDir(filepath.Join(root, "prompts"), false, "", 0), "prompt", nil)
			addEntries(scanSkillDir(filepath.Join(root, "skills")), "skill", skillPrefix)
		}
		if env.cwd != "" {
			scanRoot(filepath.Join(env.cwd, ".omp"))
		}
		if env.home != "" {
			scanRoot(filepath.Join(env.home, ".omp", "agent"))
		}
		for _, sub := range []string{".agents", ".agent"} {
			if env.cwd != "" {
				scanRoot(filepath.Join(env.cwd, sub))
			}
			if env.home != "" {
				scanRoot(filepath.Join(env.home, sub))
			}
		}
		if env.cwd != "" {
			addEntries(scanMarkdownDir(filepath.Join(env.cwd, ".claude", "commands"), true, "", 0), "command", nil)
			addEntries(scanSkillDir(filepath.Join(env.cwd, ".claude", "skills")), "skill", skillPrefix)
		}
		if env.home != "" {
			addEntries(scanMarkdownDir(filepath.Join(env.home, ".claude", "commands"), true, "", 0), "command", nil)
			addEntries(scanSkillDir(filepath.Join(env.home, ".claude", "skills")), "skill", skillPrefix)
		}

	default: // Antigravity
		if env.cwd != "" {
			addEntries(scanSkillDir(filepath.Join(env.cwd, ".agents", "skills")), "skill", nil)
		}
		if env.home != "" {
			addEntries(scanMarkdownDir(filepath.Join(env.home, ".gemini", "config", "commands"), true, "", 0), "command", nil)
			addEntries(scanSkillDir(filepath.Join(env.home, ".gemini", "config", "skills")), "skill", nil)
			addEntries(scanSkillDir(filepath.Join(env.home, ".gemini", "antigravity-cli", "builtin", "skills")), "skill", nil)
			addEntries(scanSkillDir(filepath.Join(env.home, ".agents", "skills")), "skill", nil)
		}
	}

	seen := map[string]bool{}
	dedup := out[:0]
	for _, c := range out {
		if !seen[c.name] {
			seen[c.name] = true
			dedup = append(dedup, c)
		}
	}
	return dedup
}

// discoverCodexSkills mirrors Alma's Thi() for Codex $skill mentions.
func discoverCodexSkills(env discoveryEnv) []slashCmd {
	var out []slashCmd
	seen := map[string]bool{}
	add := func(dir string) {
		for _, e := range scanSkillDir(dir) {
			if len(out) >= maxAlmaCommandItems {
				return
			}
			meta := parseDocMeta(e.file)
			name := e.name
			if meta.name != "" && reSkillName.MatchString(meta.name) {
				name = meta.name
			}
			if !seen[name] {
				seen[name] = true
				out = append(out, slashCmd{name: name, detail: meta.description, source: "skill"})
			}
		}
	}
	if env.cwd != "" {
		for _, anc := range ancestorDirs(env.cwd) {
			add(filepath.Join(anc, ".codex", "skills"))
			add(filepath.Join(anc, ".agents", "skills"))
		}
	}
	codexHome := env.codexHome
	if codexHome == "" && env.home != "" {
		codexHome = filepath.Join(env.home, ".codex")
	}
	if codexHome != "" {
		add(filepath.Join(codexHome, "skills"))
	}
	if env.home != "" {
		add(filepath.Join(env.home, ".agents", "skills"))
	}
	if codexHome != "" {
		add(filepath.Join(codexHome, "skills", ".system"))
	}
	if runtime.GOOS != "windows" {
		add("/etc/codex/skills")
	}
	return out
}

// discoverClaudeAgents mirrors Alma's Chi() for Claude @subagent mentions.
func discoverClaudeAgents(env discoveryEnv) []slashCmd {
	var out []slashCmd
	seen := map[string]bool{}
	add := func(dir string, prefix func(string) string) {
		for _, e := range scanMarkdownDir(dir, true, "", 0) {
			if len(out) >= maxAlmaCommandItems {
				return
			}
			meta := parseDocMeta(e.file)
			if !meta.hasDescKey || meta.name == "" || !reAgentName.MatchString(meta.name) {
				continue
			}
			name := meta.name
			if prefix != nil {
				name = prefix(name)
			}
			if !seen[name] {
				seen[name] = true
				desc := strings.TrimSpace(strings.SplitN(meta.description, "\n", 2)[0])
				out = append(out, slashCmd{name: name, detail: desc, source: "agent"})
			}
		}
	}

	homeAbs, _ := filepath.Abs(env.home)
	if env.cwd != "" {
		for _, anc := range ancestorDirs(env.cwd) {
			if anc == homeAbs {
				break
			}
			add(filepath.Join(anc, ".claude", "agents"), nil)
		}
	}
	claudeDirs := uniqueDirs(env.claudeConfigDir, filepath.Join(env.home, ".claude"))
	for _, dir := range claudeDirs {
		add(filepath.Join(dir, "agents"), nil)
	}
	for _, dir := range claudeDirs {
		for _, pl := range discoverClaudePlugins(dir, env.cwd) {
			add(filepath.Join(pl.dir, "agents"), func(n string) string { return pl.name + ":" + n })
		}
	}
	// Built-in Claude subagents from Alma's S5a
	builtins := []slashCmd{
		{name: "general-purpose", detail: "Researches complex questions, searches code and runs multi-step tasks", source: "agent"},
		{name: "Explore", detail: "Explores a codebase fast: finds files, searches code, answers questions about it", source: "agent"},
		{name: "Plan", detail: "Designs an implementation plan before any code is written", source: "agent"},
	}
	for _, b := range builtins {
		if !seen[b.name] {
			seen[b.name] = true
			out = append(out, b)
		}
	}
	return out
}

func builtinSlashCommands(agent core.AgentKind) []slashCmd {
	switch agent {
	case core.AgentClaude:
		return []slashCmd{
			{name: "model", args: "<[model]>", detail: "Switch model for this session"},
			{name: "clear", detail: "Clear the conversation context in place"},
			{name: "compact", args: "<[instructions]>", detail: "Manually compact the session context"},
			{name: "resume", args: "<[session]>", detail: "Resume a previous conversation"},
			{name: "rename", args: "<name>", detail: "Rename the current session"},
			{name: "plan", detail: "Toggle plan mode"},
			{name: "review", args: "<[target]>", detail: "Review code changes"},
			{name: "security-review", detail: "Run a security review of pending changes"},
			{name: "pr-comments", detail: "View pull request comments"},
			{name: "status", detail: "Show session, account, and model status"},
			{name: "context", detail: "Inspect current context window usage"},
			{name: "cost", detail: "Show token usage and estimated cost"},
			{name: "usage", detail: "Show plan usage limits"},
			{name: "stats", detail: "Show usage statistics"},
			{name: "copy", detail: "Copy the last response to clipboard"},
			{name: "export", args: "<[file]>", detail: "Export conversation to a file"},
			{name: "rewind", detail: "Rewind conversation and/or code changes"},
			{name: "add-dir", args: "<path>", detail: "Add a working directory to this session"},
			{name: "init", detail: "Initialize CLAUDE.md project guide"},
			{name: "memory", detail: "Edit Claude memory files"},
			{name: "agents", detail: "Manage custom subagents"},
			{name: "skills", detail: "List available skills"},
			{name: "mcp", detail: "Manage MCP servers and tools"},
			{name: "hooks", detail: "Manage hook configurations"},
			{name: "permissions", detail: "View or update tool permissions"},
			{name: "sandbox", detail: "Configure sandbox mode"},
			{name: "config", detail: "Open Claude Code settings"},
			{name: "output-style", args: "<[style]>", detail: "Set output style"},
			{name: "statusline", detail: "Configure status line display"},
			{name: "ide", detail: "Manage IDE integrations"},
			{name: "plugin", detail: "Manage Claude Code plugins"},
			{name: "tasks", detail: "List and manage background tasks"},
			{name: "todos", detail: "List current todo items"},
			{name: "vim", detail: "Toggle Vim editing mode"},
			{name: "doctor", detail: "Check Claude Code installation health"},
			{name: "release-notes", detail: "View Claude Code release notes"},
			{name: "login", detail: "Switch or sign in to Anthropic account"},
			{name: "logout", detail: "Sign out of Anthropic account"},
			{name: "help", detail: "Show available commands"},
			{name: "exit", detail: "Exit the session"},
		}
	case core.AgentCodex:
		return []slashCmd{
			{name: "model", args: "<[model]>", detail: "Switch model and reasoning effort"},
			{name: "new", detail: "Start a new session"},
			{name: "clear", detail: "Clear the conversation context in place"},
			{name: "compact", args: "<[instructions]>", detail: "Manually compact the session context"},
			{name: "resume", args: "<[session]>", detail: "Resume a previous conversation"},
			{name: "rename", args: "<name>", detail: "Rename the current session"},
			{name: "diff", detail: "Show git diff of workspace changes"},
			{name: "review", args: "<[target]>", detail: "Review current changes"},
			{name: "plan", detail: "Switch to plan mode"},
			{name: "approvals", detail: "Change command approval policy"},
			{name: "permissions", detail: "Inspect or update permissions"},
			{name: "sandbox", detail: "Inspect sandbox settings"},
			{name: "mention", args: "<[path]>", detail: "Attach a workspace file"},
			{name: "skills", detail: "List available skills"},
			{name: "mcp", detail: "Inspect configured MCP servers"},
			{name: "status", detail: "Show session and rate-limit status"},
			{name: "ps", detail: "List running background processes"},
			{name: "undo", detail: "Undo the last turn's file edits"},
			{name: "init", detail: "Create AGENTS.md in this repository"},
			{name: "personality", detail: "Configure assistant response style"},
			{name: "experimental", detail: "Toggle experimental features"},
			{name: "feedback", detail: "Send feedback to the Codex team"},
			{name: "logout", detail: "Sign out of Codex"},
			{name: "help", detail: "Show available commands"},
			{name: "quit", detail: "Exit Codex"},
		}
	case core.AgentOmp:
		return []slashCmd{
			{name: "model", detail: "Switch model for this session"},
			{name: "switch", args: "<[model]>", detail: "Switch model for this session only"},
			{name: "new", detail: "Start a new session"},
			{name: "clear", detail: "Clear the conversation context in place"},
			{name: "compact", args: "<[instructions]>", detail: "Manually compact the session context"},
			{name: "handoff", args: "<[focus instructions]>", detail: "Hand off context to a fresh session"},
			{name: "plan", detail: "Toggle plan mode"},
			{name: "review", args: "<[target]>", detail: "Review code changes"},
			{name: "diff", detail: "Show workspace diff"},
			{name: "status", detail: "Show session status"},
			{name: "context", detail: "Inspect context usage"},
			{name: "cost", detail: "Show session token usage and cost"},
			{name: "resume", args: "<[session]>", detail: "Resume a previous session"},
			{name: "sessions", detail: "Browse recent sessions"},
			{name: "tree", detail: "Navigate session branch tree"},
			{name: "fork", detail: "Fork conversation from current point"},
			{name: "copy", detail: "Copy last assistant message"},
			{name: "export", args: "<[file]>", detail: "Export session transcript"},
			{name: "reload", detail: "Reload skills, prompts, and extensions"},
			{name: "skills", detail: "List loaded skills"},
			{name: "tools", detail: "Toggle active tools"},
			{name: "mcp", detail: "Manage MCP servers"},
			{name: "settings", detail: "Open omp settings"},
			{name: "theme", args: "<[name]>", detail: "Switch terminal theme"},
			{name: "hotkeys", detail: "Show keyboard shortcuts"},
			{name: "login", detail: "Log in to model provider"},
			{name: "logout", detail: "Log out of model provider"},
			{name: "help", detail: "Show available commands"},
			{name: "quit", detail: "Exit omp"},
		}
	case core.AgentPi:
		return []slashCmd{
			{name: "model", args: "<[model]>", detail: "Switch model for this session"},
			{name: "new", detail: "Start a new session"},
			{name: "clear", detail: "Clear the conversation context in place"},
			{name: "compact", args: "<[instructions]>", detail: "Manually compact the session context"},
			{name: "resume", args: "<[session]>", detail: "Resume a previous session"},
			{name: "sessions", detail: "Browse recent sessions"},
			{name: "tree", detail: "Navigate session tree"},
			{name: "fork", detail: "Fork conversation"},
			{name: "copy", detail: "Copy last assistant message"},
			{name: "export", args: "<[file]>", detail: "Export session transcript"},
			{name: "reload", detail: "Reload skills and extensions"},
			{name: "skills", detail: "List loaded skills"},
			{name: "settings", detail: "Open pi settings"},
			{name: "theme", args: "<[name]>", detail: "Switch theme"},
			{name: "hotkeys", detail: "Show keyboard shortcuts"},
			{name: "login", detail: "Log in to provider"},
			{name: "logout", detail: "Log out of provider"},
			{name: "help", detail: "Show available commands"},
			{name: "quit", detail: "Exit pi"},
		}
	default: // Antigravity
		return []slashCmd{
			{name: "model", args: "<[model]>", detail: "Switch model for this session"},
			{name: "compact", detail: "Compact conversation context"},
			{name: "clear", detail: "Clear the conversation context in place"},
			{name: "new", detail: "Start a new session"},
			{name: "plan", detail: "Enter structured planning mode"},
			{name: "grill-me", detail: "Align on design decisions via interview"},
			{name: "goal", detail: "Run a thorough goal-driven session"},
			{name: "boost", detail: "Deep thinking and multi-angle verification"},
			{name: "teamwork", detail: "Coordinate a team of autonomous agents"},
			{name: "swarm", detail: "Launch parallel swarm workers"},
			{name: "schedule", detail: "Set a timer or recurring schedule"},
			{name: "browser", detail: "Automate web browsing tasks"},
			{name: "learn", detail: "Persist lessons into agent rules/skills"},
			{name: "review", args: "<[target]>", detail: "Review code changes"},
			{name: "status", detail: "Show session status"},
			{name: "skills", detail: "List available skills"},
			{name: "mcp", detail: "Inspect MCP servers"},
			{name: "help", detail: "Show available commands"},
		}
	}
}

type slashCacheKey struct {
	agent core.AgentKind
	cwd   string
	kind  string
}

type cachedSlash struct {
	at   time.Time
	cmds []slashCmd
}

var (
	slashCacheMu sync.Mutex
	slashCache   = map[slashCacheKey]cachedSlash{}
)

func cachedDiscover(agent core.AgentKind, cwd, kind string, load func(discoveryEnv) []slashCmd) []slashCmd {
	key := slashCacheKey{agent: agent, cwd: cwd, kind: kind}
	slashCacheMu.Lock()
	if c, ok := slashCache[key]; ok && time.Since(c.at) < 15*time.Second {
		slashCacheMu.Unlock()
		return c.cmds
	}
	slashCacheMu.Unlock()

	cmds := load(currentDiscoveryEnv(cwd))
	slashCacheMu.Lock()
	slashCache[key] = cachedSlash{at: time.Now(), cmds: cmds}
	slashCacheMu.Unlock()
	return cmds
}

func filterSlashCommands(agent core.AgentKind, cwd, query string) []completionItem {
	q := strings.ToLower(strings.TrimSpace(query))
	all := make([]slashCmd, 0, 80)
	seen := map[string]bool{}
	for _, c := range builtinSlashCommands(agent) {
		seen[c.name] = true
		all = append(all, c)
	}
	discovered := cachedDiscover(agent, cwd, "slash", func(env discoveryEnv) []slashCmd {
		return discoverSlashCommands(agent, env)
	})
	for _, c := range discovered {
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
	if len(matches) > maxAlmaCommandItems {
		matches = matches[:maxAlmaCommandItems]
	}
	out := make([]completionItem, len(matches))
	for i, m := range matches {
		out[i] = m.item
	}
	return out
}

func filterCodexSkills(cwd, query string) []completionItem {
	q := strings.ToLower(strings.TrimSpace(query))
	skills := cachedDiscover(core.AgentCodex, cwd, "codex-skills", discoverCodexSkills)
	type scored struct {
		item  completionItem
		score int
	}
	var matches []scored
	for _, s := range skills {
		nameL := strings.ToLower(s.name)
		detailL := strings.ToLower(s.detail)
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
				kind:   completeDollar,
				insert: "$" + s.name + " ",
				label:  "$" + s.name,
				detail: s.detail,
				isRole: true,
			},
			score: score,
		})
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score > matches[j].score })
	if len(matches) > maxAlmaCommandItems {
		matches = matches[:maxAlmaCommandItems]
	}
	out := make([]completionItem, len(matches))
	for i, m := range matches {
		out[i] = m.item
	}
	return out
}

func filterMentions(agent core.AgentKind, cwd, query string) []completionItem {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []completionItem

	// Include Claude @subagent mentions (Alma's Chi) before workspace files.
	if agent == core.AgentClaude {
		agents := cachedDiscover(agent, cwd, "claude-agents", discoverClaudeAgents)
		for _, ag := range agents {
			nameL := strings.ToLower(ag.name)
			detailL := strings.ToLower(ag.detail)
			if q != "" && !strings.Contains(nameL, q) && !strings.Contains(detailL, q) {
				continue
			}
			out = append(out, completionItem{
				kind:   completeMention,
				insert: "@" + ag.name + " ",
				label:  "@" + ag.name,
				detail: ag.detail,
				isRole: true,
			})
		}
	}

	files := filterMentionFiles(cwd, query)
	out = append(out, files...)
	if len(out) > maxMentionCompletionItems {
		out = out[:maxMentionCompletionItems]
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
