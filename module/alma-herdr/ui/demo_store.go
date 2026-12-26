package ui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"alma-herdr/core"
	"alma-herdr/transcript"
)

// DemoStore is a rich, live-interactive in-memory core.Backend pre-populated
// with realistic sessions for all 5 supported CLIs (claude, codex, agy, pi, omp)
// across three workspaces (alma, herdr, website), matching Alma Herdr's light
// and dark showcase aesthetic.
type DemoStore struct {
	mu          sync.RWMutex
	workspaces  []core.Workspace
	sessions    []core.Session
	archived    map[string]bool
	removed     map[string]bool
	chats       map[string][]core.ChatItem
	terminals   map[string]core.TerminalSnapshot
	scrolledOff map[string][][]core.TerminalCell // the lines above them
	subscribers map[int]func(core.SnapshotEvent)
	nextSubID   int
	nextSeq     int
	now         time.Time
}

// NewDemoStore builds a fresh 5-agent DemoStore ready for interactive use and tests.
func NewDemoStore() *DemoStore {
	base := time.Date(2026, 4, 15, 22, 42, 0, 0, time.Local)
	d := &DemoStore{
		archived:    make(map[string]bool),
		removed:     make(map[string]bool),
		chats:       make(map[string][]core.ChatItem),
		terminals:   make(map[string]core.TerminalSnapshot),
		scrolledOff: make(map[string][][]core.TerminalCell),
		subscribers: make(map[int]func(core.SnapshotEvent)),
		nextSeq:     100,
		now:         base,
	}
	d.seed(base)
	for i := range d.sessions {
		d.sessions[i].SessionID = d.sessions[i].ID
	}
	return d
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func (d *DemoStore) seed(now time.Time) {
	d.workspaces = []core.Workspace{
		{ID: "ws-alma", Label: "alma", Folder: "/Users/me/code/alma", GitRepo: true, GitBranch: "relay-backoff"},
		{ID: "ws-herdr", Label: "herdr", Folder: "/Users/me/code/herdr", GitRepo: true, GitBranch: "feat/settings-go"},
		{ID: "ws-website", Label: "website", Folder: "/Users/me/code/website", GitRepo: true, GitBranch: "hero-pipeline"},
	}

	// 1. Claude Code (Blocked / Needs input) — mirrors Alma Herdr's hero view.
	bashCmd := "pnpm exec vitest run electron/relay/client.test.ts\nRun the relay client tests"
	d.sessions = append(d.sessions, core.Session{
		ID:             "s-claude-relay",
		WorkspaceID:    "ws-alma",
		Title:          "Relay backoff",
		Agent:          core.AgentClaude,
		Status:         core.StatusBlocked,
		BlockedKind:    core.BlockedApprove,
		Cwd:            "/Users/me/code/alma",
		GitBranch:      "relay-backoff",
		PermissionMode: core.PermissionAsk,
		LastActive:     now.Add(-2 * time.Minute),
		Landed:         &core.Landed{State: core.LandedDirty, Branch: "relay-backoff", Base: "main", Changes: 2},
		TurnStartedAt:  now.Add(-4 * time.Minute),
		Settings: core.AgentSettings{
			Model:          "claude-opus-4-5",
			Effort:         "medium",
			Cwd:            "/Users/me/code/alma",
			GitBranch:      "relay-backoff",
			PermissionMode: core.PermissionAsk,
			ContextTokens:  48200,
			ContextWindow:  200000,
		},
		PendingPrompt: &core.PendingPrompt{
			Agent:    core.AgentClaude,
			Question: strPtr("Do you want to proceed?"),
			Context: &core.PromptContext{
				Title:    "Bash command",
				Command:  strPtr(bashCmd),
				FromCall: true,
			},
			Options: []core.PromptOption{
				{Number: "1", Label: "Yes", Selected: true},
				{Number: "2", Label: "Yes, and don't ask again for pnpm exec vitest commands in /Users/me/code/alma"},
				{Number: "3", Label: "No, and tell Claude what to do differently (esc)"},
			},
			Cursor: 0,
			Cancel: true,
			Hints:  strPtr("↑/↓ move · 1-3 pick · Enter confirm · Esc cancel"),
		},
	})
	d.chats["s-claude-relay"] = []core.ChatItem{
		{
			ID:   "c1-u1",
			Kind: core.ItemUser,
			Text: "The relay client drops the connection when the laptop sleeps and never comes back. Add reconnect with exponential backoff, and a test for it.",
			Time: now.Add(-7 * time.Minute),
		},
		{
			ID:   "c1-th1",
			Kind: core.ItemThinking,
			Text: "Let me inspect `electron/relay/client.ts` and search for existing `close` handlers so the reconnect loop does not conflict with explicit app shutdown.",
			Time: now.Add(-6*time.Minute - 40*time.Second),
		},
		{
			ID:   "c1-t1",
			Kind: core.ItemTool,
			Time: now.Add(-6*time.Minute - 20*time.Second),
			Tool: &core.ToolCall{
				ID:       "tc-c1-read",
				Name:     "Read",
				Summary:  "electron/relay/client.ts",
				FilePath: "electron/relay/client.ts",
				Fields: []core.ToolField{
					{Key: "file_path", Value: "electron/relay/client.ts", Mono: true},
					{Key: "lines", Value: "1–184", Mono: true},
				},
				Result:     "export class RelayClient {\n  private ws: WebSocket | null = null;\n  handleClose() { this.ws = null; }\n}",
				HasResult:  true,
				Done:       true,
				StartedAt:  now.Add(-6*time.Minute - 20*time.Second),
				FinishedAt: now.Add(-6*time.Minute - 12*time.Second),
			},
		},
		{
			ID:   "c1-t2",
			Kind: core.ItemTool,
			Time: now.Add(-6*time.Minute - 10*time.Second),
			Tool: &core.ToolCall{
				ID:      "tc-c1-grep",
				Name:    "Grep",
				Summary: "handleClose in electron/relay/",
				Fields: []core.ToolField{
					{Key: "pattern", Value: "handleClose|reconnect", Mono: true},
					{Key: "path", Value: "electron/relay/", Mono: true},
				},
				Result:     "electron/relay/client.ts:88: this.ws.on('close', () => this.handleClose())",
				HasResult:  true,
				Done:       true,
				StartedAt:  now.Add(-6*time.Minute - 10*time.Second),
				FinishedAt: now.Add(-2*time.Minute - 10*time.Second),
			},
		},
		{
			ID:   "c1-a1",
			Kind: core.ItemAssistant,
			Text: "Found it: the client handles `close` by clearing its state, and nothing ever opens a new socket. The plan:\n\n- `reconnect()` retries with capped exponential backoff — 1s doubling up to 30s, with jitter\n- a socket that opens resets the delay\n- `close()` called by the app still stops for good",
			Time: now.Add(-2 * time.Minute),
		},
		{
			ID:   "c1-t3",
			Kind: core.ItemTool,
			Time: now.Add(-1*time.Minute - 45*time.Second),
			Tool: &core.ToolCall{
				ID:       "tc-c1-edit1",
				Name:     "Edit",
				Summary:  "electron/relay/client.ts",
				FilePath: "electron/relay/client.ts",
				Diff: &core.ToolDiff{
					Path: "electron/relay/client.ts",
					OldString: `  private ws: WebSocket | null = null;
  private closed = false;

  private handleClose() {
    this.ws = null;
  }`,
					NewString: `  private ws: WebSocket | null = null;
  private closed = false;
  private attempt = 0;
  private timer: ReturnType<typeof setTimeout> | null = null;

  private handleClose() {
    this.ws = null;
    if (!this.closed) {
      this.scheduleReconnect();
    }
  }

  private scheduleReconnect() {
    const base = Math.min(1000 * 2 ** this.attempt, 30_000);
    const delay = Math.round(base * (0.8 + Math.random() * 0.4));
    this.attempt++;
    this.timer = setTimeout(() => this.connect(), delay);
  }`,
				},
				Done:       true,
				StartedAt:  now.Add(-1*time.Minute - 45*time.Second),
				FinishedAt: now.Add(-1*time.Minute - 30*time.Second),
			},
		},
		{
			ID:   "c1-t4",
			Kind: core.ItemTool,
			Time: now.Add(-1*time.Minute - 25*time.Second),
			Tool: &core.ToolCall{
				ID:       "tc-c1-edit2",
				Name:     "Edit",
				Summary:  "electron/relay/client.test.ts",
				FilePath: "electron/relay/client.test.ts",
				Diff: &core.ToolDiff{
					Path: "electron/relay/client.test.ts",
					OldString: `  it("disconnects cleanly", () => {
    client.close();
    expect(client.connected).toBe(false);
  });`,
					NewString: `  it("reconnects with capped backoff after sleep drops", async () => {
    for (let i = 0; i < 3; i++) {
      socket.emitClose();
      await vi.advanceTimersByTimeAsync(1000 * 2 ** i * 1.3);
    }
    expect(connectSpy).toHaveBeenCalledTimes(4);
    client.close();
    expect(client.connected).toBe(false);
  });`,
				},
				Done:       true,
				StartedAt:  now.Add(-1*time.Minute - 25*time.Second),
				FinishedAt: now.Add(-1*time.Minute - 5*time.Second),
			},
		},
		{
			ID:   "c1-a2",
			Kind: core.ItemAssistant,
			Text: "The backoff is in, and the new test fakes a sleep by closing the socket three times in a row. Let me run the relay tests to make sure nothing else broke.",
			Time: now.Add(-1 * time.Minute),
		},
	}
	d.terminals["s-claude-relay"] = makeDemoTerminal(
		core.AgentClaude,
		"~/code/alma (relay-backoff)",
		[]string{
			"╭──────────────────────────────────────────────────────────────────────────────╮",
			"│ Claude Code · Opus 4.5 (medium effort) · ~/code/alma                        │",
			"╰──────────────────────────────────────────────────────────────────────────────╯",
			"",
			"● Edited electron/relay/client.ts (+14 -3)",
			"● Edited electron/relay/client.test.ts (+8 -2)",
			"",
			"  Bash command",
			"    pnpm exec vitest run electron/relay/client.test.ts",
			"    Run the relay client tests",
			"",
			"  Do you want to proceed?",
			"  ❯ 1. Yes",
			"    2. Yes, and don't ask again for pnpm exec vitest commands in /Users/me/code/alma",
			"    3. No, and tell Claude what to do differently (esc)",
		},
		12, 4,
	)

	// 2. Antigravity (agy) — Blocked / Needs input with multi-select checkboxes + free-text!
	d.sessions = append(d.sessions, core.Session{
		ID:             "s-agy-hero",
		WorkspaceID:    "ws-website",
		Title:          "Hero images",
		Agent:          core.AgentAgy,
		Status:         core.StatusBlocked,
		BlockedKind:    core.BlockedAsk,
		Cwd:            "/Users/me/code/website",
		GitBranch:      "hero-pipeline",
		PermissionMode: core.PermissionAsk,
		LastActive:     now.Add(-4 * time.Minute),
		TurnStartedAt:  now.Add(-5 * time.Minute),
		Settings: core.AgentSettings{
			Model:          "gemini-3-pro",
			Effort:         "high",
			Cwd:            "/Users/me/code/website",
			GitBranch:      "hero-pipeline",
			PermissionMode: core.PermissionAsk,
			ContextTokens:  31400,
			ContextWindow:  1000000,
		},
		PendingPrompt: &core.PendingPrompt{
			Agent:    core.AgentAgy,
			Header:   strPtr("Asset Formats"),
			Question: strPtr("Which image formats should the hero build script emit?"),
			Options: []core.PromptOption{
				{Number: "1", Label: "WebP (lossless @2x)", Checked: boolPtr(true), Selected: true, Detail: "Best fidelity for light & dark UI screenshots (~42 KB)"},
				{Number: "2", Label: "AVIF (q=68)", Checked: boolPtr(true), Detail: "Smallest transfer size for modern browsers"},
				{Number: "3", Label: "PNG fallback", Checked: boolPtr(false), Detail: "Keep uncompressed PNG for OG cards & docs"},
				{Number: "4", Label: "Type something", Checked: boolPtr(false)},
			},
			Submit:       &core.PromptSubmit{Label: "Submit selection", Row: 4},
			Cursor:       0,
			Cancel:       true,
			SpaceToggles: true,
			Hints:        strPtr("Space toggle · ↑/↓ move · Enter submit · Esc cancel"),
		},
	})
	d.chats["s-agy-hero"] = []core.ChatItem{
		{
			ID:   "a2-u1",
			Kind: core.ItemUser,
			Text: "Audit the hero screenshots in `assets/site/` and wire an automated Retina resize + compression step.",
			Time: now.Add(-9 * time.Minute),
		},
		{
			ID:   "a2-t1",
			Kind: core.ItemTool,
			Time: now.Add(-8 * time.Minute),
			Tool: &core.ToolCall{
				ID:       "tc-agy-read",
				Name:     "read_file",
				Summary:  "scripts/build-assets.mjs",
				FilePath: "scripts/build-assets.mjs",
				Fields: []core.ToolField{
					{Key: "path", Value: "scripts/build-assets.mjs", Mono: true},
				},
				Result:     "import sharp from 'sharp';\n// Currently copies raw PNGs directly into dist/",
				HasResult:  true,
				Done:       true,
				StartedAt:  now.Add(-8 * time.Minute),
				FinishedAt: now.Add(-7*time.Minute - 42*time.Second),
			},
		},
		{
			ID:   "a2-t2",
			Kind: core.ItemTool,
			Time: now.Add(-7*time.Minute - 40*time.Second),
			Tool: &core.ToolCall{
				ID:         "tc-agy-cmd",
				Name:       "run_command",
				Summary:    "du -sh assets/site/*.webp",
				Command:    "du -sh assets/site/*.webp",
				Result:     "68K  assets/site/desk-herdr-light.webp\n64K  assets/site/desk-herdr-dark.webp",
				HasResult:  true,
				Done:       true,
				StartedAt:  now.Add(-7*time.Minute - 40*time.Second),
				FinishedAt: now.Add(-7*time.Minute - 15*time.Second),
			},
		},
		{
			ID:   "a2-a1",
			Kind: core.ItemAssistant,
			Text: "Both `desk-herdr-light.webp` and `desk-herdr-dark.webp` are already compact (`~65 KB` each), while the source PNGs are `1.4 MB`. Before I update `scripts/build-assets.mjs`, confirm which output formats you want generated on build.",
			Time: now.Add(-4 * time.Minute),
		},
	}
	d.terminals["s-agy-hero"] = makeDemoTerminal(
		core.AgentAgy,
		"~/code/website (hero-pipeline)",
		[]string{
			"agy · Antigravity CLI · gemini-3-pro (high effort)",
			"──────────────────────────────────────────────────────────────────────────────",
			"Asset Formats — Which image formats should the hero build script emit?",
			"  ❯ [x] 1. WebP (lossless @2x)",
			"    [x] 2. AVIF (q=68)",
			"    [ ] 3. PNG fallback",
			"    [ ] 4. Type something",
			"",
			"  [ Submit selection ]",
			"  Space toggle · Enter submit · Esc cancel",
		},
		3, 4,
	)

	// 3. Codex CLI (Working) — live Working Capsule + Stop button + Go diff!
	d.sessions = append(d.sessions, core.Session{
		ID:             "s-codex-settings",
		WorkspaceID:    "ws-herdr",
		Title:          "Settings store in Go",
		Agent:          core.AgentCodex,
		Status:         core.StatusWorking,
		Cwd:            "/Users/me/code/herdr",
		GitBranch:      "feat/settings-go",
		PermissionMode: core.PermissionAuto,
		LastActive:     now.Add(-15 * time.Second),
		Landed:         &core.Landed{State: core.LandedDirty, Branch: "feat/settings-go", Base: "main", Changes: 5},
		TurnStartedAt:  now.Add(-1*time.Minute - 24*time.Second),
		Activity:       "Running go test -race ./internal/settings/...",
		StatusLine: core.StatusLine{
			Working: true,
			Text:    "Running go test -race ./internal/settings/...",
			Elapsed: 84 * time.Second,
			Model:   "gpt-5.3-codex",
		},
		Settings: core.AgentSettings{
			Model:          "gpt-5.3-codex",
			Effort:         "high",
			Cwd:            "/Users/me/code/herdr",
			GitBranch:      "feat/settings-go",
			PermissionMode: core.PermissionAuto,
			ContextTokens:  64800,
			ContextWindow:  256000,
		},
	})
	d.chats["s-codex-settings"] = []core.ChatItem{
		{
			ID:   "cx-u1",
			Kind: core.ItemUser,
			Text: "Migrate the workspace settings store from JSON polling to atomic temp-file swap in Go with race-tested concurrent readers.",
			Time: now.Add(-3 * time.Minute),
		},
		{
			ID:   "cx-t1",
			Kind: core.ItemTool,
			Time: now.Add(-2*time.Minute - 20*time.Second),
			Tool: &core.ToolCall{
				ID:       "tc-cx-patch",
				Name:     "apply_patch",
				Summary:  "internal/settings/store.go",
				FilePath: "internal/settings/store.go",
				Diff: &core.ToolDiff{
					Path: "internal/settings/store.go",
					OldString: `func (s *Store) Save(cfg Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o600)
}`,
					NewString: `func (s *Store) Save(cfg Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}`,
				},
				Done:       true,
				StartedAt:  now.Add(-2*time.Minute - 20*time.Second),
				FinishedAt: now.Add(-2*time.Minute - 5*time.Second),
			},
		},
		{
			ID:   "cx-a1",
			Kind: core.ItemAssistant,
			Text: "Replaced direct writes with mutex-guarded temp-file rename in `internal/settings/store.go`:\n\n```go\nfunc (s *Store) Save(cfg Config) error {\n\ts.mu.Lock()\n\tdefer s.mu.Unlock()\n\t// atomic write + rename prevents partial reads\n\treturn atomicWrite(s.path, cfg)\n}\n```\n\nNow running the race detector across concurrent reader/writer stress tests.",
			Time: now.Add(-90 * time.Second),
		},
		{
			ID:   "cx-t2",
			Kind: core.ItemTool,
			Time: now.Add(-45 * time.Second),
			Tool: &core.ToolCall{
				ID:        "tc-cx-exec",
				Name:      "exec_command",
				Summary:   "go test -race -count=5 ./internal/settings/...",
				Command:   "go test -race -count=5 ./internal/settings/...",
				Done:      false,
				StartedAt: now.Add(-45 * time.Second),
			},
		},
	}
	d.terminals["s-codex-settings"] = makeDemoTerminal(
		core.AgentCodex,
		"~/code/herdr (feat/settings-go)",
		[]string{
			"codex · gpt-5.3-codex · auto mode",
			"──────────────────────────────────────────────────────────────────────────────",
			"• apply_patch internal/settings/store.go",
			"• exec_command: go test -race -count=5 ./internal/settings/...",
			"  === RUN   TestStoreConcurrentReadWrite",
			"  --- PASS: TestStoreConcurrentReadWrite (0.18s)",
			"  === RUN   TestStoreAtomicCrashRecovery",
			"  ⠋ Running...",
		},
		7, 14,
	)
	packages := []string{"diff", "herdr", "hosts", "notes", "relay", "settings", "snapshot", "terminal"}
	earlier := []string{
		"› Move the settings store to Go and keep the file format.",
		"",
		"• I'll read the current store first, then write the Go one next to it.",
		"• exec_command: rg --files internal | head -60",
	}
	for i := range 48 {
		earlier = append(earlier, fmt.Sprintf("  internal/%s/%s_%02d.go", packages[i%len(packages)], packages[i%len(packages)], i/len(packages)))
	}
	earlier = append(earlier, "• exec_command: go test ./internal/...")
	for i, name := range packages {
		earlier = append(earlier, fmt.Sprintf("  --- PASS: %-12s (0.%02ds)", name, 7+i*5))
	}
	d.scrollOff("s-codex-settings", append(earlier, "", "• The old tests pass. Writing the store now.", ""))

	// 4. pi agent (Working) — Faster snapshot diff
	d.sessions = append(d.sessions, core.Session{
		ID:             "s-pi-diff",
		WorkspaceID:    "ws-herdr",
		Title:          "Faster snapshot diff",
		Agent:          core.AgentPi,
		Status:         core.StatusWorking,
		Cwd:            "/Users/me/code/herdr",
		GitBranch:      "perf/diff-alloc",
		PermissionMode: core.PermissionAsk,
		LastActive:     now.Add(-40 * time.Second),
		TurnStartedAt:  now.Add(-52 * time.Second),
		Activity:       "Benchmarking Myers diff allocation budget",
		StatusLine: core.StatusLine{
			Working: true,
			Text:    "Benchmarking Myers diff allocation budget",
			Elapsed: 52 * time.Second,
			Model:   "claude-sonnet-4-5",
		},
		Settings: core.AgentSettings{
			Model:          "claude-sonnet-4-5",
			Effort:         "auto",
			Cwd:            "/Users/me/code/herdr",
			GitBranch:      "perf/diff-alloc",
			PermissionMode: core.PermissionAsk,
			ContextTokens:  22100,
			ContextWindow:  200000,
		},
	})
	d.chats["s-pi-diff"] = []core.ChatItem{
		{
			ID:   "pi-u1",
			Kind: core.ItemUser,
			Text: "Profile `DiffSnapshots` and eliminate per-frame slice allocations when panes haven't moved.",
			Time: now.Add(-2 * time.Minute),
		},
		{
			ID:   "pi-th1",
			Kind: core.ItemThinking,
			Text: "Reusing a scratch buffer on the Differ struct avoids allocating the edit-script matrix on every snapshot tick.",
			Time: now.Add(-1*time.Minute - 35*time.Second),
		},
		{
			ID:   "pi-t1",
			Kind: core.ItemTool,
			Time: now.Add(-1*time.Minute - 10*time.Second),
			Tool: &core.ToolCall{
				ID:        "tc-pi-bash",
				Name:      "Bash",
				Summary:   "go test -bench=BenchmarkDiffSnapshots -benchmem ./internal/diff",
				Command:   "go test -bench=BenchmarkDiffSnapshots -benchmem ./internal/diff",
				Done:      false,
				StartedAt: now.Add(-1*time.Minute - 10*time.Second),
			},
		},
	}
	d.terminals["s-pi-diff"] = makeDemoTerminal(
		core.AgentPi,
		"~/code/herdr (perf/diff-alloc)",
		[]string{
			"pi · claude-sonnet-4-5 · ~/code/herdr",
			"──────────────────────────────────────────────────────────────────────────────",
			"$ go test -bench=BenchmarkDiffSnapshots -benchmem ./internal/diff",
			"BenchmarkDiffSnapshots_Steady-12   1482091   812 ns/op   0 B/op   0 allocs/op",
			"BenchmarkDiffSnapshots_Churn-12     312440  3840 ns/op  256 B/op  2 allocs/op",
		},
		4, 75,
	)

	// 5. omp (oh-my-pi) — Settled / Done (Unread with Morandi sage dot + frameless table + suggestion!)
	d.sessions = append(d.sessions, core.Session{
		ID:             "s-omp-hosts",
		WorkspaceID:    "ws-alma",
		Title:          "Hosts list refactor",
		Agent:          core.AgentOmp,
		Status:         core.StatusDone,
		Unread:         true,
		Cwd:            "/Users/me/code/alma",
		GitBranch:      "refactor/hosts",
		PermissionMode: core.PermissionBypass,
		LastActive:     now.Add(-9 * time.Minute),
		PullRequest:    &core.PullRequest{Number: 212, URL: "https://github.com/example/alma/pull/212", Title: "Refactor the hosts list", State: core.PROpen, Checks: core.ChecksFailed},
		Suggestion:     "Run the full integration suite and open a draft PR",
		Settings: core.AgentSettings{
			Model:          "claude-sonnet-4-5",
			Effort:         "medium",
			Cwd:            "/Users/me/code/alma",
			GitBranch:      "refactor/hosts",
			PermissionMode: core.PermissionBypass,
			ContextTokens:  39500,
			ContextWindow:  200000,
		},
	})
	d.chats["s-omp-hosts"] = []core.ChatItem{
		{
			ID:   "omp-u1",
			Kind: core.ItemUser,
			Text: "Consolidate local and SSH remote host entries behind a single immutable `HostRegistry` snapshot.",
			Time: now.Add(-16 * time.Minute),
		},
		{
			ID:   "omp-t1",
			Kind: core.ItemTool,
			Time: now.Add(-15 * time.Minute),
			Tool: &core.ToolCall{
				ID:       "tc-omp-read",
				Name:     "Read",
				Summary:  "internal/hosts/registry.go",
				FilePath: "internal/hosts/registry.go",
				Fields: []core.ToolField{
					{Key: "file_path", Value: "internal/hosts/registry.go", Mono: true},
				},
				Result:     "type HostRegistry struct { ... }",
				HasResult:  true,
				Done:       true,
				StartedAt:  now.Add(-15 * time.Minute),
				FinishedAt: now.Add(-14*time.Minute - 40*time.Second),
			},
		},
		{
			ID:   "omp-t2",
			Kind: core.ItemTool,
			Time: now.Add(-14 * time.Minute),
			Tool: &core.ToolCall{
				ID:       "tc-omp-edit",
				Name:     "Edit",
				Summary:  "internal/hosts/registry.go",
				FilePath: "internal/hosts/registry.go",
				Diff: &core.ToolDiff{
					Path: "internal/hosts/registry.go",
					OldString: `func (r *HostRegistry) List() []*Host {
	return r.hosts
}`,
					NewString: `func (r *HostRegistry) Snapshot() HostSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return HostSnapshot{Hosts: slices.Clone(r.hosts), Selected: r.selected}
}`,
				},
				Done:       true,
				StartedAt:  now.Add(-14 * time.Minute),
				FinishedAt: now.Add(-11 * time.Minute),
			},
		},
		{
			ID:   "omp-a1",
			Kind: core.ItemAssistant,
			Text: "Refactored `HostRegistry` so sidebar readers consume immutable value snapshots with zero lock contention.\n\n| Surface | Before | After |\n| --- | --- | --- |\n| Local host | Mutable slice | `HostSnapshot` value |\n| SSH tunnel | Separate map | Unified `Host` list |\n| Sidebar poll | 12 allocs/frame | 0 allocs/frame |\n\nAll 42 unit tests in `./internal/hosts/...` pass cleanly.",
			Time: now.Add(-9 * time.Minute),
		},
	}
	d.terminals["s-omp-hosts"] = makeDemoTerminal(
		core.AgentOmp,
		"~/code/alma (refactor/hosts)",
		[]string{
			"omp · oh-my-pi · claude-sonnet-4-5",
			"──────────────────────────────────────────────────────────────────────────────",
			"✓ Edited internal/hosts/registry.go",
			"✓ go test -race ./internal/hosts/... (42 passed in 0.41s)",
			"",
			"❯ _",
		},
		5, 2,
	)

	// 6. Settled Claude session in herdr ("0.6 release notes")
	d.sessions = append(d.sessions, core.Session{
		ID:             "s-claude-notes",
		WorkspaceID:    "ws-herdr",
		Title:          "0.6 release notes",
		Agent:          core.AgentClaude,
		Status:         core.StatusIdle,
		Cwd:            "/Users/me/code/herdr",
		GitBranch:      "release/0.6",
		PermissionMode: core.PermissionAsk,
		LastActive:     now.Add(-79 * time.Minute),
		Landed:         &core.Landed{State: core.LandedAhead, Branch: "release/0.6", Base: "main", Ahead: 1},
		PullRequest:    &core.PullRequest{Number: 5, URL: "https://github.com/example/herdr/pull/5", Title: "Release notes for 0.6", State: core.PRMerged},
		Settings: core.AgentSettings{
			Model:         "claude-opus-4-5",
			Effort:        "low",
			GitBranch:     "release/0.6",
			ContextTokens: 18400,
		},
	})
	d.chats["s-claude-notes"] = []core.ChatItem{
		{
			ID:   "cn-u1",
			Kind: core.ItemUser,
			Text: "Draft concise changelog bullets for v0.6 focusing on attention grouping and zero-hue Soft Dark mode.",
			Time: now.Add(-82 * time.Minute),
		},
		{
			ID:   "cn-a1",
			Kind: core.ItemAssistant,
			Text: "Here is the release summary for **v0.6**:\n\n- **Attention-first sidebar**: blocked sessions rise to *Needs you*, active turns dim under *Working*, and finished runs settle cleanly by workspace.\n- **Soft Dark palette**: lifted `#222226` canvas eases eye strain during long reading sessions.\n- **Frameless tool rail**: contiguous tool calls fold into one quiet line with line-numbered Morandi diffs on click.",
			Time: now.Add(-79 * time.Minute),
		},
	}
	d.terminals["s-claude-notes"] = makeDemoTerminal(
		core.AgentClaude,
		"~/code/herdr (release/0.6)",
		[]string{"Claude Code · release/0.6 · idle", "❯ "},
		1, 2,
	)

	// 7. Settled Codex session in website ("Flaky deploy check", Yesterday)
	d.sessions = append(d.sessions, core.Session{
		ID:             "s-codex-deploy",
		WorkspaceID:    "ws-website",
		Title:          "Flaky deploy check",
		Agent:          core.AgentCodex,
		Status:         core.StatusIdle,
		Cwd:            "/Users/me/code/website",
		GitBranch:      "fix/deploy-health",
		PermissionMode: core.PermissionAuto,
		LastActive:     now.Add(-26 * time.Hour),
		Settings: core.AgentSettings{
			Model:         "gpt-5.3-codex",
			Effort:        "medium",
			GitBranch:     "fix/deploy-health",
			ContextTokens: 14900,
		},
	})
	d.chats["s-codex-deploy"] = []core.ChatItem{
		{
			ID:   "cd-u1",
			Kind: core.ItemUser,
			Text: "Why did the preview deploy smoke check time out on cold edge workers?",
			Time: now.Add(-26*time.Hour - 4*time.Minute),
		},
		{
			ID:   "cd-a1",
			Kind: core.ItemAssistant,
			Text: "The health probe used a 2s timeout before the edge bundle finished warming. Raised the initial probe retry budget to 3 attempts with 1.5s backoff.",
			Time: now.Add(-26 * time.Hour),
		},
	}
	d.terminals["s-codex-deploy"] = makeDemoTerminal(
		core.AgentCodex,
		"~/code/website (fix/deploy-health)",
		[]string{"codex · fix/deploy-health · idle", "$ "},
		1, 2,
	)

	// 8. Older conversations, and two that were put away.
	for _, old := range []struct {
		id, workspace, title, branch, ask, answer string
		agent                                     core.AgentKind
		mode                                      string
		days                                      int
		archived                                  bool
	}{
		{"s-pi-icons", "ws-alma", "Icon export script", "icons", "Export the tray icons at 1x and 2x.", "`scripts/icons.sh` now writes both sizes into `build/`.", core.AgentPi, core.PermissionAsk, 4, false},
		{"s-claude-search", "ws-alma", "Search ranking", "search", "Rank exact title matches first.", "Exact titles now come before prefixes, and both before the text of a message.", core.AgentClaude, core.PermissionBypass, 31, false},
		{"s-codex-crash", "ws-herdr", "Crash on empty workspace", "fix/empty-workspace", "herdr crashes when a workspace has no panes.", "The layout divided by the number of panes. It returns early for an empty workspace now, with a test.", core.AgentCodex, core.PermissionAuto, 9, true},
		{"s-claude-docs", "ws-website", "Docs landing page", "docs", "Write a short landing page for the docs.", "The page has three parts: **install**, **first session** and **shortcuts**.", core.AgentClaude, core.PermissionAsk, 52, true},
	} {
		at := now.AddDate(0, 0, -old.days)
		d.sessions = append(d.sessions, core.Session{
			ID: old.id, SessionID: old.id, WorkspaceID: old.workspace, Title: old.title, Agent: old.agent, Status: core.StatusIdle,
			GitBranch: old.branch, PermissionMode: old.mode, LastActive: at,
		})
		d.chats[old.id] = []core.ChatItem{
			{ID: old.id + "-u", Kind: core.ItemUser, Text: old.ask, Time: at.Add(-time.Minute)},
			{ID: old.id + "-a", Kind: core.ItemAssistant, Text: old.answer, Time: at},
		}
		d.archived[old.id] = old.archived
	}
}

func makeDemoTerminal(agent core.AgentKind, header string, lines []string, cursorRow, cursorCol int) core.TerminalSnapshot {
	const cols = 88
	rows := max(len(lines)+4, 22)
	cells := make([][]core.TerminalCell, rows)
	for r := range cells {
		line := ""
		if r < len(lines) {
			line = lines[r]
		}
		cells[r] = demoTerminalRow(line, cols, r == 0 || r == 1 && strings.Contains(line, "Claude Code"))
	}
	return core.TerminalSnapshot{
		Cols:      cols,
		Rows:      rows,
		CursorRow: cursorRow,
		CursorCol: cursorCol,
		Cells:     cells,
		Lines:     append([]string(nil), lines...),
		UpdatedAt: time.Now(),
	}
}

func demoTerminalRow(line string, cols int, header bool) []core.TerminalCell {
	var fg uint32
	bold := false
	switch trimmed := strings.TrimSpace(line); {
	case header:
		fg, bold = core.EncodeCellRGB(167, 170, 222), true
	case strings.Contains(line, "PASS") || strings.HasPrefix(trimmed, "✓") || strings.HasPrefix(trimmed, "●"):
		fg = core.EncodeCellRGB(157, 191, 152)
	case strings.Contains(line, "❯") || strings.Contains(line, "Do you want"):
		fg, bold = core.EncodeCellRGB(191, 146, 124), true
	case strings.HasPrefix(line, "─") || strings.HasPrefix(line, "╭") || strings.HasPrefix(line, "╰"):
		fg = core.EncodeCellRGB(145, 145, 156)
	}
	row := make([]core.TerminalCell, cols)
	for c := range row {
		row[c] = core.TerminalCell{Rune: ' ', Width: 1}
	}
	col := 0
	for _, ch := range line {
		if col >= cols {
			break
		}
		row[col] = core.TerminalCell{Rune: ch, Width: 1, FG: fg, Bold: bold}
		col++
	}
	return row
}

// scrollOff puts lines above the made-up screen of a conversation.
func (d *DemoStore) scrollOff(id string, lines []string) {
	snap := d.terminals[id]
	rows := make([][]core.TerminalCell, len(lines))
	for i, line := range lines {
		rows[i] = demoTerminalRow(line, snap.Cols, false)
	}
	snap.Above = len(rows)
	d.terminals[id], d.scrolledOff[id] = snap, rows
}

func (d *DemoStore) notify(ev core.SnapshotEvent) {
	d.mu.RLock()
	subs := make([]func(core.SnapshotEvent), 0, len(d.subscribers))
	for _, fn := range d.subscribers {
		subs = append(subs, fn)
	}
	d.mu.RUnlock()
	for _, fn := range subs {
		fn(ev)
	}
}

func (d *DemoStore) Workspaces() []core.Workspace {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]core.Workspace, len(d.workspaces))
	copy(out, d.workspaces)
	return out
}

func (d *DemoStore) Sessions() []core.Session {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]core.Session, 0, len(d.sessions))
	for _, s := range d.sessions {
		if !d.archived[s.ID] && !d.removed[s.ID] {
			out = append(out, s)
		}
	}
	return out
}

func (d *DemoStore) ArchivedSessions() []core.Session {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]core.Session, 0)
	for _, s := range d.sessions {
		if d.archived[s.ID] && !d.removed[s.ID] {
			s.Archived = true
			out = append(out, s)
		}
	}
	return out
}

func (d *DemoStore) SetArchived(id string, archive bool) error {
	d.mu.Lock()
	if d.findSessionLocked(id) < 0 || d.removed[id] {
		d.mu.Unlock()
		return fmt.Errorf("session %q not found", id)
	}
	if archive {
		d.archived[id] = true
	} else {
		delete(d.archived, id)
	}
	d.mu.Unlock()
	d.notify(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
	return nil
}

func (d *DemoStore) DeleteSession(id string) error {
	d.mu.Lock()
	if d.findSessionLocked(id) < 0 || d.removed[id] {
		d.mu.Unlock()
		return fmt.Errorf("session %q not found", id)
	}
	d.removed[id] = true
	delete(d.archived, id)
	d.mu.Unlock()
	d.notify(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
	return nil
}

func (d *DemoStore) Session(id string) (core.Session, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.removed[id] {
		return core.Session{}, false
	}
	for _, s := range d.sessions {
		if s.ID == id {
			s.Archived = d.archived[id]
			return s, true
		}
	}
	return core.Session{}, false
}

func (d *DemoStore) ChatPage(sessionID string, limit int) core.ChatPage {
	d.mu.RLock()
	defer d.mu.RUnlock()
	all := d.chats[sessionID]
	total := len(all)
	if limit <= 0 || limit > total {
		limit = total
	}
	start := total - limit
	items := make([]core.ChatItem, limit)
	copy(items, all[start:])
	return core.ChatPage{
		Items:    items,
		Start:    start,
		End:      total,
		Total:    total,
		HasOlder: start > 0,
	}
}

func (d *DemoStore) LoadOlder(sessionID string, beforeIndex int, limit int) core.ChatPage {
	d.mu.RLock()
	defer d.mu.RUnlock()
	all := d.chats[sessionID]
	if beforeIndex > len(all) {
		beforeIndex = len(all)
	}
	if beforeIndex < 0 {
		beforeIndex = 0
	}
	start := max(0, beforeIndex-max(limit, 1))
	items := make([]core.ChatItem, beforeIndex-start)
	copy(items, all[start:beforeIndex])
	return core.ChatPage{
		Items:    items,
		Start:    start,
		End:      beforeIndex,
		Total:    len(all),
		HasOlder: start > 0,
	}
}

// Quotas makes up what is left on a few accounts.
func (d *DemoStore) Quotas(context.Context, core.QuotaRead) ([]core.QuotaAccount, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	in := func(h time.Duration) time.Time { return d.now.Add(h * time.Hour) }
	return []core.QuotaAccount{
		{ID: "codex:1", Provider: "codex", Name: "Codex", Account: "me@example.com", Plan: "Pro", Windows: []core.QuotaWindow{
			{Name: "5 hours", Used: 12, ResetsAt: in(2)}, {Name: "7 days", Used: 38, ResetsAt: in(90)}}},
		{ID: "codex:2", Provider: "codex", Name: "Codex", Account: "work@example.com", Plan: "Plus", AsOf: in(-26), Windows: []core.QuotaWindow{
			{Name: "7 days", Used: 94, ResetsAt: in(50)}}},
		{ID: "claude:1", Provider: "claude", Name: "Claude Code", Account: "me@example.com", Plan: "Max", Windows: []core.QuotaWindow{
			{Name: "5 hours", Used: 76, ResetsAt: in(1)}, {Name: "7 days", Used: 41, ResetsAt: in(70)}, {Name: "7 days · Opus", Used: 100, ResetsAt: in(70)}}},
		{ID: "agy:1", Provider: "agy", Name: "Antigravity", Windows: []core.QuotaWindow{
			{Name: "7 days", Group: "Gemini", Used: 4, ResetsAt: in(100)}, {Name: "7 days", Group: "Claude & GPT", Used: 80, ResetsAt: in(100)}}},
		{ID: "deepseek:1", Provider: "deepseek", Icon: "deepseek-color", Name: "DeepSeek", Balance: "¥42.10"},
	}, false
}

// Turns lists every turn of a conversation.
func (d *DemoStore) Turns(sessionID string) []core.ChatTurn {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return transcript.AddTurns(nil, d.chats[sessionID])
}

func (d *DemoStore) Terminal(sessionID string) core.TerminalSnapshot {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.terminals[sessionID]
}

// TerminalHistory returns made-up lines above a made-up screen.
func (d *DemoStore) TerminalHistory(sessionID string, from, count int) [][]core.TerminalCell {
	d.mu.RLock()
	defer d.mu.RUnlock()
	rows := make([][]core.TerminalCell, count)
	for i := range rows {
		if at := from + i; at >= 0 && at < len(d.scrolledOff[sessionID]) {
			rows[i] = d.scrolledOff[sessionID][at]
		}
	}
	return rows
}

// TurnTerminalWheel does nothing: no made-up program takes the wheel.
func (d *DemoStore) TurnTerminalWheel(string, int, int, int) error { return nil }

func (d *DemoStore) SendMessage(_ context.Context, sessionID string, text string) error {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	d.mu.Lock()
	idx := d.findSessionLocked(sessionID)
	if idx < 0 {
		d.mu.Unlock()
		return fmt.Errorf("session %q not found", sessionID)
	}
	d.nextSeq++
	now := time.Now()
	s := &d.sessions[idx]
	d.chats[sessionID] = append(d.chats[sessionID],
		core.ChatItem{
			ID:   fmt.Sprintf("msg-u-%d", d.nextSeq),
			Kind: core.ItemUser,
			Text: trimmed,
			Time: now,
		},
		core.ChatItem{
			ID:   fmt.Sprintf("msg-t-%d", d.nextSeq),
			Kind: core.ItemTool,
			Time: now.Add(time.Second),
			Tool: &core.ToolCall{
				ID:         fmt.Sprintf("tc-%d", d.nextSeq),
				Name:       "Read",
				Summary:    core.ShortCwd(s.Cwd),
				Fields:     []core.ToolField{{Key: "cwd", Value: core.ShortCwd(s.Cwd), Mono: true}},
				Result:     "Checked workspace state cleanly.",
				HasResult:  true,
				Done:       true,
				StartedAt:  now,
				FinishedAt: now.Add(2 * time.Second),
			},
		},
		core.ChatItem{
			ID:   fmt.Sprintf("msg-a-%d", d.nextSeq),
			Kind: core.ItemAssistant,
			Text: fmt.Sprintf("[%s] Received: `%s`. Updated the workspace context and verified tests pass.", s.Agent.DisplayName(), trimmed),
			Time: now.Add(2 * time.Second),
		},
	)
	s.Status, s.BlockedKind = core.StatusDone, ""
	s.PendingPrompt, s.UsageLimit, s.Resume = nil, nil, nil
	s.Suggestion = ""
	s.LastActive = now
	s.Settings.ContextTokens += len(trimmed)*4 + 320
	// Also append to terminal snapshot lines
	term := d.terminals[sessionID]
	term.Lines = append(term.Lines, "❯ "+trimmed, "✓ Done ("+s.Agent.ShortLabel()+")")
	d.terminals[sessionID] = makeDemoTerminal(s.Agent, core.ShortCwd(s.Cwd), term.Lines, len(term.Lines)-1, 2)
	d.mu.Unlock()
	d.notify(core.SnapshotEvent{SessionID: sessionID, Kind: "chat"})
	return nil
}

func (d *DemoStore) AnswerPrompt(_ context.Context, sessionID string, answer core.PromptAnswer) error {
	d.mu.Lock()
	idx := d.findSessionLocked(sessionID)
	if idx < 0 {
		d.mu.Unlock()
		return fmt.Errorf("session %q not found", sessionID)
	}
	s := &d.sessions[idx]
	pr := s.PendingPrompt
	if pr == nil {
		d.mu.Unlock()
		return nil
	}
	d.nextSeq++
	now := time.Now()
	if answer.Cancel {
		s.PendingPrompt = nil
		s.Status = core.StatusIdle
		s.BlockedKind = ""
		d.chats[sessionID] = append(d.chats[sessionID], core.ChatItem{
			ID:   fmt.Sprintf("ans-cancel-%d", d.nextSeq),
			Kind: core.ItemNotice,
			Text: "Prompt canceled",
			Time: now,
		})
	} else {
		var chosen string
		switch {
		case answer.FreeText != "":
			chosen = answer.FreeText
		case len(answer.Checked) > 0:
			labels := make([]string, 0, len(answer.Checked))
			for _, ci := range answer.Checked {
				if ci >= 0 && ci < len(pr.Options) {
					labels = append(labels, pr.Options[ci].Label)
				}
			}
			chosen = strings.Join(labels, ", ")
		case answer.OptionIndex >= 0 && answer.OptionIndex < len(pr.Options):
			chosen = pr.Options[answer.OptionIndex].Label
		default:
			chosen = "Confirmed"
		}
		cmd := ""
		if pr.Context != nil && pr.Context.Command != nil {
			cmd = *pr.Context.Command
		}
		s.PendingPrompt = nil
		s.Status = core.StatusDone
		s.BlockedKind = ""
		s.Unread = false
		s.LastActive = now
		if cmd != "" {
			d.chats[sessionID] = append(d.chats[sessionID], core.ChatItem{
				ID:   fmt.Sprintf("ans-tool-%d", d.nextSeq),
				Kind: core.ItemTool,
				Time: now,
				Tool: &core.ToolCall{
					ID:         fmt.Sprintf("tc-ans-%d", d.nextSeq),
					Name:       "Bash",
					Summary:    strings.Split(cmd, "\n")[0],
					Command:    strings.Split(cmd, "\n")[0],
					Result:     "✓ electron/relay/client.test.ts (6 tests) 142ms\nTest Files  1 passed (1)\n     Tests  6 passed (6)",
					HasResult:  true,
					Done:       true,
					StartedAt:  now,
					FinishedAt: now.Add(2 * time.Second),
				},
			})
		}
		d.chats[sessionID] = append(d.chats[sessionID], core.ChatItem{
			ID:   fmt.Sprintf("ans-reply-%d", d.nextSeq),
			Kind: core.ItemAssistant,
			Text: fmt.Sprintf("Confirmed **%s**. All checks completed cleanly with zero regressions.", chosen),
			Time: now.Add(time.Second),
		})
	}
	d.mu.Unlock()
	d.notify(core.SnapshotEvent{SessionID: sessionID, Kind: "prompt"})
	return nil
}

func (d *DemoStore) StopTurn(_ context.Context, sessionID string) error {
	d.mu.Lock()
	idx := d.findSessionLocked(sessionID)
	if idx < 0 {
		d.mu.Unlock()
		return fmt.Errorf("session %q not found", sessionID)
	}
	d.nextSeq++
	now := time.Now()
	s := &d.sessions[idx]
	s.Status = core.StatusIdle
	s.StatusLine.Working = false
	s.Activity = ""
	s.LastActive = now
	// Mark any running tool as done.
	items := d.chats[sessionID]
	for i := range items {
		if items[i].Kind == core.ItemTool && items[i].Tool != nil && !items[i].Tool.Done {
			items[i].Tool.Done = true
			items[i].Tool.FinishedAt = now
			items[i].Tool.Result = "Interrupted (Esc)"
			items[i].Tool.HasResult = true
		}
	}
	d.chats[sessionID] = append(items, core.ChatItem{
		ID:   fmt.Sprintf("stop-%d", d.nextSeq),
		Kind: core.ItemNotice,
		Text: "Stopped by user",
		Time: now,
	})
	d.mu.Unlock()
	d.notify(core.SnapshotEvent{SessionID: sessionID, Kind: "sessions"})
	return nil
}

func (d *DemoStore) CreateSession(_ context.Context, spec core.LaunchSpec) (core.Session, error) {
	d.mu.Lock()
	d.nextSeq++
	agent := spec.Agent
	if !agent.Valid() {
		agent = core.AgentClaude
	}
	wsID := spec.WorkspaceID
	cwd := spec.Cwd
	branch := "main"
	if wsID == "" && len(d.workspaces) > 0 {
		wsID = d.workspaces[0].ID
	}
	for _, ws := range d.workspaces {
		if ws.ID == wsID {
			if cwd == "" {
				cwd = ws.Folder
			}
			if ws.GitBranch != "" {
				branch = ws.GitBranch
			}
			break
		}
	}
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = fmt.Sprintf("New %s session", agent.DisplayName())
	}
	model := spec.Model
	if model == "" {
		model = defaultModelForAgent(agent)
	}
	effort := spec.Effort
	if effort == "" {
		effort = "medium"
	}
	perm := spec.PermissionMode
	if perm == "" {
		perm = core.PermissionAsk
	}
	id := fmt.Sprintf("s-%s-%d", agent, d.nextSeq)
	now := time.Now()
	sess := core.Session{
		ID:             id,
		WorkspaceID:    wsID,
		Title:          title,
		Agent:          agent,
		Status:         core.StatusIdle,
		Cwd:            cwd,
		GitBranch:      branch,
		PermissionMode: perm,
		LastActive:     now,
		Settings: core.AgentSettings{
			Model:          model,
			Effort:         effort,
			Cwd:            cwd,
			GitBranch:      branch,
			PermissionMode: perm,
			ContextTokens:  1200,
			ContextWindow:  200000,
		},
	}
	d.sessions = append([]core.Session{sess}, d.sessions...)
	d.chats[id] = []core.ChatItem{
		{
			ID:   fmt.Sprintf("new-notice-%d", d.nextSeq),
			Kind: core.ItemNotice,
			Text: fmt.Sprintf("Started %s in %s", agent.DisplayName(), core.ShortCwd(cwd)),
			Time: now,
		},
	}
	d.terminals[id] = makeDemoTerminal(
		agent,
		core.ShortCwd(cwd),
		[]string{
			fmt.Sprintf("%s · %s (%s effort) · %s", agent.DisplayName(), core.ModelDisplayName(model), effort, core.ShortCwd(cwd)),
			"──────────────────────────────────────────────────────────────────────────────",
			"Ready. Type a prompt or switch back to Chat view.",
			"❯ ",
		},
		3, 2,
	)
	d.mu.Unlock()
	d.notify(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
	return sess, nil
}

// Connect does nothing: every demo session has its (made-up) terminal already.
func (d *DemoStore) Connect(context.Context, string) error { return nil }

func (d *DemoStore) SetPermissionMode(_ context.Context, sessionID string, mode string) error {
	d.mu.Lock()
	idx := d.findSessionLocked(sessionID)
	if idx >= 0 {
		d.sessions[idx].PermissionMode = mode
		d.sessions[idx].Settings.PermissionMode = mode
	}
	d.mu.Unlock()
	d.notify(core.SnapshotEvent{SessionID: sessionID, Kind: "sessions"})
	return nil
}

func (d *DemoStore) setResume(sessionID string, plan *core.ScheduledResume) error {
	d.mu.Lock()
	if idx := d.findSessionLocked(sessionID); idx >= 0 {
		d.sessions[idx].Resume = plan
	}
	d.mu.Unlock()
	d.notify(core.SnapshotEvent{SessionID: sessionID, Kind: "sessions"})
	return nil
}

func (d *DemoStore) ScheduleResume(sessionID string, at time.Time) error {
	return d.setResume(sessionID, &core.ScheduledResume{At: at, Text: core.ContinueText})
}

func (d *DemoStore) CancelResume(sessionID string) error { return d.setResume(sessionID, nil) }

func (d *DemoStore) ResumeNow(ctx context.Context, sessionID string) error {
	return d.SendMessage(ctx, sessionID, core.ContinueText)
}

func (d *DemoStore) SetAutoResume(on bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.sessions {
		if r := d.sessions[i].Resume; !on && r != nil && r.Auto {
			d.sessions[i].Resume = nil
		}
	}
}

func (d *DemoStore) SetModel(_ context.Context, sessionID string, model, effort string) error {
	d.mu.Lock()
	idx := d.findSessionLocked(sessionID)
	if idx >= 0 {
		if model != "" {
			d.sessions[idx].Settings.Model = model
		}
		if effort != "" {
			d.sessions[idx].Settings.Effort = effort
		}
	}
	d.mu.Unlock()
	d.notify(core.SnapshotEvent{SessionID: sessionID, Kind: "sessions"})
	return nil
}

func (d *DemoStore) ResizeTerminal(sessionID string, cols, rows int) error {
	d.mu.Lock()
	if snap, ok := d.terminals[sessionID]; ok && cols > 0 && rows > 0 {
		snap.Cols = cols
		snap.Rows = rows
		d.terminals[sessionID] = snap
	}
	d.mu.Unlock()
	return nil
}

// SetTerminalColors does nothing: the terminals are made up.
func (d *DemoStore) SetTerminalColors(core.TerminalColors) {}

func (d *DemoStore) SendTerminalKeys(sessionID string, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	d.mu.Lock()
	idx := d.findSessionLocked(sessionID)
	if idx >= 0 {
		s := d.sessions[idx]
		snap := d.terminals[sessionID]
		snap.Lines = append(snap.Lines, "› keys: "+strings.Join(keys, " "))
		d.terminals[sessionID] = makeDemoTerminal(s.Agent, core.ShortCwd(s.Cwd), snap.Lines, len(snap.Lines)-1, 2)
	}
	d.mu.Unlock()
	d.notify(core.SnapshotEvent{SessionID: sessionID, Kind: "terminal"})
	return nil
}

func (d *DemoStore) Subscribe(fn func(core.SnapshotEvent)) func() {
	d.mu.Lock()
	d.nextSubID++
	id := d.nextSubID
	d.subscribers[id] = fn
	d.mu.Unlock()
	return func() {
		d.mu.Lock()
		delete(d.subscribers, id)
		d.mu.Unlock()
	}
}

func (d *DemoStore) findSessionLocked(id string) int {
	for i := range d.sessions {
		if d.sessions[i].ID == id {
			return i
		}
	}
	return -1
}

func defaultModelForAgent(agent core.AgentKind) string {
	switch agent {
	case core.AgentClaude:
		return "claude-opus-4-5"
	case core.AgentCodex:
		return "gpt-5.3-codex"
	case core.AgentAgy:
		return "gemini-3-pro"
	case core.AgentPi:
		return "claude-sonnet-4-5"
	case core.AgentOmp:
		return "claude-sonnet-4-5"
	default:
		return "claude-opus-4-5"
	}
}
