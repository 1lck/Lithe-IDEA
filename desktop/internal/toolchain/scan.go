package toolchain

import (
	"context"
	"errors"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// workspace holds the native facts one load may read. It is confined to the
// opened project root and the declared scan roots.
type workspace struct {
	root           string
	workspaceRoots []string
	lexicalRoots   []string
	home           string
	platform       string
	environment    map[string]string
	lookup         LookupFunc
	probe          ProbeFunc
	caseSensitive  bool
	// entries bounds every scan this load performs, as Core's plan declares.
	entries int
	facts   map[string]core.ToolchainFileFact
	order   []string
}

func newWorkspace(root string, options Options) (*workspace, error) {
	if options.Platform == "" {
		options.Platform = PlatformName(runtime.GOOS)
	}
	canonicalRoot := ""
	var err error
	if !options.Global {
		if root == "" || !filepath.IsAbs(root) {
			return nil, errors.New("toolchain: the workspace root must be absolute")
		}
		canonicalRoot, err = canonicalPath(root)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(canonicalRoot); err != nil || !info.IsDir() {
			return nil, errors.New("toolchain: the workspace root is not a directory")
		}
	}
	var workspaceRoots, lexicalRoots []string
	for _, root := range options.WorkspaceRoots {
		if root == "" || !filepath.IsAbs(root) {
			return nil, errors.New("toolchain: the workspace root must be absolute")
		}
		canonical, err := canonicalPath(root)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(canonical); err != nil || !info.IsDir() {
			return nil, errors.New("toolchain: the workspace root is not a directory")
		}
		workspaceRoots = append(workspaceRoots, canonical)
		lexicalRoots = append(lexicalRoots, filepath.Clean(root))
	}
	home := options.Home
	if home == "" {
		if home, err = os.UserHomeDir(); err != nil {
			return nil, err
		}
	}
	environment := options.Environment
	if environment == nil {
		environment = currentEnvironment()
	}
	lookup := options.Lookup
	if lookup == nil {
		lookup = defaultLookup
	}
	probe := options.Probe
	if probe == nil {
		probe = defaultProbe
	}
	return &workspace{
		root:           canonicalRoot,
		workspaceRoots: uniqueSorted(workspaceRoots),
		lexicalRoots:   uniqueSorted(lexicalRoots),
		home:           home,
		platform:       options.Platform,
		environment:    environment,
		lookup:         lookup,
		probe:          probe,
		caseSensitive:  options.Platform != "windows",
		entries:        4096,
		facts:          make(map[string]core.ToolchainFileFact),
	}, nil
}

func currentEnvironment() map[string]string {
	result := make(map[string]string)
	// A client started from Finder sees the login shell's variables too (loginenv).
	for _, entry := range loginenv.Environ() {
		if key, value, ok := strings.Cut(entry, "="); ok {
			result[key] = value
		}
	}
	return result
}

func defaultLookup(command string) (string, error) {
	return lookupPath(command)
}

// LookupCommand finds command on PATH and answers its canonical path, as discovery does when
// Options.Lookup is unset. A caller that also looks elsewhere wraps it.
func LookupCommand(command string) (string, error) {
	return defaultLookup(command)
}

// CanonicalPath is the path discovery reports for an executable found outside PATH: absolute,
// through every filesystem redirect, so it matches the definition's layouts the same way a PATH
// hit does.
func CanonicalPath(name string) (string, error) {
	return canonicalPath(name)
}

var lookupPath = func(command string) (string, error) {
	found, err := exec.LookPath(command)
	if err != nil {
		return "", err
	}
	return canonicalPath(found)
}

func executableMode(info os.FileInfo) bool {
	return runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0
}

// canonicalPath resolves an existing path through filesystem redirects.
func canonicalPath(name string) (string, error) {
	absolute, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	return resolveNativePath(absolute)
}

func (w *workspace) insideRoot(name string) bool {
	return w.insidePath(w.root, name)
}

func (w *workspace) insidePath(root, name string) bool {
	if root == "" {
		return false
	}
	candidate := name
	if !w.caseSensitive {
		root = strings.ToLower(root)
		candidate = strings.ToLower(candidate)
	}
	relative, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}

func (w *workspace) insideWorkspace(name string) bool {
	if w.insideRoot(name) {
		return true
	}
	for _, roots := range [][]string{w.workspaceRoots, w.lexicalRoots} {
		for _, root := range roots {
			if w.insidePath(root, name) {
				return true
			}
		}
	}
	return false
}

// observe records one native fact. Every fact is deduplicated by native identity
// so Core never sees two contradictory rows for one path.
func (w *workspace) observe(name string) core.ToolchainFileFact {
	if name == "" {
		return core.ToolchainFileFact{}
	}
	absolute, err := filepath.Abs(name)
	if err != nil {
		return core.ToolchainFileFact{}
	}
	cleaned := filepath.Clean(absolute)
	key := cleaned
	if !w.caseSensitive {
		key = strings.ToLower(key)
	}
	if fact, ok := w.facts[key]; ok {
		return fact
	}
	fact := core.ToolchainFileFact{Path: cleaned, CanonicalPath: cleaned, Kind: "missing"}
	// Only publish a file or directory fact with a resolved path. Core uses it
	// to check containment before authorizing an executable probe.
	if resolved, err := resolveNativePath(cleaned); err == nil {
		if info, err := os.Stat(resolved); err == nil {
			fact.CanonicalPath = resolved
			switch {
			case info.Mode().IsRegular():
				fact.Kind = "file"
				fact.Executable = executableMode(info)
			case info.IsDir():
				fact.Kind = "directory"
			}
		}
	}
	w.facts[key] = fact
	w.order = append(w.order, key)
	return fact
}

// observeChain observes base, every path segment from base down to target, and
// any resolved symbolic-link target so Core can verify both parent containment
// and target executable identity.
func (w *workspace) observeChain(base, target string) core.ToolchainFileFact {
	if target == "" {
		return core.ToolchainFileFact{}
	}
	observeOne := func(name string) core.ToolchainFileFact {
		fact := w.observe(name)
		if fact.Kind != "missing" && fact.CanonicalPath != "" && fact.CanonicalPath != fact.Path {
			w.observe(fact.CanonicalPath)
		}
		return fact
	}
	if base == "" {
		return observeOne(target)
	}
	cleanBase := filepath.Clean(base)
	cleanTarget := filepath.Clean(target)
	observeOne(cleanBase)
	relative, err := filepath.Rel(cleanBase, cleanTarget)
	if err != nil || relative == "." {
		return observeOne(cleanTarget)
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return observeOne(cleanTarget)
	}
	current := cleanBase
	var last core.ToolchainFileFact
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		last = observeOne(current)
	}
	return last
}

// isWorkspaceCode reports whether name or its resolved target lies inside the
// opened workspace roots. Any resolution failure fails closed as workspace code.
func (w *workspace) isWorkspaceCode(name string) bool {
	if name == "" || (w.root == "" && len(w.workspaceRoots) == 0) {
		return false
	}
	absolute, err := filepath.Abs(name)
	if err != nil {
		return true
	}
	cleaned := filepath.Clean(absolute)
	if w.insideWorkspace(cleaned) {
		return true
	}
	canonical, err := canonicalPath(cleaned)
	if err != nil {
		return true
	}
	return w.insideWorkspace(canonical)
}

// all returns the facts in a stable order, which keeps Core's input comparable
// between two loads that observed the same native state.
func (w *workspace) all() []core.ToolchainFileFact {
	keys := append([]string(nil), w.order...)
	sort.Strings(keys)
	facts := make([]core.ToolchainFileFact, 0, len(keys))
	for _, key := range keys {
		facts = append(facts, w.facts[key])
	}
	return facts
}

func platformMatches(values []string, platform string) bool {
	if len(values) == 0 {
		return true
	}
	for _, value := range values {
		if value == platform {
			return true
		}
	}
	return false
}

// expandScans runs definition-owned scans. It knows no tool name: it expands the
// declared roots and single-component globs, follows links, and drops anything
// whose canonical home is workspace code.
func (w *workspace) expandScans(tool core.ToolchainDiscoveryPlanTool) ([]string, error) {
	var homes []string
	for _, scan := range tool.Scans {
		if !platformMatches(scan.Platforms, w.platform) {
			continue
		}
		root, ok := w.scanRoot(scan.Root)
		if !ok {
			continue
		}
		for _, entry := range w.expand(root, strings.Split(scan.Pattern, "/")) {
			home, ok := applyHomeLayouts(entry, tool.HomeLayouts, w.platform)
			if !ok {
				continue
			}
			canonical, err := canonicalPath(home)
			if err != nil {
				continue
			}
			if w.insideRoot(canonical) {
				continue
			}
			if info, statErr := os.Stat(canonical); statErr != nil || !info.IsDir() {
				continue
			}
			homes = append(homes, canonical)
		}
	}
	return uniqueSorted(homes), nil
}

func (w *workspace) scanRoot(root core.ToolchainDiscoveryRoot) (string, bool) {
	switch root.Kind {
	case "home":
		if w.home == "" || !filepath.IsAbs(w.home) {
			return "", false
		}
		return filepath.Clean(w.home), true
	case "environment":
		value := w.envValue(root.Variable)
		if value == "" || !filepath.IsAbs(value) {
			return "", false
		}
		return filepath.Clean(value), true
	case "absolute":
		if !filepath.IsAbs(root.Path) {
			return "", false
		}
		return filepath.Clean(root.Path), true
	}
	return "", false
}

// envValue returns the captured value of name, folding letter case on
// case-insensitive platforms (Windows) so toolchain discovery matches os.Getenv.
func (w *workspace) envValue(name string) string {
	return envLookup(w.environment, name, w.caseSensitive)
}

func envLookup(environment map[string]string, name string, caseSensitive bool) string {
	if value, ok := environment[name]; ok {
		return value
	}
	if caseSensitive || name == "" {
		return ""
	}
	bestKey, bestValue := "", ""
	for key, value := range environment {
		if !strings.EqualFold(key, name) {
			continue
		}
		if bestKey == "" || key < bestKey {
			bestKey, bestValue = key, value
		}
	}
	return bestValue
}

// expand walks one declared pattern. Each component is either literal or a
// single-name glob; `*` never crosses a separator. Hidden entries match only a
// component that itself starts with a dot.
func (w *workspace) expand(root string, components []string) []string {
	current := []string{root}
	for _, component := range components {
		var next []string
		globbed := strings.Contains(component, "*")
		hidden := strings.HasPrefix(component, ".")
		for _, directory := range current {
			if !globbed {
				candidate := filepath.Join(directory, component)
				if _, err := os.Lstat(candidate); err == nil {
					next = append(next, candidate)
				}
				continue
			}
			entries, err := os.ReadDir(directory)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				if w.entries <= 0 {
					return next
				}
				name := entry.Name()
				if !hidden && strings.HasPrefix(name, ".") {
					continue
				}
				matched, matchErr := path.Match(component, name)
				if matchErr != nil || !matched {
					continue
				}
				w.entries--
				next = append(next, filepath.Join(directory, name))
			}
		}
		current = next
		if len(current) == 0 {
			break
		}
	}
	return current
}

// applyHomeLayouts maps one discovered entry to its tool home. An entry that
// matches no declared layout is skipped; a definition without home layouts uses
// the entry itself.
func applyHomeLayouts(entry string, layouts []core.ToolchainHomeLayout, platform string) (string, bool) {
	if len(layouts) == 0 {
		return entry, true
	}
	base := filepath.Base(entry)
	for _, layout := range layouts {
		if !platformMatches(layout.Platforms, platform) {
			continue
		}
		matched, err := path.Match(layout.Match, base)
		if err != nil || !matched {
			continue
		}
		if layout.Home == "." {
			return entry, true
		}
		return filepath.Join(entry, filepath.FromSlash(layout.Home)), true
	}
	return "", false
}

func uniqueSorted(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	sort.Strings(values)
	result := values[:1]
	for _, value := range values[1:] {
		if value != result[len(result)-1] {
			result = append(result, value)
		}
	}
	return result
}

// executablePath is the first declared layout path that exists under home.
func executablePath(home string, layouts []core.ToolchainExecutableLayout, platform string) string {
	for _, layout := range layouts {
		if !platformMatches(layout.Platforms, platform) {
			continue
		}
		candidate := filepath.Join(home, filepath.FromSlash(layout.Path))
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate
		}
	}
	return ""
}

// prependPath expands one declared `${home}` path template.
func prependPath(home, template string) (string, bool) {
	if template == "${home}" {
		return home, true
	}
	suffix, ok := strings.CutPrefix(template, "${home}/")
	if !ok {
		return "", false
	}
	return filepath.Join(home, filepath.FromSlash(suffix)), true
}

// probeAll runs the definition's version probe for every executable Core may
// select. Probes are bounded in count, concurrency and time, and every process
// is owned by this call. Workspace executables are never probed unless
// projectCodeAllowed is true.
func (w *workspace) probeAll(ctx context.Context, definition core.ToolchainToolDefinition, executables []string, projectCodeAllowed bool, managedHomes ...string) []core.ToolchainProbe {
	// Core returns native absolute paths with portable separators. Pins and
	// filesystem discovery can name the same Windows file with backslashes or
	// different case. Probe each native identity once; Core rejects duplicates.
	seen := make(map[string]bool, len(executables))
	paths := make([]string, 0, len(executables))
	for _, executable := range uniqueSorted(executables) {
		cleaned := filepath.Clean(executable)
		if !projectCodeAllowed && w.isWorkspaceCode(cleaned) {
			continue
		}
		key := cleaned
		if !w.caseSensitive {
			key = strings.ToLower(key)
		}
		if !seen[key] {
			seen[key] = true
			paths = append(paths, cleaned)
		}
	}
	executables = paths
	const maxProbes = 64
	if len(executables) > maxProbes {
		executables = executables[:maxProbes]
	}
	if len(executables) == 0 || len(definition.Version.Arguments) == 0 {
		return nil
	}
	probes := make([]core.ToolchainProbe, len(executables))
	workers := min(maxConcurrentProbes, len(executables))
	jobs := make(chan int)
	done := make(chan struct{})
	for i := 0; i < workers; i++ {
		go func() {
			for index := range jobs {
				output, code, err := w.probeVersion(ctx, executables[index], definition.Version.Arguments, managedHomes)
				if err != nil {
					code = -1
					output = ""
				}
				probes[index] = core.ToolchainProbe{Executable: executables[index], Output: output, ExitCode: code}
			}
			done <- struct{}{}
		}()
	}
	for index := range executables {
		if ctx.Err() != nil {
			break
		}
		jobs <- index
	}
	close(jobs)
	for i := 0; i < workers; i++ {
		<-done
	}
	// A cancelled load must not publish a partial probe set.
	if ctx.Err() != nil {
		return nil
	}
	filtered := probes[:0]
	for _, probe := range probes {
		if probe.Executable != "" {
			filtered = append(filtered, probe)
		}
	}
	return filtered
}
