package localshell

import "strings"

var defaultTerminalEnvironment = []string{"TERM=xterm-256color", "COLORTERM=truecolor"}

// applyTerminalEnvironment sets the default terminal variables, removes any
// names listed in unset (including defaults), and then applies overrides so an
// explicit Env entry always wins over both defaults and Unset. When
// caseInsensitive is true (Windows), variable names are compared with EqualFold
// and existing entries with the same name are replaced to avoid twins.
func applyTerminalEnvironment(base, unset, overrides []string, caseInsensitive bool) []string {
	sameName := func(a, b string) bool {
		if caseInsensitive {
			return strings.EqualFold(a, b)
		}
		return a == b
	}
	withoutName := func(env []string, target string) []string {
		kept := env[:0]
		for _, entry := range env {
			key, _, _ := strings.Cut(entry, "=")
			if !sameName(key, target) {
				kept = append(kept, entry)
			}
		}
		return kept
	}
	setEntry := func(env []string, entry string) []string {
		key, _, _ := strings.Cut(entry, "=")
		return append(withoutName(env, key), entry)
	}
	env := append([]string(nil), base...)
	for _, entry := range defaultTerminalEnvironment {
		env = setEntry(env, entry)
	}
	for _, name := range unset {
		env = withoutName(env, name)
	}
	for _, entry := range overrides {
		env = setEntry(env, entry)
	}
	return env
}
