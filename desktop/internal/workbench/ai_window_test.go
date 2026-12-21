package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// aiWindowCatalog is what the agent kernel configures in these tests: an agent whose recorded
// sessions resume in a conversation and one that runs only in a terminal.
var aiWindowCatalog = []agents.CatalogAgent{
	{PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample", Modes: []string{"native"}, Forms: []string{"conversation"}, MayRun: true},
	{PluginID: "dev.lithe.test.agent", AgentID: "terminal", DisplayName: "Terminal Only", Modes: []string{"native"}, Forms: []string{"terminal"}, MayRun: true},
}

// aiWindowHarness is a window with an agent kernel and two folders to open, which opens a
// folder no tab shows in this window as newTabsHarness does. The kernel refuses every start, so
// a test reads the request the workbench made and no session runs.
func aiWindowHarness(t *testing.T) (h *harness, kernel *agentCore, logs *treeRecordingLog, alpha, beta string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel = &agentCore{failures: map[string]error{"agents.start": errors.New("refused")}}
	h = newHarnessWithOptions(t, Options{
		Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(dir), Languages: []string{"en-US"},
		AgentKernel: agents.NewClient(kernel),
	})
	h.app.settings.ProjectOpenDestination = settingswindow.ProjectOpenThisWindow
	logs = &treeRecordingLog{}
	h.app.logSink = logs
	root := t.TempDir()
	alpha, beta = filepath.Join(root, "alpha"), filepath.Join(root, "beta")
	for _, folder := range []string{alpha, beta} {
		if err := os.Mkdir(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { h.disposeTabs() })
	return h, kernel, logs, alpha, beta
}

// configureAIWindowAgents gives tab the test catalog as the plugin reload does, and lets the
// start a pending resume makes reach the kernel.
func configureAIWindowAgents(tab *App) {
	tab.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
		return core.ToolchainSelection{Executable: "/usr/bin/true"}, nil
	}
	tab.applyAgentCatalog(agentCatalogResult{configured: agents.Configured{Agents: aiWindowCatalog}})
}

// startedSessions is the directory and the resumed session of each start the kernel got.
func startedSessions(t *testing.T, kernel *agentCore) [][2]string {
	t.Helper()
	var started [][2]string
	for _, raw := range kernel.sent("agents.start") {
		var request agents.StartRequest
		if err := json.Unmarshal(raw, &request); err != nil {
			t.Fatal(err)
		}
		started = append(started, [2]string{request.Cwd, request.Resume})
	}
	return started
}

// actionCount is how many times action was logged.
func (l *treeRecordingLog) actionCount(action string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, event := range l.events {
		if event.Event == "app.action.performed" && event.Fields["action"] == action {
			n++
		}
	}
	return n
}

// The window hands the AI management window the agents it configured, by name and icon, and says
// which of them resume a recorded session; every tab shares the window and the list.
func TestAIWindowListsTheConfiguredAgentsForEveryTab(t *testing.T) {
	h, _, _, alpha, beta := aiWindowHarness(t)
	if h.app.aiWindow == nil || h.app.aiAgents == nil {
		t.Fatal("a window with an agent kernel has no AI management window")
	}
	h.open(alpha)
	configureAIWindowAgents(h.app)
	list := h.app.aiAgents.Load()
	if list == nil || len(*list) != 2 {
		t.Fatalf("agents = %+v, want the two configured", list)
	}
	sample, terminal := (*list)[0], (*list)[1]
	if sample.Key != "dev.lithe.test.agent/sample" || sample.Name != "Sample" || !sample.MayResume {
		t.Fatalf("sample = %+v, want a resumable Sample", sample)
	}
	if terminal.Name != "Terminal Only" || terminal.MayResume {
		t.Fatalf("terminal = %+v, want an agent that does not resume in a conversation", terminal)
	}
	if len(sample.Icon.Commands) == 0 || len(sample.DarkIcon.Commands) == 0 {
		t.Fatalf("sample icons = %+v / %+v, want the default agent icon on both palettes", sample.Icon, sample.DarkIcon)
	}

	h.app.sessions.openTab(beta)
	h.settleTabs()
	tab := h.app.sessions.active
	if tab.aiWindow != h.app.aiWindow || tab.aiAgents != h.app.aiAgents {
		t.Fatal("a new tab made an AI management window of its own")
	}
}

// A window made without an agent kernel offers no AI management window anywhere.
func TestAIWindowNeedsTheAgentKernel(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	if h.app.aiWindow != nil {
		t.Fatal("a window without an agent kernel made an AI management window")
	}
	for _, c := range h.app.commands() {
		if c.id == "agents.manage" {
			t.Fatal("the command palette offers AI Management without an agent kernel")
		}
	}
	h.openGearMenu()
	if h.shows(i18n.Shared(h.app.language(), "desktop.agents.manage")) {
		t.Fatal("the settings menu offers AI Management without an agent kernel")
	}
}

// A session whose folder a tab shows resumes in that tab, which comes to the front.
func TestAIWindowResumesInTheTabOfTheSessionsFolder(t *testing.T) {
	h, kernel, logs, alpha, beta := aiWindowHarness(t)
	h.open(alpha)
	configureAIWindowAgents(h.app)
	h.app.sessions.openTab(beta)
	h.settleTabs()
	other := h.app.sessions.active
	if other == h.app {
		t.Fatal("the new tab is not shown")
	}

	other.resumeFromAIWindow(aiwindow.Resume{PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "recorded-1", Cwd: alpha})
	if h.app.sessions.active != h.app || len(h.app.sessions.list) != 2 {
		t.Fatalf("active = %p of %d tabs, want the tab of %s", h.app.sessions.active, len(h.app.sessions.list), alpha)
	}
	if !h.app.agentsView.starting() {
		t.Fatal("the tab of the session's folder did not start the agent")
	}
	if !h.app.chrome.isOpen(catalogIndex[itemAgents]) {
		t.Fatal("the tab of the session's folder did not show the Agent tool window")
	}
	h.settleTabs()
	if got := startedSessions(t, kernel); len(got) != 1 || got[0] != [2]string{h.app.project.root, "recorded-1"} {
		t.Fatalf("starts = %v, want recorded-1 resumed in %s", got, alpha)
	}
	if n := logs.actionCount("agents.start"); n != 1 {
		t.Fatalf("agents.start logged %d times, want once", n)
	}
}

// A session whose folder no tab shows opens the folder in a new tab, as Open Project would, and
// resumes once that tab has configured its agents.
func TestAIWindowOpensTheSessionsFolderInANewTabAndResumesThere(t *testing.T) {
	h, kernel, _, alpha, beta := aiWindowHarness(t)
	h.open(beta)
	configureAIWindowAgents(h.app)

	h.app.resumeFromAIWindow(aiwindow.Resume{PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "recorded-2", Cwd: alpha})
	h.settleTabs()
	s := h.app.sessions
	tab := s.active
	if len(s.list) != 2 || tab == h.app || tab.project == nil || !sameProjectRoot(alpha, tab.project.root) {
		t.Fatalf("%d tabs, active on %v, want a new tab on %s", len(s.list), tab.project, alpha)
	}
	if got := startedSessions(t, kernel); len(got) != 0 {
		t.Fatalf("starts = %v before the new tab configured its agents", got)
	}
	if tab.pendingResume.resume.SessionID != "recorded-2" {
		t.Fatalf("pending = %+v, want recorded-2 kept until the agents are configured", tab.pendingResume)
	}

	configureAIWindowAgents(tab)
	h.settleTabs()
	if got := startedSessions(t, kernel); len(got) != 1 || got[0] != [2]string{tab.project.root, "recorded-2"} {
		t.Fatalf("starts = %v, want recorded-2 resumed in %s", got, alpha)
	}
	if tab.pendingResume.resume.SessionID != "" {
		t.Fatalf("pending = %+v after the resume", tab.pendingResume)
	}
	if !tab.chrome.isOpen(catalogIndex[itemAgents]) {
		t.Fatal("the new tab did not show the Agent tool window the session resumed in")
	}
}

// With no project open the folder opens in this tab, where the session then resumes.
func TestAIWindowOpensTheSessionsFolderHereWithNoProject(t *testing.T) {
	h, kernel, _, alpha, _ := aiWindowHarness(t)
	configureAIWindowAgents(h.app)

	h.app.resumeFromAIWindow(aiwindow.Resume{PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "recorded-3", Cwd: alpha})
	h.settleTabs()
	if len(h.app.sessions.list) != 1 || h.app.project == nil || !sameProjectRoot(alpha, h.app.project.root) {
		t.Fatalf("%d tabs, project %v, want %s opened here", len(h.app.sessions.list), h.app.project, alpha)
	}
	if got := startedSessions(t, kernel); len(got) != 1 || got[0] != [2]string{h.app.project.root, "recorded-3"} {
		t.Fatalf("starts = %v, want recorded-3 resumed in %s", got, alpha)
	}
}

// A pending resume is dropped when the tab opens another folder, and a session with no folder
// needs a project to resume in.
func TestAIWindowDropsAResumeForAnotherFolderAndNeedsAProject(t *testing.T) {
	h, kernel, _, alpha, beta := aiWindowHarness(t)
	configureAIWindowAgents(h.app)

	h.app.resumeFromAIWindow(aiwindow.Resume{PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "recorded-4"})
	h.settleTabs()
	if h.app.project != nil || h.app.notice != i18n.Shared(h.app.language(), "desktop.agents.noProject") {
		t.Fatalf("project %v, notice %q, want the session refused for want of a project", h.app.project, h.app.notice)
	}

	h.app.pendingResume = pendingAgentResume{resume: aiwindow.Resume{PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "recorded-5", Cwd: alpha}}
	h.open(beta)
	if h.app.pendingResume.resume.SessionID != "" {
		t.Fatalf("pending = %+v after %s opened", h.app.pendingResume, beta)
	}
	if got := startedSessions(t, kernel); len(got) != 0 {
		t.Fatalf("starts = %v, want none", got)
	}
}

// The settings menu, the agents' more menu and the command palette open the AI management window
// on the page the last one was left on.
func TestAIWindowOpensFromTheMenusAndThePalette(t *testing.T) {
	h, _, logs, alpha, _ := aiWindowHarness(t)
	h.open(alpha)
	configureAIWindowAgents(h.app)
	var pages []aiwindow.Page
	h.app.aiWindowOpen = func(page aiwindow.Page) error {
		pages = append(pages, page)
		return nil
	}
	label := i18n.Shared(h.app.language(), "desktop.agents.manage")

	h.openGearMenu()
	item := center(h.hitLabeled(label))
	if err := h.driver.Click(item.X, item.Y); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(pages) != 1 || pages[0] != aiwindow.PageLast {
		t.Fatalf("pages = %v after the settings menu, want the page the last window was left on", pages)
	}

	for _, c := range h.app.commands() {
		if c.id == "agents.manage" {
			h.app.startCommand(c, surfacePalette)
		}
	}
	h.settle()
	if len(pages) != 2 || pages[1] != aiwindow.PageLast {
		t.Fatalf("pages = %v after the palette, want the page the last window was left on", pages)
	}
	if n := logs.actionCount("agents.manage"); n != 1 {
		t.Fatalf("agents.manage logged %d times from the menu, want once", n)
	}
	if n := logs.actionCount("command.agents.manage"); n != 1 {
		t.Fatalf("command.agents.manage logged %d times, want once", n)
	}
}

// A window that cannot open says so and logs the failure.
func TestAIWindowSaysWhenItCannotOpen(t *testing.T) {
	h, _, _, alpha, _ := aiWindowHarness(t)
	h.open(alpha)
	h.app.aiWindowOpen = func(aiwindow.Page) error { return errors.New("no window") }
	h.app.openAIWindow(aiwindow.PageLibrary)
	h.settle()
	want := i18n.SharedFormat(h.app.language(), "desktop.agents.manageFailed", map[string]string{"error": "no window"})
	if h.app.notice != want {
		t.Fatalf("notice = %q, want %q", h.app.notice, want)
	}
}

// The agent library the AI management window edits lives beside the preferences: saving a
// server and importing a skill while the client runs from its installed package writes only
// there, and the package keeps every byte.
func TestAgentLibraryLeavesInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	preferences, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	config, err := (&App{store: preferences}).agentLibraryConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, config.Directory)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Core saves the library only for the user's own action.
	ctx = core.WithOrigin(ctx, core.Origin{Operation: core.NewOperation(), Trigger: "aiWindow.library.mcpServers.save"})
	library := agents.NewClient(core.NewClient())
	if err := library.ConfigureLibrary(ctx, config); err != nil {
		t.Fatal(err)
	}
	view, err := library.ReadLibrary(ctx, agents.LibraryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	server := agents.LibraryServer{Name: "docs", Transport: "stdio", Command: "docs-mcp", Args: []string{"--stdio"}}
	saved := agents.Library{
		MCPServers:   []agents.LibraryServer{server},
		Hooks:        []agents.LibraryHook{},
		Instructions: agents.LibraryInstructions{Sets: []agents.InstructionSet{}, Agents: map[string]agents.AgentInstructions{}},
	}
	if _, err := library.SaveLibrary(ctx, view.Revision, saved); err != nil {
		t.Fatal(err)
	}
	skill := filepath.Join(t.TempDir(), "demo")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: demo-skill\ndescription: Checks the sample project.\n---\nBody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := library.ImportSkill(ctx, agents.SkillImport{Directory: skill}); err != nil {
		t.Fatal(err)
	}
	view, err = library.ReadLibrary(ctx, agents.LibraryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Library.MCPServers) != 1 || len(view.Skills) != 1 || view.Skills[0].Name != "demo-skill" {
		t.Fatalf("library = %+v, skills = %+v", view.Library, view.Skills)
	}
	written := 0
	if err := filepath.WalkDir(config.Directory, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		installedpackagetest.Outside(t, path)
		written++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if written < 3 {
		t.Fatalf("the library holds %d entries, want its directory, the library file and the skill", written)
	}
}

// The usage settings and rate-limit history Core keeps for the AI management window live beside the
// preferences, and the session record cache under the cache directory: configuring them and saving
// a usage setting while the client runs from its installed package writes only there, and the
// package keeps every byte.
func TestAgentUsageDataLeavesInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	preferences, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	config, err := (&App{store: preferences}).agentRecordsConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, config.CacheDirectory)
	installedpackagetest.Outside(t, config.DataDirectory)
	if config.PricesFile == "" {
		t.Fatalf("expected agentRecordsConfig to populate PricesFile")
	}
	installedpackagetest.Outside(t, config.PricesFile)
	if filepath.Dir(config.DataDirectory) != preferences.Dir() {
		t.Fatalf("usage data directory %q, want one beside the preferences in %q", config.DataDirectory, preferences.Dir())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := core.NewClient()
	configured, err := agents.NewClient(client).ConfigureRecords(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	if configured.PricedModels == 0 {
		t.Fatalf("expected Core to load bundled models.dev prices, got PricedModels=0 (pricesError=%q)", configured.PricesError)
	}
	// Core saves a usage setting only for the user's own action; US dollars need no rate.
	ctx = core.WithOrigin(ctx, core.Origin{Operation: core.NewOperation(), Trigger: "aiWindow.agentUsage.setCurrency"})
	if err := client.Execute(ctx, "agentUsage.setCurrency", map[string]any{"currency": nil}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(config.DataDirectory, "usage-settings.json")); err != nil {
		t.Fatalf("the usage settings were not saved in the data directory: %v", err)
	}
	for _, directory := range []string{config.DataDirectory, config.CacheDirectory} {
		if err := filepath.WalkDir(directory, func(path string, _ os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			installedpackagetest.Outside(t, path)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// The window publishes which agents' plugins can read their sessions, so the Sessions page asks
// for the consent of those not yet allowed, and does not ask for an agent that reads none.
func TestAIWindowPublishesWhichAgentsReadTheirSessions(t *testing.T) {
	h, _, _, alpha, _ := aiWindowHarness(t)
	h.open(alpha)
	h.app.applyAgentCatalog(agentCatalogResult{configured: agents.Configured{Agents: []agents.CatalogAgent{
		{PluginID: "dev.lithe.test.agent", AgentID: "allowed", DisplayName: "Allowed", ReadsSessions: true, MayReadSessions: true},
		{PluginID: "dev.lithe.test.agent", AgentID: "waiting", DisplayName: "Waiting", ReadsSessions: true},
		{PluginID: "dev.lithe.test.agent", AgentID: "none", DisplayName: "None"},
	}}})
	list := h.app.aiAgents.Load()
	if list == nil || len(*list) != 3 {
		t.Fatalf("agents = %+v, want the three configured", list)
	}
	allowed, waiting, none := (*list)[0], (*list)[1], (*list)[2]
	if !allowed.ReadsSessions || !allowed.MayReadSessions {
		t.Errorf("allowed = %+v, want an agent whose sessions are read", allowed)
	}
	if !waiting.ReadsSessions || waiting.MayReadSessions {
		t.Errorf("waiting = %+v, want an agent that reads sessions once the user allows it", waiting)
	}
	if none.ReadsSessions || none.MayReadSessions {
		t.Errorf("none = %+v, want an agent whose plugin reads no sessions", none)
	}
}

// View opens the recorded session in an editor tab of the tab that shows its folder, and shows
// that tab.
func TestAIWindowViewsASessionInTheTabOfItsFolder(t *testing.T) {
	h, _, logs, alpha, beta := aiWindowHarness(t)
	h.open(alpha)
	configureAIWindowAgents(h.app)
	h.app.sessions.openTab(beta)
	h.settleTabs()
	other := h.app.sessions.active
	if other == h.app {
		t.Fatal("the new tab is not shown")
	}

	other.viewFromAIWindow(aiwindow.View{Session: agents.RecordedSession{
		PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "recorded-1", Cwd: alpha,
	}})
	h.settleTabs()
	if h.app.sessions.active != h.app {
		t.Fatal("the tab of the session's folder was not shown")
	}
	if h.app.findSessionConversation("dev.lithe.test.agent", "sample", "recorded-1") == nil {
		t.Fatal("the session has no tab in the tab of its folder")
	}
	if logs.actionCount("agents.history.view") != 1 || logs.actionCount("agents.history.viewHit") != 0 {
		t.Fatalf("view logged %d times and viewHit %d, want 1 and 0", logs.actionCount("agents.history.view"), logs.actionCount("agents.history.viewHit"))
	}
}

// A hit opens the conversation at the words the search found, and a session whose folder no tab
// shows opens in the tab shown, without a new tab.
func TestAIWindowViewsASearchHitInTheTabShown(t *testing.T) {
	h, kernel, logs, alpha, beta := aiWindowHarness(t)
	h.open(alpha)
	configureAIWindowAgents(h.app)

	hit := agents.SearchHit{
		Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "recorded-2",
		Path: filepath.Join(beta, "recorded-2.jsonl"), Range: agents.ByteRange{Start: 100, End: 140}, ReadBytes: 400,
	}
	h.app.viewFromAIWindow(aiwindow.View{Session: agents.RecordedSession{
		PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "recorded-2", Cwd: beta,
	}, Hit: &hit})
	h.settleTabs()
	if len(h.app.sessions.list) != 1 {
		t.Fatalf("%d tabs, want the conversation shown in the tab that is open", len(h.app.sessions.list))
	}
	if h.app.findSessionConversation("dev.lithe.test.agent", "sample", "recorded-2") == nil {
		t.Fatal("the hit's session has no tab")
	}
	if logs.actionCount("agents.history.viewHit") != 1 || logs.actionCount("agents.history.view") != 0 {
		t.Fatalf("viewHit logged %d times and view %d, want 1 and 0", logs.actionCount("agents.history.viewHit"), logs.actionCount("agents.history.view"))
	}
	// A callback in the last frame of settleTabs can start the page read.
	h.await("the conversation page requested for the search hit", func() bool {
		return kernel.count("agentSessions.page") > 0
	})
}

// With no project there is no tab to open the conversation in: the request is refused, and says so.
func TestAIWindowViewNeedsAProject(t *testing.T) {
	h, _, logs, alpha, _ := aiWindowHarness(t)
	configureAIWindowAgents(h.app)

	h.app.viewFromAIWindow(aiwindow.View{Session: agents.RecordedSession{
		PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "recorded-3", Cwd: alpha,
	}})
	h.settleTabs()
	if h.app.project != nil || h.app.notice != i18n.Shared(h.app.language(), "desktop.aiWindow.sessions.viewNeedsProject") {
		t.Fatalf("project %v, notice %q, want the view refused for want of a project", h.app.project, h.app.notice)
	}
	if logs.actionCount("agents.history.view") != 0 {
		t.Fatal("a view with no project opened a conversation")
	}
}

// The consent card's button opens the settings page of the agents in the tab shown.
func TestAIWindowOpensTheSettingsWhereSessionsAreAllowed(t *testing.T) {
	h, _, logs, alpha, _ := aiWindowHarness(t)
	h.open(alpha)
	h.app.openSessionSettingsFromAIWindow()
	if n := logs.actionCount("settings.open"); n != 1 {
		t.Fatalf("settings.open logged %d times, want once", n)
	}
}

type coldUsageCore struct {
	mu      sync.Mutex
	started map[string]bool
	calls   []string
	origins map[string][]core.Origin
}

func (c *coldUsageCore) Execute(ctx context.Context, command string, args, result any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.calls = append(c.calls, command)
	if origin := core.OriginOf(ctx); origin != (core.Origin{}) {
		if c.origins == nil {
			c.origins = map[string][]core.Origin{}
		}
		c.origins[command] = append(c.origins[command], origin)
	}
	c.mu.Unlock()

	switch command {
	case "agentSessions.sync":
		if result != nil {
			return json.Unmarshal([]byte(`{"filesRead":0,"filesUnchanged":2}`), result)
		}
		return nil
	case "agentUsage.refreshRateLimits":
		var req struct {
			PluginID string `json:"pluginID"`
			AgentID  string `json:"agentID"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return err
		}
		key := req.PluginID + "/" + req.AgentID
		c.mu.Lock()
		running := c.started[key]
		c.mu.Unlock()
		if !running {
			return &core.Error{
				Command: command,
				Code:    core.CodeInvalidRequest,
				Message: "The agent plugin's backend is not running.",
				Details: "agentUsage.backendUnavailable",
			}
		}
		if result != nil {
			return json.Unmarshal([]byte(`{"rateLimits":{"atMs":1700000000000,"plan":"Pro","windows":[{"name":"5h","usedPercent":25}]}}`), result)
		}
		return nil
	case "agentUsage.refreshExchangeRates":
		var req struct {
			PluginID string `json:"pluginID"`
			AgentID  string `json:"agentID"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return err
		}
		key := req.PluginID + "/" + req.AgentID
		c.mu.Lock()
		running := c.started[key]
		c.mu.Unlock()
		if !running {
			return &core.Error{
				Command: command,
				Code:    core.CodeInvalidRequest,
				Message: "The agent plugin's backend is not running.",
				Details: "agentUsage.backendUnavailable",
			}
		}
		if result != nil {
			return json.Unmarshal([]byte(`{"exchangeRates":[{"currency":"EUR","perUSD":0.92,"atMs":1700000000000}]}`), result)
		}
		return nil
	case "agentSessions.export":
		var req struct {
			Agent string `json:"agent"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return err
		}
		c.mu.Lock()
		running := c.started[req.Agent]
		c.mu.Unlock()
		if !running {
			return &core.Error{
				Command: command,
				Code:    core.CodeInvalidRequest,
				Message: "The agent plugin's backend is not running.",
				Details: "agentSessions.backendUnavailable",
			}
		}
		if result != nil {
			return json.Unmarshal([]byte(`{"markdown":"# Session","messages":1}`), result)
		}
		return nil
	default:
		return nil
	}
}

// When session sync leaves a consented agent's plugin backend stopped (unchanged session index),
// Usage's allowance refresh and exchange-rate refresh (and session export) activate only the
// target agent's backend on demand and retry with the original user-action origin intact.
func TestAIWindowUsageActionsStartColdBackendOnDemandAndPreserveOrigin(t *testing.T) {
	coreMock := &coldUsageCore{started: map[string]bool{}}
	client := agents.NewClient(coreMock)
	var started []string
	source := aiWindowSource{
		Source: client,
		ensure: func(_ context.Context, pluginID, agentID string) error {
			key := pluginID + "/" + agentID
			started = append(started, key)
			coreMock.mu.Lock()
			coreMock.started[key] = true
			coreMock.mu.Unlock()
			return nil
		},
	}

	// Unchanged session index syncs without starting any backend.
	catalog := []agents.CatalogAgent{
		{PluginID: "dev.lithe.allowance", AgentID: "alpha", ReadsSessions: true, MayReadSessions: true},
		{PluginID: "dev.lithe.rates", AgentID: "beta", ReadsSessions: true, MayReadSessions: true},
		{PluginID: "dev.lithe.other", AgentID: "idle", ReadsSessions: true, MayReadSessions: true},
	}
	ensurer := &funcBackendEnsurer{fn: source.ensure}
	if changed, failures := syncSessionSourcesWithEnsurer(t.Context(), client, ensurer, catalog); changed || errors.Join(failures...) != nil {
		t.Fatalf("syncSessionSourcesWithEnsurer = changed %v failures %v, want false/nil", changed, failures)
	}
	if len(started) != 0 {
		t.Fatalf("unchanged session sync started backends %v, want none", started)
	}

	// Allowance refresh activates only alpha and preserves user-action origin on retry.
	allowanceOrigin := core.Origin{Operation: "op-allowance", Trigger: "aiWindow.allowance.refresh"}
	allowanceCtx := core.WithOrigin(t.Context(), allowanceOrigin)
	snap, err := source.RefreshRateLimits(allowanceCtx, "dev.lithe.allowance", "alpha")
	if err != nil {
		t.Fatalf("RefreshRateLimits failed: %v", err)
	}
	if snap.Plan != "Pro" || len(snap.Windows) != 1 {
		t.Fatalf("RefreshRateLimits = %+v, want Pro plan with 1 window", snap)
	}
	if want := []string{"dev.lithe.allowance/alpha"}; !slices.Equal(started, want) {
		t.Fatalf("started after allowance refresh = %v, want %v", started, want)
	}
	if origins := coreMock.origins["agentUsage.refreshRateLimits"]; len(origins) != 2 || origins[1] != allowanceOrigin {
		t.Fatalf("allowance retry origins = %+v, want retry to preserve %+v", origins, allowanceOrigin)
	}

	// Exchange-rate refresh activates only beta and preserves user-action origin on retry.
	ratesOrigin := core.Origin{Operation: "op-rates", Trigger: "aiWindow.pricing.rates"}
	ratesCtx := core.WithOrigin(t.Context(), ratesOrigin)
	rates, err := source.RefreshExchangeRates(ratesCtx, "dev.lithe.rates", "beta", []string{"EUR"})
	if err != nil {
		t.Fatalf("RefreshExchangeRates failed: %v", err)
	}
	if len(rates) != 1 || rates[0].Currency != "EUR" {
		t.Fatalf("RefreshExchangeRates = %+v, want EUR rate", rates)
	}
	if want := []string{"dev.lithe.allowance/alpha", "dev.lithe.rates/beta"}; !slices.Equal(started, want) {
		t.Fatalf("started after exchange-rate refresh = %v, want %v", started, want)
	}
	if origins := coreMock.origins["agentUsage.refreshExchangeRates"]; len(origins) != 2 || origins[1] != ratesOrigin {
		t.Fatalf("exchange-rate retry origins = %+v, want retry to preserve %+v", origins, ratesOrigin)
	}

	// Export activates only the target agent when its backend is stopped.
	exported, err := source.Export(t.Context(), agents.ExportQuery{Agent: "dev.lithe.other/idle", SessionID: "s1"})
	if err != nil {
		t.Fatalf("Export failed: %v", err)
	}
	if exported.Markdown != "# Session" {
		t.Fatalf("Export = %+v, want markdown", exported)
	}
	if want := []string{"dev.lithe.allowance/alpha", "dev.lithe.rates/beta", "dev.lithe.other/idle"}; !slices.Equal(started, want) {
		t.Fatalf("started after export = %v, want %v", started, want)
	}

	// When backend activation fails, the original backendUnavailable refusal is preserved.
	failing := aiWindowSource{
		Source: client,
		ensure: func(context.Context, string, string) error { return errors.New("not activating") },
	}
	_, err = failing.RefreshRateLimits(allowanceCtx, "dev.lithe.never", "cold")
	if !isAgentUsageBackendUnavailable(err) {
		t.Fatalf("RefreshRateLimits failure = %v, want agentUsage.backendUnavailable", err)
	}
}
