package workbench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

// The fixture CLI's modes, read from LITHE_FIXTURE_CLI_TOOL.
const (
	// fixtureCLIUpdates prints where and how it ran and exits successfully.
	fixtureCLIUpdates = "update"
	// fixtureCLIFails prints an error and exits with code 7.
	fixtureCLIFails = "fail"
	// fixtureCLIHangs prints a line and then waits to be stopped.
	fixtureCLIHangs = "hang"
)

// TestAIWindowCLITool is the fixture agent CLI when the test binary runs as one: its update command
// prints the directory it runs in, its arguments and a last line without a newline.
func TestAIWindowCLITool(t *testing.T) {
	mode := os.Getenv("LITHE_FIXTURE_CLI_TOOL")
	if mode == "" {
		t.Skip("not running as the fixture agent CLI")
	}
	directory, _ := os.Getwd()
	fmt.Println("cwd=" + directory)
	fmt.Println("arguments=" + strings.Join(flagArguments(), " "))
	fmt.Println("marker=" + os.Getenv("LITHE_FIXTURE_CLI_MARKER"))
	switch mode {
	case fixtureCLIFails:
		fmt.Fprintln(os.Stderr, "fixture: update refused")
		os.Exit(7)
	case fixtureCLIHangs:
		// A stand-in for an update that never ends: the host stops the process on its timeout or
		// a cancel. The bound only keeps an orphan from outliving the test run.
		time.Sleep(time.Minute)
	}
	fmt.Fprint(os.Stderr, "fixture: updated without a final newline")
	os.Exit(0)
}

// cliAgent is an agent of the AI management window that names a tool.
func cliAgent() aiwindow.Agent {
	return aiwindow.Agent{Key: "dev.lithe.test.agent/tool", PluginID: "dev.lithe.test.agent", AgentID: "tool", Tool: "tool", Name: "Tool"}
}

// cliHarness is a window whose agent tool resolves to the copied test binary in mode, with the
// resolutions it was asked for recorded.
func cliHarness(t *testing.T, mode string) (aiWindowCLIs, *[]string) {
	t.Helper()
	h, _, _, _, _ := aiWindowHarness(t)
	name := "tool"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	executable := filepath.Join(t.TempDir(), name)
	copyTestBinary(t, executable)
	var mu sync.Mutex
	var roots []string
	h.app.toolchainResolve = func(_ context.Context, root, directory, tool, minimum string) (core.ToolchainSelection, error) {
		mu.Lock()
		roots = append(roots, root+"|"+directory+"|"+tool+"|"+minimum)
		mu.Unlock()
		return core.ToolchainSelection{
			Executable: executable, Version: "1.4.2",
			Environment: map[string]string{"LITHE_FIXTURE_CLI_TOOL": mode, "LITHE_FIXTURE_CLI_MARKER": "from-installation"},
		}, nil
	}
	return aiWindowCLIs{app: h.app}, &roots
}

func cliContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// The page learns each agent's CLI for no project, with the version the resolution read, and
// nothing for an agent that names no tool.
func TestAIWindowCLIsProbeReadsTheVersionForNoProject(t *testing.T) {
	host, roots := cliHarness(t, fixtureCLIUpdates)
	list := []aiwindow.Agent{cliAgent(), {Key: "dev.lithe.test.agent/none", PluginID: "dev.lithe.test.agent", AgentID: "none", Name: "None"}}

	found := host.Probe(cliContext(t), list)

	if len(found) != 1 || found["dev.lithe.test.agent/tool"].Version != "1.4.2" || !found["dev.lithe.test.agent/tool"].Found() {
		t.Fatalf("probes = %+v, want the tool agent's CLI at 1.4.2 and nothing for the agent without a tool", found)
	}
	if want := []string{"|.|tool|"}; !slices.Equal(*roots, want) {
		t.Fatalf("resolutions = %q, want one for the global layers (no workspace root) of the agent's tool", *roots)
	}
}

// A CLI no installation was found for, one whose pinned installation is refused and one whose
// resolution failed are three different answers: only the first is one an installer fixes.
func TestAIWindowCLIsProbeTellsMissingFromFailed(t *testing.T) {
	h, _, _, _, _ := aiWindowHarness(t)
	resolutions := map[string]error{
		"missing": &toolchain.UnavailableError{Tool: "missing", Code: "toolNotFound"},
		"pinned":  &toolchain.UnavailableError{Tool: "pinned", Code: "pinned", Terminal: true},
		"broken":  errors.New("manifest unreadable"),
	}
	h.app.toolchainResolve = func(_ context.Context, _, _, tool, _ string) (core.ToolchainSelection, error) {
		if err := resolutions[tool]; err != nil {
			return core.ToolchainSelection{}, err
		}
		return core.ToolchainSelection{Executable: "/usr/bin/true"}, nil
	}
	var list []aiwindow.Agent
	for _, tool := range []string{"missing", "pinned", "broken", "present"} {
		list = append(list, aiwindow.Agent{Key: "dev.lithe.test.agent/" + tool, PluginID: "dev.lithe.test.agent", AgentID: tool, Tool: tool})
	}

	found := aiWindowCLIs{app: h.app}.Probe(cliContext(t), list)

	want := map[string]aiwindow.CLIProbe{
		"dev.lithe.test.agent/missing": {Missing: true},
		"dev.lithe.test.agent/pinned":  {Failed: true},
		"dev.lithe.test.agent/broken":  {Failed: true},
		"dev.lithe.test.agent/present": {Path: "/usr/bin/true"},
	}
	if !reflect.DeepEqual(found, want) {
		t.Fatalf("probes = %+v, want %+v", found, want)
	}
}

// A probe that ends because the window closed keeps no answer, so a closed window never shows
// every CLI as failed.
func TestAIWindowCLIsProbeKeepsNothingOnceCancelled(t *testing.T) {
	h, _, _, _, _ := aiWindowHarness(t)
	h.app.toolchainResolve = func(ctx context.Context, _, _, _, _ string) (core.ToolchainSelection, error) {
		return core.ToolchainSelection{}, context.Canceled
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if found := (aiWindowCLIs{app: h.app}).Probe(ctx, []aiwindow.Agent{cliAgent()}); len(found) != 0 {
		t.Fatalf("probes = %+v after the window closed, want none", found)
	}
}

// The update runs the CLI the host resolves with the agent's update arguments in the user's home
// directory, not in any project, under the installation's environment, and hands on every line it
// prints, the last one too when it ends without a newline.
func TestAIWindowCLIsUpdateRunsTheCommandInTheHomeDirectory(t *testing.T) {
	host, _ := cliHarness(t, fixtureCLIUpdates)
	var mu sync.Mutex
	var lines []string

	err := host.Update(cliContext(t), aiwindow.UpdateRun{Agent: cliAgent(), Arguments: []string{"-test.run=^TestAIWindowCLITool$", "update", "--yes"}}, func(line string) {
		mu.Lock()
		lines = append(lines, line)
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}

	home, _ := os.UserHomeDir()
	wantHome, _ := filepath.EvalSymlinks(home)
	mu.Lock()
	defer mu.Unlock()
	var cwd string
	for _, line := range lines {
		if value, ok := strings.CutPrefix(line, "cwd="); ok {
			cwd, _ = filepath.EvalSymlinks(value)
		}
	}
	if cwd != wantHome {
		t.Fatalf("ran in %q, want the home directory %q (lines %q)", cwd, wantHome, lines)
	}
	for _, want := range []string{"arguments=update --yes", "marker=from-installation", "fixture: updated without a final newline"} {
		if !slices.Contains(lines, want) {
			t.Fatalf("lines %q do not hold %q", lines, want)
		}
	}
}

func TestAIWindowCLIRecoveryRefusesAChangedInstallation(t *testing.T) {
	host, _ := cliHarness(t, fixtureCLIUpdates)
	agent := cliAgent()
	run := aiwindow.UpdateRun{
		Agent: agent, Arguments: []string{"-test.run=^TestAIWindowCLITool$", "update"},
		Recovery: agents.CLIRecovery{Agent: agent.Key, Workspace: t.TempDir(), Path: "/example/bin/obsolete", Version: "1.0.0", Model: "sample-model"},
	}
	var selectedRoot string
	host.app.toolchainResolve = func(_ context.Context, root, _, _, _ string) (core.ToolchainSelection, error) {
		selectedRoot = root
		return core.ToolchainSelection{Executable: "/example/bin/another", Version: "1.0.0"}, nil
	}
	var failed *aiwindow.UpdateError
	output := 0
	err := host.Update(cliContext(t), run, func(string) { output++ })
	if !errors.As(err, &failed) || failed.Check != aiwindow.CLISelectionChanged || output != 0 || selectedRoot != run.Recovery.Workspace {
		t.Fatalf("changed selection: error %v, output %d, resolved project %q", err, output, selectedRoot)
	}
}

// A command that exits with a code, one that is stopped by the host's time limit, one the user
// stops by closing the dialog and a CLI that is gone are each reported as what they are.
func TestAIWindowCLIsUpdateReportsHowItEnded(t *testing.T) {
	arguments := []string{"-test.run=^TestAIWindowCLITool$", "update"}
	run := aiwindow.UpdateRun{Agent: cliAgent(), Arguments: arguments}

	t.Run("exit code", func(t *testing.T) {
		host, _ := cliHarness(t, fixtureCLIFails)
		var failed *aiwindow.UpdateError
		if err := host.Update(cliContext(t), run, func(string) {}); !errors.As(err, &failed) || failed.ExitCode != 7 || failed.TimedOut || failed.Missing || failed.Err != nil {
			t.Fatalf("err = %#v, want a failure with exit code 7", err)
		}
	})
	t.Run("time limit", func(t *testing.T) {
		host, _ := cliHarness(t, fixtureCLIHangs)
		host.timeout = time.Second
		var failed *aiwindow.UpdateError
		if err := host.Update(cliContext(t), run, func(string) {}); !errors.As(err, &failed) || !failed.TimedOut {
			t.Fatalf("err = %#v, want the command stopped for its time limit", err)
		}
	})
	t.Run("stopped by the user", func(t *testing.T) {
		host, _ := cliHarness(t, fixtureCLIHangs)
		ctx, cancel := context.WithCancel(cliContext(t))
		started := make(chan struct{})
		var once sync.Once
		result := make(chan error, 1)
		go func() {
			result <- host.Update(ctx, run, func(string) { once.Do(func() { close(started) }) })
		}()
		select {
		case <-started:
		case <-time.After(20 * time.Second):
			t.Fatal("the command printed nothing")
		}
		cancel()
		select {
		case err := <-result:
			var failed *aiwindow.UpdateError
			if !errors.As(err, &failed) || failed.TimedOut || !errors.Is(failed.Err, context.Canceled) {
				t.Fatalf("err = %#v, want a command stopped by the user", err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("cancelling did not stop the command")
		}
	})
	t.Run("missing", func(t *testing.T) {
		h, _, _, _, _ := aiWindowHarness(t)
		h.app.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
			return core.ToolchainSelection{}, &toolchain.UnavailableError{Tool: "tool", Code: "toolNotFound"}
		}
		var failed *aiwindow.UpdateError
		if err := (aiWindowCLIs{app: h.app}).Update(cliContext(t), run, func(string) {}); !errors.As(err, &failed) || !failed.Missing {
			t.Fatalf("err = %#v, want the CLI reported as missing", err)
		}
	})
	t.Run("does not start", func(t *testing.T) {
		h, _, _, _, _ := aiWindowHarness(t)
		gone := filepath.Join(t.TempDir(), "gone")
		h.app.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
			return core.ToolchainSelection{Executable: gone}, nil
		}
		var failed *aiwindow.UpdateError
		if err := (aiWindowCLIs{app: h.app}).Update(cliContext(t), run, func(string) {}); !errors.As(err, &failed) || failed.Err == nil || failed.ExitCode != -1 {
			t.Fatalf("err = %#v, want a command that did not start", err)
		}
	})
}

// The window installs a missing CLI with the installer the settings window runs: it shows the
// same offer, and the install lands the commands in the directory the offer named.
func TestAIWindowCLIsInstallUsesTheSettingsInstaller(t *testing.T) {
	h, _, _ := commandInstallerHarness(t, fixtureToolInstalls)
	host := aiWindowCLIs{app: h.app}
	settings := settingsCommandInstalls{app: h.app}
	ctx := commandInstallContext(t)

	offer, err := host.Offer(ctx, commandInstallerPluginID, "fixture-ls")
	if err != nil {
		t.Fatal(err)
	}
	same, err := settings.Offer(ctx, commandInstallerPluginID, "fixture-ls")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(offer, same) || len(offer.Targets) != 2 {
		t.Fatalf("offer = %+v, want the one the settings window shows %+v", offer, same)
	}

	var mu sync.Mutex
	var lines []string
	directory, err := host.Install(ctx, commandInstallerPluginID, "fixture-ls", core.CommandInstallManaged, func(line string) {
		mu.Lock()
		lines = append(lines, line)
		mu.Unlock()
	}, func(pluginruntime.Progress) {})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if directory != offer.Targets[0].Directory {
		t.Fatalf("installed into %q, want the directory the offer named %q", directory, offer.Targets[0].Directory)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Contains(lines, "fixture: downloading") {
		t.Fatalf("lines %q do not hold the installer's output", lines)
	}
}

// What a plugin declares for an agent's CLI reaches the window: how it updates, whether it can
// name its newest version and what it offers when the CLI is missing, each copied so the window
// thread cannot change the catalog's.
func TestAIWindowAgentsCarryTheCLIDeclarations(t *testing.T) {
	h, _, _, alpha, _ := aiWindowHarness(t)
	h.open(alpha)
	h.app.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
		return core.ToolchainSelection{Executable: "/usr/bin/true"}, nil
	}
	catalog := []agents.CatalogAgent{
		{
			PluginID: "dev.lithe.test.agent", AgentID: "full", DisplayName: "Full", Tool: "full", MayRun: true, Forms: []string{"terminal"},
			Update: &agents.Update{Arguments: []string{"update", "--yes"}}, ChecksLatestVersion: true,
			Install: &agents.Install{Installers: []string{"npm", "download"}, URL: "https://example.test/install"},
		},
		{PluginID: "dev.lithe.test.agent", AgentID: "bare", DisplayName: "Bare", Tool: "bare", MayRun: true, Forms: []string{"terminal"}},
	}
	h.app.applyAgentCatalog(agentCatalogResult{configured: agents.Configured{Agents: catalog}})

	list := *h.app.aiAgents.Load()
	if len(list) != 2 {
		t.Fatalf("agents = %+v, want two", list)
	}
	full, bare := list[0], list[1]
	if !full.Updatable || !slices.Equal(full.UpdateArguments, []string{"update", "--yes"}) || !full.ChecksLatestVersion {
		t.Fatalf("full = %+v, want an updatable agent that checks its newest version", full)
	}
	if full.Install == nil || !slices.Equal(full.Install.Installers, []string{"npm", "download"}) || full.Install.URL != "https://example.test/install" {
		t.Fatalf("install = %+v, want the plugin's installers and page", full.Install)
	}
	full.UpdateArguments[0] = "changed"
	full.Install.Installers[0] = "changed"
	if catalog[0].Update.Arguments[0] != "update" || catalog[0].Install.Installers[0] != "npm" {
		t.Fatal("the window's copy shares the catalog's slices")
	}
	if bare.Updatable || bare.UpdateArguments != nil || bare.ChecksLatestVersion || bare.Install != nil {
		t.Fatalf("bare = %+v, want an agent that declares none of it", bare)
	}
}

// The newest-version check is on until the user turns it off; turning it off is saved, reaches
// the window from every tab and is logged as an action, and turning it on again undoes it.
func TestAgentVersionCheckSettingGatesTheWindowAndIsSaved(t *testing.T) {
	h, _, logs, alpha, beta := aiWindowHarness(t)
	h.open(alpha)
	loader := h.app.agentSessionsLoader()
	h.app.publishAgentSettings()
	if !loader.State().VersionCheck || h.app.agentVersionCheckOff.Load() {
		t.Fatal("the newest-version check is off before the user chose anything")
	}

	h.app.sessions.openTab(beta)
	h.settleTabs()
	tab := h.app.sessions.active
	if tab == h.app || tab.agentVersionCheckOff != h.app.agentVersionCheckOff {
		t.Fatal("a tab does not share the window's switch for the check")
	}

	tab.setAgentVersionCheck(false)
	h.settleTabs()
	if !h.app.agentVersionCheckOff.Load() {
		t.Fatal("turning the check off in a tab did not reach the window")
	}
	if n := logs.actionCount("agents.versionCheck.disable"); n != 1 {
		t.Fatalf("agents.versionCheck.disable logged %d times, want once", n)
	}
	var saved settings
	if _, err := h.store.Load(settingsFile, &saved); err != nil || !saved.AgentVersionCheckOff {
		t.Fatalf("saved = %+v, err = %v, want the choice kept", saved, err)
	}
	// Each tab saves the whole of its settings, so another tab saving later keeps the choice only
	// when the choice reached its settings too.
	h.app.saveSettings()
	h.settleTabs()
	saved = settings{}
	if _, err := h.store.Load(settingsFile, &saved); err != nil || !saved.AgentVersionCheckOff {
		t.Fatalf("after another tab saved, saved = %+v, err = %v, want the choice kept", saved, err)
	}

	tab.setAgentVersionCheck(false)
	if n := logs.actionCount("agents.versionCheck.disable"); n != 1 {
		t.Fatalf("choosing the same again logged the action %d times, want it once", n)
	}
	tab.setAgentVersionCheck(true)
	if h.app.agentVersionCheckOff.Load() || logs.actionCount("agents.versionCheck.enable") != 1 {
		t.Fatal("turning the check on again did not undo it")
	}
}

type fakeProviderKeyBackend struct {
	mu    sync.Mutex
	items map[string]string
}

func (b *fakeProviderKeyBackend) Get(service, account string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, ok := b.items[service+"\x00"+account]
	if !ok {
		return "", credentials.ErrNotFound
	}
	return v, nil
}

func (b *fakeProviderKeyBackend) Set(service, account, secret string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.items == nil {
		b.items = map[string]string{}
	}
	b.items[service+"\x00"+account] = secret
	return nil
}

func (b *fakeProviderKeyBackend) Delete(service, account string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.items, service+"\x00"+account)
	return nil
}

// Switching AI provider key storage between Lithe's owner-only file and the system keychain
// migrates existing keys in the background, keeps the choice across every tab, and logs the action.
func TestProviderKeyStorageSettingMigratesAndPersistsAcrossTabs(t *testing.T) {
	h, _, logs, alpha, beta := aiWindowHarness(t)
	h.open(alpha)

	keyFile := filepath.Join(t.TempDir(), "ai-provider-keys.json")
	backend := &fakeProviderKeyBackend{items: map[string]string{}}
	store := credentials.NewProviderKeyStore(keyFile, backend, credentials.ProviderKeyStorageFile)
	if err := store.Set(context.Background(), "lithe-relay", "primary", "sk-migrate-test-1234"); err != nil {
		t.Fatal(err)
	}
	h.app.providerKeys = store

	h.app.sessions.openTab(beta)
	h.settleTabs()
	tab := h.app.sessions.active
	if tab == h.app || tab.providerKeys != store {
		t.Fatal("a tab does not share the global provider key store")
	}

	tab.setProviderKeyStorage(credentials.ProviderKeyStorageKeychain)
	// First settle finishes the background key migration and pumps the UI callback; second settle
	// finishes the queued settings.json write triggered by that callback.
	h.settleTabs()
	h.settleTabs()
	if store.Mode() != credentials.ProviderKeyStorageKeychain {
		t.Fatalf("store mode = %q, want keychain", store.Mode())
	}
	secret, ok, err := store.Get(context.Background(), "lithe-relay", "primary")
	if err != nil || !ok || secret != "sk-migrate-test-1234" {
		t.Fatalf("migrated key = (%q, %v, %v)", secret, ok, err)
	}
	if _, statErr := os.Stat(keyFile); !os.IsNotExist(statErr) {
		t.Fatalf("local key file should be removed after migrating to keychain, stat err = %v", statErr)
	}
	if n := logs.actionCount("agents.providerKeys.setStorage"); n != 1 {
		t.Fatalf("agents.providerKeys.setStorage logged %d times, want 1", n)
	}
	var saved settings
	if _, err := h.store.Load(settingsFile, &saved); err != nil || saved.ProviderKeyStorage != credentials.ProviderKeyStorageKeychain {
		t.Fatalf("saved = %+v, err = %v", saved, err)
	}
	// Saving from another tab keeps the migrated storage mode.
	h.app.saveSettings()
	h.settleTabs()
	saved = settings{}
	if _, err := h.store.Load(settingsFile, &saved); err != nil || saved.ProviderKeyStorage != credentials.ProviderKeyStorageKeychain {
		t.Fatalf("after another tab saved, saved = %+v, err = %v", saved, err)
	}

	// Migrate back to file mode and verify key returns intact.
	h.app.setProviderKeyStorage(credentials.ProviderKeyStorageFile)
	h.settleTabs()
	h.settleTabs()
	if store.Mode() != credentials.ProviderKeyStorageFile {
		t.Fatalf("store mode after migrating back = %q, want file", store.Mode())
	}
	secret, ok, err = store.Get(context.Background(), "lithe-relay", "primary")
	if err != nil || !ok || secret != "sk-migrate-test-1234" {
		t.Fatalf("key after round-trip migration = (%q, %v, %v)", secret, ok, err)
	}
}
