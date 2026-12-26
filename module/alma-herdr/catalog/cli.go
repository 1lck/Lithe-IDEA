package catalog

// Where the agents' own commands are. An app started from the desktop has
// not the shell's PATH, so the folders their installers use are looked in
// first (server-go/internal/acpsession).

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"alma-herdr/proc"
)

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func pathEnvKey() string {
	if runtime.GOOS == "windows" {
		for _, kv := range os.Environ() {
			if k, _, _ := strings.Cut(kv, "="); strings.EqualFold(k, "path") {
				return k
			}
		}
		return "Path"
	}
	return "PATH"
}

// augmentedPath is this process's PATH with the installers' folders in front.
func augmentedPath(home string) (key, value string) {
	key = pathEnvKey()
	cur := os.Getenv(key)
	parts := filepath.SplitList(cur)
	var add []string
	for _, d := range []string{
		filepath.Join(home, ".local", "bin"), filepath.Join(home, "bin"), filepath.Join(home, ".claude", "local"),
		"/usr/local/bin", "/opt/homebrew/bin", "/opt/homebrew/sbin",
		filepath.Join(home, ".bun", "bin"), filepath.Join(home, ".cargo", "bin"), filepath.Join(home, ".npm-global", "bin"),
	} {
		if !slices.Contains(parts, d) && fileExists(d) {
			add = append(add, d)
		}
	}
	if cur != "" {
		add = append(add, cur)
	}
	return key, strings.Join(add, string(os.PathListSeparator))
}

func resolveOnPath(name, pathVal string) string {
	if filepath.IsAbs(name) {
		return name
	}
	for _, dir := range filepath.SplitList(pathVal) {
		if dir == "" {
			continue
		}
		cand := filepath.Join(dir, name)
		if runtime.GOOS == "windows" {
			for _, ext := range []string{".cmd", ".exe", ".bat", ""} {
				if fi, err := os.Stat(cand + ext); err == nil && !fi.IsDir() {
					return cand + ext
				}
			}
		} else if fi, err := os.Stat(cand); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return cand
		}
	}
	return ""
}

// resolveAgy is the Antigravity CLI, not the IDE's shell script of the same
// name, which would open the editor.
func resolveAgy(home, pathVal string) string {
	if b := os.Getenv("AGY_BIN"); b != "" && fileExists(b) {
		return b
	}
	official := filepath.Join(home, ".local", "bin", "agy")
	names := []string{"agy"}
	if runtime.GOOS == "windows" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			local = filepath.Join(home, "AppData", "Local")
		}
		official = filepath.Join(local, "agy", "bin", "agy.exe")
		names = []string{"agy.exe", "agy"}
	}
	if fileExists(official) {
		return official
	}
	for _, dir := range filepath.SplitList(pathVal) {
		for _, n := range names {
			if f := filepath.Join(dir, n); dir != "" && fileExists(f) && !isScript(f) {
				return f
			}
		}
	}
	return ""
}

// Command runs the program name as a terminal would: found in the installers'
// folders too, and without a console window. It is nil when there is none.
func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	home, _ := os.UserHomeDir()
	key, path := augmentedPath(home)
	bin := resolveOnPath(name, path)
	if bin == "" {
		return nil
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = withEnvVar(os.Environ(), key, path)
	cmd.WaitDelay = 2 * time.Second
	proc.HideWindow(cmd)
	return cmd
}

func isScript(file string) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	var head [2]byte
	n, _ := f.Read(head[:])
	return n == 2 && string(head[:]) == "#!"
}
