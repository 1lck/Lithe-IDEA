package catalog

// The commands, skills and subagents on disk, found where each CLI looks for
// them (server-go/internal/herdr/commands.go).

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxCommandEntries = 400
	maxCommandHead    = 8 * 1024
)

type namedFile struct{ name, file string }

// commandHead is head(): the first 8 KB as Buffer.toString('utf8'), "" when
// the file cannot be read.
func commandHead(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, maxCommandHead)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return ""
	}
	return decodeUTF8(buf[:n])
}

// jsLineTerminator is what JS `.` does not match.
func jsLineTerminator(r rune) bool { return r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029 }

// splitLines is s.split(/\r?\n/).
func splitLines(s string) []string {
	parts := strings.Split(s, "\n")
	for i := 0; i < len(parts)-1; i++ {
		parts[i] = strings.TrimSuffix(parts[i], "\r")
	}
	return parts
}

// frontmatter is /^---\r?\n([\s\S]*?)\r?\n---\r?\n?/: the group and the
// match's length.
func frontmatter(text string) (group string, length int, ok bool) {
	var start int
	switch {
	case strings.HasPrefix(text, "---\n"):
		start = 4
	case strings.HasPrefix(text, "---\r\n"):
		start = 5
	default:
		return "", 0, false
	}
	for i := start; i < len(text); i++ {
		var end int
		switch {
		case strings.HasPrefix(text[i:], "\r\n---"):
			end = i + 5
		case strings.HasPrefix(text[i:], "\n---"):
			end = i + 4
		default:
			continue
		}
		if strings.HasPrefix(text[end:], "\r") {
			end++
		}
		if strings.HasPrefix(text[end:], "\n") {
			end++
		}
		return text[start:i], end, true
	}
	return "", 0, false
}

var fieldKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*:`)

// fieldLine is /^([A-Za-z][\w-]*):\s*(.*)$/ on one line.
func fieldLine(line string) (key, value string, ok bool) {
	k := fieldKey.FindString(line)
	if k == "" {
		return "", "", false
	}
	rest := strings.TrimLeftFunc(line[len(k):], isJSSpace)
	if strings.IndexFunc(rest, jsLineTerminator) >= 0 {
		return "", "", false
	}
	return k[:len(k)-1], rest, true
}

// unquote is s.trim().replace(/^(['"])(.*)\1$/, '$2').
func unquote(s string) string {
	s = trimJS(s)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// describeCommand is describeCommand in commands.ts.
func describeCommand(text string) (name, description, hint string) {
	body := text
	fields := map[string]string{}
	if group, n, found := frontmatter(text); found {
		body = text[n:]
		for _, line := range splitLines(group) {
			k, v, m := fieldLine(line)
			if m && v != "" && v[0] != '|' && v[0] != '>' {
				fields[strings.ToLower(k)] = unquote(v)
			}
		}
	}
	desc, has := fields["description"]
	if !has {
		for _, l := range splitLines(body) {
			l = trimJS(l)
			if l != "" && !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "<!--") {
				desc = l
				break
			}
		}
	}
	if r := []rune(desc); len(r) > 200 {
		desc = string(r[:200])
	}
	return fields["name"], desc, fields["argument-hint"]
}

// listCommandDir is listDir: readdirSync's entries (sorted, as libuv's
// scandir is), none when the folder cannot be read.
func listCommandDir(dir string) []os.DirEntry {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	return es
}

func entryIsDir(dir string, e os.DirEntry) bool {
	if e.IsDir() {
		return true
	}
	// A Windows junction is ModeIrregular, not ModeSymlink, since Go 1.23.
	if e.Type()&(os.ModeSymlink|os.ModeIrregular) == 0 {
		return false
	}
	st, err := os.Stat(filepath.Join(dir, e.Name()))
	return err == nil && st.IsDir()
}

// markdownCommands is markdownCommands.
func markdownCommands(dir string, nested bool, prefix string, depth int) []namedFile {
	var out []namedFile
	for _, e := range listCommandDir(dir) {
		n := e.Name()
		if !utf8.ValidString(n) || strings.HasPrefix(n, ".") {
			continue
		}
		if entryIsDir(dir, e) {
			if nested && depth < 3 {
				out = append(out, markdownCommands(filepath.Join(dir, n), nested, prefix+n+":", depth+1)...)
			}
		} else if len(n) >= 3 && strings.EqualFold(n[len(n)-3:], ".md") {
			out = append(out, namedFile{prefix + n[:len(n)-3], filepath.Join(dir, n)})
		}
	}
	return out
}

// skillDirs is skills(): a folder each, with a SKILL.md.
func skillDirs(dir string) []namedFile {
	var out []namedFile
	for _, e := range listCommandDir(dir) {
		n := e.Name()
		if !utf8.ValidString(n) || strings.HasPrefix(n, ".") || !entryIsDir(dir, e) {
			continue
		}
		f := filepath.Join(dir, n, "SKILL.md")
		if _, err := os.Stat(f); err == nil {
			out = append(out, namedFile{n, f})
		}
	}
	return out
}

// ancestorsToRepoTop is ancestorsToRepoTop in commands.ts: start and its
// parents, up to the first holding .git (all of them when none does).
func ancestorsToRepoTop(start string) []string {
	var chain []string
	dir, err := filepath.Abs(start)
	if err != nil {
		dir = filepath.Clean(start)
	}
	for {
		chain = append(chain, dir)
		if len(chain) >= 64 {
			return chain
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	for i, d := range chain {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return chain[:i+1]
		}
	}
	return chain
}

var skillOwnName = regexp.MustCompile(`^[A-Za-z0-9_:.-]+$`)

// claudePlugin is a Claude Code plugin's folder and the name its commands
// and skills are typed under.
type claudePlugin struct{ dir, name string }

var pluginName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// pathWithin is within(): dir is top or inside it.
func pathWithin(dir, top string) bool {
	a, err1 := filepath.Abs(top)
	b, err2 := filepath.Abs(dir)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(a, b)
	return err == nil && (rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)))
}

// orderedObject is a JSON object's members in the file's order, as
// Object.entries gives them.
func orderedObject(raw json.RawMessage) (keys []string, values []json.RawMessage) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, nil
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return keys, values
		}
		k, _ := t.(string)
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			return keys, values
		}
		keys, values = append(keys, k), append(values, v)
	}
	return keys, values
}

// claudePlugins is claudePlugins: the plugins installed in a Claude Code
// config folder and not switched off; one installed for a project counts
// only in that project (Discord: edc).
func claudePlugins(config, project string) []claudePlugin {
	b, err := os.ReadFile(filepath.Join(config, "plugins", "installed_plugins.json"))
	if err != nil {
		return nil
	}
	var installed struct {
		Plugins json.RawMessage `json:"plugins"`
	}
	if json.Unmarshal(b, &installed) != nil {
		return nil
	}
	var settings struct {
		EnabledPlugins map[string]any `json:"enabledPlugins"`
	}
	if sb, err := os.ReadFile(filepath.Join(config, "settings.json")); err == nil {
		_ = json.Unmarshal(sb, &settings)
	}
	type install struct {
		InstallPath any `json:"installPath"`
		ProjectPath any `json:"projectPath"`
	}
	var out []claudePlugin
	keys, values := orderedObject(installed.Plugins)
	for i, key := range keys {
		if v, ok := settings.EnabledPlugins[key]; ok && v == false {
			continue
		}
		var list []*install
		if json.Unmarshal(values[i], &list) != nil {
			var one *install
			if json.Unmarshal(values[i], &one) != nil {
				continue
			}
			list = []*install{one}
		}
		dir := ""
		for _, in := range list {
			if in == nil {
				continue
			}
			p, ok := in.InstallPath.(string)
			if !ok {
				continue
			}
			if pp, ok := in.ProjectPath.(string); ok && pp != "" && (project == "" || !pathWithin(project, pp)) {
				continue
			}
			dir = p
			break
		}
		if dir == "" {
			continue
		}
		name, _, _ := strings.Cut(key, "@")
		var manifest struct {
			Name any `json:"name"`
		}
		if mb, err := os.ReadFile(filepath.Join(dir, ".claude-plugin", "plugin.json")); err == nil && json.Unmarshal(mb, &manifest) == nil {
			if n, ok := manifest.Name.(string); ok && pluginName.MatchString(n) {
				name = n
			}
		}
		if pluginName.MatchString(name) {
			out = append(out, claudePlugin{dir, name})
		}
	}
	return out
}

// commandRoots is CommandRoots.
type commandRoots struct {
	home, cwd, claudeConfigDir, codexHome string
}

// listAgentCommands is listAgentCommands;
func listAgentCommands(agent string, roots commandRoots) []SlashCommand {
	var found []SlashCommand
	add := func(items []namedFile, source string, rename func(string) string) {
		for _, it := range items {
			if len(found) >= maxCommandEntries {
				return
			}
			name, desc, hint := describeCommand(commandHead(it.file))
			own := it.name
			if source == "skill" && name != "" && skillOwnName.MatchString(name) {
				own = name
			}
			if rename != nil {
				own = rename(own)
			}
			found = append(found, SlashCommand{Name: own, Description: desc, Hint: hint, Source: source})
		}
	}
	project := roots.cwd
	switch agent {
	case "claude":
		var configs []string
		for _, d := range []string{roots.claudeConfigDir, filepath.Join(roots.home, ".claude")} {
			if d != "" && !slices.Contains(configs, d) {
				configs = append(configs, d)
			}
		}
		if project != "" {
			add(markdownCommands(filepath.Join(project, ".claude", "commands"), true, "", 0), "command", nil)
			add(skillDirs(filepath.Join(project, ".claude", "skills")), "skill", nil)
		}
		for _, dir := range configs {
			add(markdownCommands(filepath.Join(dir, "commands"), true, "", 0), "command", nil)
			add(skillDirs(filepath.Join(dir, "skills")), "skill", nil)
		}
		for _, dir := range configs {
			for _, pl := range claudePlugins(dir, project) {
				under := func(n string) string { return pl.name + ":" + n }
				add(markdownCommands(filepath.Join(pl.dir, "commands"), true, "", 0), "command", under)
				add(skillDirs(filepath.Join(pl.dir, "skills")), "skill", under)
			}
		}
	case "codex":
		h := roots.codexHome
		if h == "" {
			h = filepath.Join(roots.home, ".codex")
		}
		add(markdownCommands(filepath.Join(h, "prompts"), false, "", 0), "prompt", func(n string) string { return "prompts:" + n })
	case "pi":
		skill := func(n string) string { return "skill:" + n }
		if project != "" {
			add(markdownCommands(filepath.Join(project, ".pi", "prompts"), false, "", 0), "prompt", nil)
			add(skillDirs(filepath.Join(project, ".pi", "skills")), "skill", skill)
		}
		add(markdownCommands(filepath.Join(roots.home, ".pi", "agent", "prompts"), false, "", 0), "prompt", nil)
		add(skillDirs(filepath.Join(roots.home, ".pi", "agent", "skills")), "skill", skill)
		// The shared .agents ones pi reads too: the project's and its
		// parents' up to the repository's top, then the user's (Discord:
		// earthchen).
		userAgents := filepath.Join(roots.home, ".agents", "skills")
		if project != "" {
			for _, dir := range ancestorsToRepoTop(project) {
				if shared := filepath.Join(dir, ".agents", "skills"); shared != userAgents {
					add(skillDirs(shared), "skill", skill)
				}
			}
		}
		add(skillDirs(userAgents), "skill", skill)
	case "omp":
		// oh-my-pi's own .omp folders, then .agents/.agent, then Claude
		// Code's; skills as skill:<name>.
		skill := func(n string) string { return "skill:" + n }
		own := func(base string) {
			add(markdownCommands(filepath.Join(base, "commands"), false, "", 0), "command", nil)
			add(markdownCommands(filepath.Join(base, "prompts"), false, "", 0), "prompt", nil)
			add(skillDirs(filepath.Join(base, "skills")), "skill", skill)
		}
		if project != "" {
			own(filepath.Join(project, ".omp"))
		}
		own(filepath.Join(roots.home, ".omp", "agent"))
		for _, dir := range []string{".agents", ".agent"} {
			if project != "" {
				own(filepath.Join(project, dir))
			}
			own(filepath.Join(roots.home, dir))
		}
		if project != "" {
			add(markdownCommands(filepath.Join(project, ".claude", "commands"), true, "", 0), "command", nil)
			add(skillDirs(filepath.Join(project, ".claude", "skills")), "skill", skill)
		}
		add(markdownCommands(filepath.Join(roots.home, ".claude", "commands"), true, "", 0), "command", nil)
		add(skillDirs(filepath.Join(roots.home, ".claude", "skills")), "skill", skill)
	case "agy":
		// Antigravity CLI: the project's customization folders from the
		// working directory up to the repository's top, then the global
		// ~/.gemini/config, then the user's .agents skills, the order agy
		// gives a name to; skills as /<name>, and the workflows it still
		// reads as commands (yetone/alma-releases#956).
		own := func(base string, workflows string) {
			add(skillDirs(filepath.Join(base, "skills")), "skill", nil)
			add(markdownCommands(filepath.Join(base, workflows), false, "", 0), "command", nil)
		}
		if project != "" {
			for _, dir := range ancestorsToRepoTop(project) {
				for _, root := range []string{".agents", "_agents", ".agent", "_agent"} {
					own(filepath.Join(dir, root), "workflows")
				}
			}
		}
		global := filepath.Join(roots.home, ".gemini", "config")
		own(global, "global_workflows")
		add(markdownCommands(filepath.Join(global, "workflows"), false, "", 0), "command", nil)
		add(skillDirs(filepath.Join(roots.home, ".agents", "skills")), "skill", nil)
	}
	seen := map[string]bool{}
	out := found[:0]
	for _, c := range found {
		if seen[c.Name] {
			continue
		}
		seen[c.Name] = true
		out = append(out, c)
	}
	return out
}

// etcCodexSkills is the machine's codex skills folder (a variable for tests).
var etcCodexSkills = "/etc/codex/skills"

// codexSkills is listCodexSkills: the "$" list of codex's TUI. The project's
// .codex and .agents skills from the folder up to the repository's top,
// then CODEX_HOME's, the user's .agents, codex's bundled .system ones and
// the machine's; the first of a name wins.
func codexSkills(roots commandRoots) []SlashCommand {
	var found []SlashCommand
	seen := map[string]bool{}
	add := func(dir string) {
		items := skillDirs(dir)
		for _, it := range items {
			if len(found) >= maxCommandEntries {
				return
			}
			name, desc, _ := describeCommand(commandHead(it.file))
			if name == "" || !skillOwnName.MatchString(name) {
				name = it.name
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			found = append(found, SlashCommand{Name: name, Description: desc, Source: "skill"})
		}
	}
	if roots.cwd != "" {
		for _, dir := range ancestorsToRepoTop(roots.cwd) {
			add(filepath.Join(dir, ".codex", "skills"))
			add(filepath.Join(dir, ".agents", "skills"))
		}
	}
	h := roots.codexHome
	if h == "" {
		h = filepath.Join(roots.home, ".codex")
	}
	add(filepath.Join(h, "skills"))
	add(filepath.Join(roots.home, ".agents", "skills"))
	add(filepath.Join(h, "skills", ".system"))
	if runtime.GOOS != "windows" {
		add(etcCodexSkills)
	}
	return found
}

// claudeBuiltinAgents is CLAUDE_BUILTIN_AGENTS: Claude Code's own
// subagents, which its "@" lists after the user's.
var claudeBuiltinAgents = []SlashCommand{
	{Name: "general-purpose", Description: "Researches complex questions, searches code and runs multi-step tasks", Source: "agent"},
	{Name: "Explore", Description: "Explores a codebase fast: finds files, searches code, answers questions about it", Source: "agent"},
	{Name: "Plan", Description: "Designs an implementation plan before any code is written", Source: "agent"},
}

// agentName is AGENT_NAME: a name Claude Code takes after "@agent-".
var agentName = regexp.MustCompile(`^[A-Za-z0-9_:.@-]+$`)

// frontmatterHas is frontmatterHas: whether the frontmatter has key, as
// Claude Code requires name and description of an agent.
func frontmatterHas(text, key string) bool {
	group, _, ok := frontmatter(text)
	if !ok {
		return false
	}
	for _, line := range splitLines(group) {
		if strings.HasPrefix(strings.ToLower(line), key+":") {
			return true
		}
	}
	return false
}

// claudeAgents is listClaudeAgents: Claude Code's subagents, the "@" list
// of its TUI, which runs the one a message names as @agent-<name> (X:
// @Michael25651150). The project's .claude/agents from the folder up to the
// repository's top (not the home folder), the user's, the plugins' as
// plugin:name, then the built-in ones; the first of a name wins.
func claudeAgents(roots commandRoots) []SlashCommand {
	var found []SlashCommand
	seen := map[string]bool{}
	add := func(dir string, under func(string) string) {
		items := markdownCommands(dir, true, "", 0)
		for _, it := range items {
			if len(found) >= maxCommandEntries {
				return
			}
			text := commandHead(it.file)
			if !frontmatterHas(text, "description") {
				continue
			}
			name, desc, _ := describeCommand(text)
			if name == "" || !agentName.MatchString(name) {
				continue
			}
			if under != nil {
				name = under(name)
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			// A description often runs on into examples after a "\n".
			desc, _, _ = strings.Cut(desc, `\n`)
			found = append(found, SlashCommand{Name: name, Description: trimJS(desc), Source: "agent"})
		}
	}
	home, err := filepath.Abs(roots.home)
	if err != nil {
		home = filepath.Clean(roots.home)
	}
	if roots.cwd != "" {
		for _, dir := range ancestorsToRepoTop(roots.cwd) {
			if dir == home {
				break
			}
			add(filepath.Join(dir, ".claude", "agents"), nil)
		}
	}
	var configs []string
	for _, d := range []string{roots.claudeConfigDir, filepath.Join(roots.home, ".claude")} {
		if d != "" && !slices.Contains(configs, d) {
			configs = append(configs, d)
		}
	}
	for _, dir := range configs {
		add(filepath.Join(dir, "agents"), nil)
	}
	for _, dir := range configs {
		for _, pl := range claudePlugins(dir, roots.cwd) {
			add(filepath.Join(pl.dir, "agents"), func(n string) string { return pl.name + ":" + n })
		}
	}
	for _, a := range claudeBuiltinAgents {
		if !seen[a.Name] {
			found = append(found, a)
		}
	}
	return found
}
