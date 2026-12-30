//go:build !windows

package localshell

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
)

func TestDefaultLoginShellByOS(t *testing.T) {
	if !defaultLoginShellForOS("darwin") {
		t.Fatal("macOS interactive terminals must default to a login shell")
	}
	if defaultLoginShellForOS("linux") {
		t.Fatal("Linux interactive terminals must default to a non-login interactive shell")
	}
	if defaultLoginShellForOS("freebsd") {
		t.Fatal("non-macOS Unix interactive terminals must default to a non-login interactive shell")
	}
}

func TestIntegrationScriptLoginVsNonLoginModes(t *testing.T) {
	linuxBash := integrationArgsFor("/bin/bash", false, "tok", "/dir")
	if linuxBash == nil {
		t.Fatal("non-login bash integration returned nil")
	}
	if strings.Contains(linuxBash[1], "source /etc/profile") || strings.Contains(linuxBash[1], ".bash_profile") {
		t.Fatalf("non-login bash integration must not source /etc/profile or login profiles: %q", linuxBash[1])
	}
	if !strings.Contains(linuxBash[1], `source "$HOME/.bashrc"`) {
		t.Fatalf("non-login bash integration must source ~/.bashrc: %q", linuxBash[1])
	}

	macBash := integrationArgsFor("/bin/bash", true, "tok", "/dir")
	if macBash == nil || !strings.Contains(macBash[1], "source /etc/profile") {
		t.Fatalf("login bash integration must source /etc/profile: %q", macBash)
	}

	linuxZsh := integrationArgsFor("/bin/zsh", false, "tok", "/dir")
	if linuxZsh == nil {
		t.Fatal("non-login zsh integration returned nil")
	}
	if strings.Contains(linuxZsh[1], ".zprofile") || strings.Contains(linuxZsh[1], ".zlogin") || strings.Contains(linuxZsh[1], `exec "$1" -l`) {
		t.Fatalf("non-login zsh integration must not use -l, .zprofile, or .zlogin: %q", linuxZsh[1])
	}
	if !strings.Contains(linuxZsh[1], `cat >> "$_motty_dir/.zshrc"`) {
		t.Fatalf("non-login zsh integration must install hooks in .zshrc: %q", linuxZsh[1])
	}

	macZsh := integrationArgsFor("/bin/zsh", true, "tok", "/dir")
	if macZsh == nil || !strings.Contains(macZsh[1], `exec "$1" -l`) || !strings.Contains(macZsh[1], `cat >> "$_motty_dir/.zlogin"`) {
		t.Fatalf("login zsh integration must run -l and install hooks in .zlogin: %q", macZsh)
	}

	wsl := wslIntegrationScript("tok", "MOTTY_WSL_CD")
	if !strings.Contains(wsl, "source /etc/profile") || !strings.Contains(wsl, `"$1" -l`) {
		t.Fatalf("WSL integration must stay a login shell: %q", wsl)
	}
}

// Simulates Linux desktop sessions (Debian/Ubuntu/Linux Mint) where the display
// manager already ran /etc/profile and ~/.profile before launching Lithe:
//   - Inherited PATH already contains ~/.local/bin and /etc/profile tool paths.
//   - ~/.profile sources ~/.bashrc and then prepends ~/.local/bin (Debian default).
//   - ~/.bash_profile may exist without sourcing ~/.bashrc.
//   - ~/.bashrc configures user overrides with both idempotent guards (nvm, sdkman,
//     cargo) and unconditional prepends (mysql, bun).
//
// Non-login interactive Bash integration must match plain `bash -i`: ~/.bashrc
// entries stay ahead of ~/.local/bin and /etc/profile entries, with zero
// re-execution of ~/.profile or ~/.bash_profile and working prompt marks.
func TestNonLoginBashIntegrationMatchesSystemTerminalPathPrecedence(t *testing.T) {
	program, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash unavailable")
	}
	home, runtimeDir := t.TempDir(), t.TempDir()
	desktopPath := filepath.Join(home, ".local/bin") + ":/usr/local/node-v24.12.0/bin:/usr/local/amazon-corretto-25.0.4/bin:/usr/local/go-1.25.5/bin:" + os.Getenv("PATH")

	bashrc := `
for _d in "$HOME/.sdkman/candidates/java/current/bin" "$HOME/.nvm/versions/node/v26.13.0/bin" "$HOME/.cargo/bin"; do
    case ":$PATH:" in
        *:"$_d":*) ;;
        *) PATH="$_d:$PATH" ;;
    esac
done
PATH="$HOME/.bun/bin:$PATH"
PATH="$HOME/dev/mysql/bin:$PATH"
export PATH
`
	profile := `
export PROFILE_RAN=1
if [ -r "$HOME/.bashrc" ]; then . "$HOME/.bashrc"; fi
PATH="$HOME/.local/bin:$PATH"
export PATH
`
	bashProfile := "export BASH_PROFILE_RAN=1\n"
	for name, content := range map[string]string{
		".bashrc":       bashrc,
		".profile":      profile,
		".bash_profile": bashProfile,
	} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Start the non-login integration shim directly with a fixed token so this
	// exact Linux code path executes with real Bash on macOS and Linux alike.
	dir, err := os.MkdirTemp(runtimeDir, "motty-shell.")
	if err != nil {
		t.Fatal(err)
	}
	args := integrationArgsFor(program, false, "linux-bash-token", dir)
	args[1] = strings.Replace(args[1], "IFS= read -r _motty_token <&3\nexec 3<&-", "_motty_token=linux-bash-token", 1)

	env := []string{
		"HOME=" + home,
		"SHELL=" + program,
		"TMPDIR=" + runtimeDir,
		"LANG=en_US.UTF-8",
		"PATH=" + desktopPath,
	}
	s := startIntegrated(t, Config{
		Shell: "/bin/sh",
		Args:  args,
		Dir:   home,
		Unset: []string{"TERM_PROGRAM"},
		Env:   env,
	}, "linux-bash-token")
	s.await("the first prompt", func() bool { return s.ready() > 0 })
	if s.starts() == 0 || !s.reporting {
		t.Fatalf("non-login bash did not report command-start capability: %q", s.output)
	}
	emptyDirectory(t, runtimeDir)

	s.run("printf 'RES_%s=<%s|%s|%s>\\n' OK \"$PATH\" \"${PROFILE_RAN-}\" \"${BASH_PROFILE_RAN-}\"\r", 1, "RES_OK=<")
	s.exit("exit 0\r", 0)

	_, rest, ok := strings.Cut(s.output, "RES_OK=<")
	if !ok {
		t.Fatalf("missing RES_OK in output: %q", s.output)
	}
	payload, _, ok := strings.Cut(rest, ">")
	if !ok {
		t.Fatalf("unterminated RES_OK in output: %q", s.output)
	}
	parts := strings.Split(payload, "|")
	if len(parts) != 3 {
		t.Fatalf("unexpected payload %q", payload)
	}
	gotPath, profileRan, bashProfileRan := parts[0], parts[1], parts[2]
	if profileRan != "" || bashProfileRan != "" {
		t.Fatalf("login profiles ran in non-login bash: PROFILE_RAN=%q BASH_PROFILE_RAN=%q", profileRan, bashProfileRan)
	}

	// Expected precedence: .bashrc entries -> ~/.local/bin -> /etc/profile entries.
	wantOrder := []string{
		filepath.Join(home, "dev/mysql/bin"),
		filepath.Join(home, ".bun/bin"),
		filepath.Join(home, ".cargo/bin"),
		filepath.Join(home, ".nvm/versions/node/v26.13.0/bin"),
		filepath.Join(home, ".sdkman/candidates/java/current/bin"),
		filepath.Join(home, ".local/bin"),
		"/usr/local/node-v24.12.0/bin",
		"/usr/local/amazon-corretto-25.0.4/bin",
		"/usr/local/go-1.25.5/bin",
	}
	prev := -1
	for _, entry := range wantOrder {
		idx := strings.Index(gotPath, entry)
		if idx < 0 {
			t.Fatalf("missing %q in PATH %q", entry, gotPath)
		}
		if idx <= prev {
			t.Fatalf("PATH order violated at %q (idx=%d <= prev=%d) in %q", entry, idx, prev, gotPath)
		}
		prev = idx
	}
	if strings.Count(gotPath, "/usr/local/go-1.25.5/bin") != 1 {
		t.Fatalf("duplicate system go path in %q", gotPath)
	}
}

// Verifies non-login Zsh integration (Linux default): runs ~/.zshenv and
// ~/.zshrc, skips ~/.zprofile and ~/.zlogin, preserves prompt marks, restores
// ZDOTDIR, and removes the temporary runtime directory.
func TestNonLoginZshIntegrationSkipsLoginProfilesAndPreservesHooks(t *testing.T) {
	program, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh unavailable")
	}
	home, runtimeDir := t.TempDir(), t.TempDir()
	desktopPath := filepath.Join(home, ".local/bin") + ":/usr/local/node-v24.12.0/bin:" + os.Getenv("PATH")

	for name, content := range map[string]string{
		".zshenv":   "export ZSHENV_RAN=1\n",
		".zprofile": "export ZPROFILE_RAN=1\nPATH=/usr/local/node-v24.12.0/bin:$PATH\n",
		".zshrc":    "export ZSHRC_RAN=1\nPATH=\"$HOME/.nvm/bin:$PATH\"\nPS1='zsh-test> '\n",
		".zlogin":   "export ZLOGIN_RAN=1\n",
	} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	dir, err := os.MkdirTemp(runtimeDir, "motty-shell.")
	if err != nil {
		t.Fatal(err)
	}
	args := integrationArgsFor(program, false, "linux-zsh-token", dir)
	args[1] = strings.Replace(args[1], "IFS= read -r _motty_token <&3\nexec 3<&-", "_motty_token=linux-zsh-token", 1)

	s := startIntegrated(t, Config{
		Shell: "/bin/sh",
		Args:  args,
		Dir:   home,
		Unset: []string{"TERM_PROGRAM", "ZDOTDIR"},
		Env: []string{
			"HOME=" + home,
			"SHELL=" + program,
			"TMPDIR=" + runtimeDir,
			"LANG=en_US.UTF-8",
			"PATH=" + desktopPath,
		},
	}, "linux-zsh-token")
	s.await("the first prompt", func() bool { return s.ready() > 0 })
	if s.starts() == 0 || !s.reporting {
		t.Fatalf("non-login zsh did not report command-start capability: %q", s.output)
	}
	emptyDirectory(t, runtimeDir)

	s.run("printf 'ZSH_%s=<%s|%s|%s|%s|%s|%s>\\n' OK \"$PATH\" \"${ZSHENV_RAN-}\" \"${ZPROFILE_RAN-}\" \"${ZSHRC_RAN-}\" \"${ZLOGIN_RAN-}\" \"${ZDOTDIR-}\"\r", 1, "ZSH_OK=<")
	s.exit("exit 0\r", 0)

	_, rest, ok := strings.Cut(s.output, "ZSH_OK=<")
	if !ok {
		t.Fatalf("missing ZSH_OK in output: %q", s.output)
	}
	payload, _, ok := strings.Cut(rest, ">")
	if !ok {
		t.Fatalf("unterminated ZSH_OK in output: %q", s.output)
	}
	parts := strings.Split(payload, "|")
	if len(parts) != 6 {
		t.Fatalf("unexpected payload %q", payload)
	}
	gotPath, zshenvRan, zprofileRan, zshrcRan, zloginRan, zdotdir := parts[0], parts[1], parts[2], parts[3], parts[4], parts[5]
	if zshenvRan != "1" || zshrcRan != "1" {
		t.Fatalf("expected .zshenv and .zshrc to run: zshenv=%q zshrc=%q", zshenvRan, zshrcRan)
	}
	if zprofileRan != "" || zloginRan != "" {
		t.Fatalf("login profiles ran in non-login zsh: zprofile=%q zlogin=%q", zprofileRan, zloginRan)
	}
	if zdotdir != "" {
		t.Fatalf("ZDOTDIR leaked after non-login zsh startup: %q", zdotdir)
	}
	nvmIdx := strings.Index(gotPath, filepath.Join(home, ".nvm/bin"))
	sysIdx := strings.Index(gotPath, "/usr/local/node-v24.12.0/bin")
	if nvmIdx < 0 || sysIdx < 0 || nvmIdx > sysIdx {
		t.Fatalf("zsh PATH inverted nvm (%d) vs system node (%d): %q", nvmIdx, sysIdx, gotPath)
	}
}

// Simulates Lithe starting with loginenv.Activate() having merged user tool
// paths into the process PATH, and then opening an interactive built-in bash
// terminal whose startup runs a system profile (prepending system JDK/Node)
// followed by ~/.bashrc with idempotent PATH guards (nvm/sdkman/cargo).
// Without restoring the pre-loginenv inherited PATH for interactive shells,
// the system profile prepends ahead of the already-present user paths and the
// idempotent guards skip re-prepending, leaving system JDK/Node ahead of user
// overrides.
func TestInteractiveShellAfterLoginEnvKeepsUserOverridesAheadOfSystemDefaults(t *testing.T) {
	program, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash unavailable")
	}
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	runtimeDir := filepath.Join(dir, "tmp")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	systemPath := os.Getenv("PATH")
	inheritedPath := "/user/.local/bin:/sys/node/bin:/sys/jdk/bin:" + systemPath
	cachedLoginPath := "/user/nvm/bin:/user/sdkman/bin:/user/cargo/bin:" + inheritedPath

	// Seed loginenv's cache and activate it, mimicking a normal desktop launch.
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv(loginenv.SkipVariable, "")
	t.Setenv("PATH", inheritedPath)
	cacheFile := filepath.Join(dir, "cache", "Lithe", "login-path")
	if err := os.MkdirAll(filepath.Dir(cacheFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cacheFile, []byte(cachedLoginPath+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// On macOS os.UserCacheDir ignores XDG_CACHE_HOME and uses $HOME/Library/Caches.
	macCacheFile := filepath.Join(home, "Library", "Caches", "Lithe", "login-path")
	if err := os.MkdirAll(filepath.Dir(macCacheFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(macCacheFile, []byte(cachedLoginPath+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		t.Setenv(loginenv.SkipVariable, "1")
		loginenv.Activate()
	})
	_ = loginenv.Activate()
	if !strings.HasPrefix(os.Getenv("PATH"), "/user/nvm/bin:") {
		t.Fatalf("loginenv.Activate did not populate process PATH: %q", os.Getenv("PATH"))
	}

	// Emulate a user profile where login startup prepends system defaults
	// (as /etc/profile or macOS path_helper does) and ~/.bashrc uses idempotent
	// guards (as nvm, sdkman, and ~/.cargo/env do).
	bashrc := `
for _d in /user/cargo/bin /user/sdkman/bin /user/nvm/bin; do
    case ":$PATH:" in
        *:"$_d":*) ;;
        *) PATH="$_d:$PATH" ;;
    esac
done
PATH="/user/mysql/bin:$PATH"
export PATH
`
	profile := `
PATH="/sys/node/bin:/sys/jdk/bin:$PATH"
export PATH
if [ -r "$HOME/.bashrc" ]; then . "$HOME/.bashrc"; fi
`
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte(bashrc), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".bash_profile"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}

	s := startIntegrated(t, Config{
		Shell:       program,
		PromptToken: "path-order-token",
		Dir:         home,
		Unset:       []string{"TERM_PROGRAM"},
		Env:         []string{"HOME=" + home, "SHELL=" + program, "TMPDIR=" + runtimeDir, "LANG=en_US.UTF-8"},
	}, "path-order-token")
	s.await("the first prompt", func() bool { return s.ready() > 0 })
	s.run("printf 'GOT_%s=<%s>\\n' PATH \"$PATH\"\r", 1, "GOT_PATH=<")
	s.exit("exit 0\r", 0)

	_, rest, ok := strings.Cut(s.output, "GOT_PATH=<")
	if !ok {
		t.Fatalf("missing GOT_PATH in output: %q", s.output)
	}
	gotPath, _, ok := strings.Cut(rest, ">")
	if !ok {
		t.Fatalf("unterminated GOT_PATH in output: %q", s.output)
	}
	for _, pair := range [][2]string{
		{"/user/mysql/bin", "/sys/node/bin"},
		{"/user/nvm/bin", "/sys/node/bin"},
		{"/user/sdkman/bin", "/sys/jdk/bin"},
		{"/user/cargo/bin", "/sys/node/bin"},
	} {
		userIdx := strings.Index(gotPath, pair[0])
		sysIdx := strings.Index(gotPath, pair[1])
		if userIdx < 0 || sysIdx < 0 || userIdx > sysIdx {
			t.Fatalf("interactive shell inverted %s (%d) vs %s (%d): %q", pair[0], userIdx, pair[1], sysIdx, gotPath)
		}
	}

	// Non-shell explicit commands (Args != nil) must still receive loginenv's PATH
	// so tools discovered via loginenv remain reachable.
	cmdShell, err := Start(Config{
		Shell: "/bin/sh",
		Args:  []string{"-c", `printf 'CMD_PATH=<%s>' "$PATH"`},
		Dir:   home,
		Cols:  80,
		Rows:  24,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cmdShell.Close()
	cmdOut := waitForExit(t, cmdShell, 5*time.Second)
	if !strings.Contains(cmdOut, "CMD_PATH=</user/nvm/bin:") {
		t.Fatalf("explicit command lost loginenv PATH: %q", cmdOut)
	}

	// Explicit Config.Env PATH override must still win for interactive shells.
	override := startIntegrated(t, Config{
		Shell:       program,
		PromptToken: "override-token",
		Dir:         home,
		Unset:       []string{"TERM_PROGRAM"},
		Env:         []string{"HOME=" + home, "SHELL=" + program, "TMPDIR=" + runtimeDir, "LANG=en_US.UTF-8", "PATH=/explicit/bin:" + systemPath},
	}, "override-token")
	override.await("the first prompt", func() bool { return override.ready() > 0 })
	override.run("printf 'OVR_%s=<%s>\\n' PATH \"$PATH\"\r", 1, "OVR_PATH=<")
	override.exit("exit 0\r", 0)
	if !strings.Contains(override.output, "/explicit/bin") {
		t.Fatalf("explicit PATH override was lost: %q", override.output)
	}
}
