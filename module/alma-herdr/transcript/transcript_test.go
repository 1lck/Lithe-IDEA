package transcript

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
)

func TestRegistryAllFiveAgents(t *testing.T) {
	reg := DefaultRegistry()
	got := reg.Agents()
	want := []core.AgentKind{
		core.AgentClaude,
		core.AgentCodex,
		core.AgentAgy,
		core.AgentPi,
		core.AgentOmp,
	}
	if len(got) != len(want) {
		t.Fatalf("registered agents = %v, want %v", got, want)
	}
	for i, k := range want {
		if got[i] != k {
			t.Fatalf("agent[%d] = %q, want %q", i, got[i], k)
		}
		if _, ok := reg.Get(k); !ok {
			t.Fatalf("Get(%q) returned false", k)
		}
	}
	if _, err := reg.Open(core.AgentKind("unknown"), "nope.jsonl"); err == nil {
		t.Fatalf("expected error opening unknown agent")
	}
}

func TestClaudeFixtureParsingSettingsQueueSubagents(t *testing.T) {
	reg := DefaultRegistry()
	path := filepath.Join("testdata", "claude_session.jsonl")
	r, err := reg.Open(core.AgentClaude, path)
	if err != nil {
		t.Fatalf("Open claude: %v", err)
	}

	page, err := r.ReadInitial(200)
	if err != nil {
		t.Fatalf("ReadInitial: %v", err)
	}
	if page.HasMore {
		t.Fatalf("expected full fixture loaded without HasMore")
	}

	var (
		userCount, assistantCount, thinkingCount, recapCount, teammateCount, noticeCount int
		queuedUser                                                                       *core.ChatItem
		toolsByID                                                                        = map[string]*core.ToolCall{}
	)
	for i := range page.Items {
		it := &page.Items[i]
		switch it.Kind {
		case core.ItemUser:
			userCount++
			if it.Queued {
				cp := *it
				queuedUser = &cp
			}
			if strings.Contains(it.Text, "<system-reminder>") {
				t.Fatalf("system-reminder leaked into user text: %q", it.Text)
			}
		case core.ItemAssistant:
			assistantCount++
		case core.ItemThinking:
			thinkingCount++
		case core.ItemRecap:
			recapCount++
			if strings.Contains(it.Text, "disable recaps") {
				t.Fatalf("recap hint not stripped: %q", it.Text)
			}
		case core.ItemTeammate:
			teammateCount++
			if it.From != "verifier" || it.Summary != "Tests green" {
				t.Fatalf("unexpected teammate item: %+v", it)
			}
		case core.ItemNotice:
			noticeCount++
		case core.ItemTool:
			if it.Tool != nil {
				toolsByID[it.Tool.ID] = it.Tool
			}
		}
	}

	if userCount != 2 {
		t.Fatalf("userCount = %d, want 2 (initial + queued_command)", userCount)
	}
	if queuedUser == nil || !strings.Contains(queuedUser.Text, "regression test") {
		t.Fatalf("queued_command item missing or wrong: %+v", queuedUser)
	}
	if assistantCount != 1 || thinkingCount != 1 || recapCount != 1 || teammateCount != 1 {
		t.Fatalf("counts: assistant=%d thinking=%d recap=%d teammate=%d", assistantCount, thinkingCount, recapCount, teammateCount)
	}
	if noticeCount < 5 {
		t.Fatalf("expected >=5 notices (2 local_command pairs + warning + compact), got %d", noticeCount)
	}

	// Verify tool_use / tool_result pairing and clean enrichment.
	readTool := toolsByID["tu-read-1"]
	if readTool == nil || !readTool.Done || readTool.FilePath != "/work/alma-herdr/router.go" || !strings.Contains(readTool.Result, "LoadOlder") {
		t.Fatalf("readTool = %+v", readTool)
	}
	editTool := toolsByID["tu-edit-1"]
	if editTool == nil || !editTool.Done || editTool.Diff == nil || editTool.Diff.OldString == "" || editTool.Diff.NewString == "" {
		t.Fatalf("editTool diff missing: %+v", editTool)
	}
	bashTool := toolsByID["tu-bash-1"]
	if bashTool == nil || !bashTool.Done || bashTool.Command != "go test ./..." || bashTool.Summary != "Run unit tests" {
		t.Fatalf("bashTool = %+v", bashTool)
	}
	agentTool := toolsByID["tu-agent-1"]
	if agentTool == nil || agentTool.Done {
		t.Fatalf("async Agent tool should remain Done=false while async_launched: %+v", agentTool)
	}

	// Todos extracted from TodoWrite.
	todos, ok := ExtractTodos(page.Items)
	if !ok || len(todos) != 2 || todos[0].Status != "completed" || todos[1].Status != "in_progress" {
		t.Fatalf("ExtractTodos = %+v, ok=%v", todos, ok)
	}

	// Settings: model, effort, cwd, gitBranch, permissionMode, contextTokens.
	settings, err := r.Settings()
	if err != nil {
		t.Fatalf("Settings: %v", err)
	}
	if settings.Model != "claude-opus-4-6" || settings.Effort != "max" ||
		settings.Cwd != "/work/alma-herdr" || settings.GitBranch != "feat/transcripts" ||
		settings.PermissionMode != "acceptEdits" || settings.ContextTokens != 48000 {
		t.Fatalf("unexpected claude settings: %+v", settings)
	}

	// PendingQueue: 1 message remaining after remove.
	q, err := r.PendingQueue()
	if err != nil {
		t.Fatalf("PendingQueue: %v", err)
	}
	if len(q) != 1 || q[0].Text != "Check Windows path separators too" {
		t.Fatalf("PendingQueue = %+v", q)
	}

	// Subagent lookup & sidechain reading.
	sub := FindClaudeSubagent(path, "tu-agent-1")
	if sub == nil || sub.AgentType != "explorer" || !sub.Finished {
		t.Fatalf("FindClaudeSubagent = %+v", sub)
	}
	subReader, err := reg.Open(core.AgentClaude, sub.File, WithSidechain(true))
	if err != nil {
		t.Fatalf("Open subagent: %v", err)
	}
	subPage, err := subReader.ReadInitial(50)
	if err != nil {
		t.Fatalf("ReadInitial subagent: %v", err)
	}
	if len(subPage.Items) != 2 || subPage.Items[0].Kind != core.ItemUser || subPage.Items[1].Kind != core.ItemAssistant {
		t.Fatalf("subagent items = %+v", subPage.Items)
	}
}

func TestCodexFixtureParsingAndSettings(t *testing.T) {
	reg := DefaultRegistry()
	path := filepath.Join("testdata", "codex_session.jsonl")
	r, err := reg.Open(core.AgentCodex, path)
	if err != nil {
		t.Fatalf("Open codex: %v", err)
	}
	page, err := r.ReadInitial(100)
	if err != nil {
		t.Fatalf("ReadInitial codex: %v", err)
	}

	var users, assistants, thoughts, notices []core.ChatItem
	tools := map[string]*core.ToolCall{}
	for _, it := range page.Items {
		switch it.Kind {
		case core.ItemUser:
			users = append(users, it)
		case core.ItemAssistant:
			assistants = append(assistants, it)
		case core.ItemThinking:
			thoughts = append(thoughts, it)
		case core.ItemNotice:
			notices = append(notices, it)
		case core.ItemTool:
			if it.Tool != nil {
				tools[it.Tool.ID] = it.Tool
			}
		}
	}

	// AGENTS.md and <environment_context> must be filtered out.
	if len(users) != 1 || users[0].Text != "Add retry backoff to the HTTP client." {
		t.Fatalf("codex users = %+v", users)
	}
	// Guardian assessment JSON must be filtered; <oai-mem-citation> stripped.
	if len(assistants) != 1 || assistants[0].Text != "Added exponential backoff in `client.go`." {
		t.Fatalf("codex assistants = %+v", assistants)
	}
	if len(thoughts) != 1 || !strings.Contains(thoughts[0].Text, "client.go") {
		t.Fatalf("codex reasoning = %+v", thoughts)
	}
	if len(notices) != 2 || notices[0].Text != "Context compacted" || notices[1].Text != "Interrupted" {
		t.Fatalf("codex notices = %+v", notices)
	}

	cmdTool := tools["call-cmd-1"]
	if cmdTool == nil || cmdTool.Name != "Bash" || cmdTool.Command != "rg -n retry client.go" || !cmdTool.Done || cmdTool.IsError {
		t.Fatalf("codex exec_command = %+v", cmdTool)
	}
	patchTool := tools["call-patch-1"]
	if patchTool == nil || patchTool.Name != "apply_patch" || !patchTool.Done || patchTool.FilePath != "client.go" {
		t.Fatalf("codex apply_patch = %+v", patchTool)
	}
	if patchTool.Diff == nil || !strings.Contains(patchTool.Diff.OldString, "return nil") || !strings.Contains(patchTool.Diff.NewString, "backoff(3)") {
		t.Fatalf("codex apply_patch diff not extracted: %+v", patchTool.Diff)
	}

	settings, err := r.Settings()
	if err != nil {
		t.Fatalf("codex Settings: %v", err)
	}
	if settings.Model != "gpt-5.3-codex" || settings.Effort != "high" ||
		settings.Cwd != "/work/codex-app" || settings.GitBranch != "main" ||
		settings.ContextTokens != 61400 {
		t.Fatalf("codex settings = %+v", settings)
	}
}

func TestAgyFixtureParsingRewindAndFullTranscript(t *testing.T) {
	reg := DefaultRegistry()
	path := filepath.Join("testdata", "agy", "transcript.jsonl")
	r, err := reg.Open(core.AgentAgy, path)
	if err != nil {
		t.Fatalf("Open agy: %v", err)
	}
	page, err := r.ReadInitial(100)
	if err != nil {
		t.Fatalf("ReadInitial agy: %v", err)
	}

	var users, assistants, thoughts, notices []core.ChatItem
	var tools []*core.ToolCall
	for _, it := range page.Items {
		switch it.Kind {
		case core.ItemUser:
			users = append(users, it)
		case core.ItemAssistant:
			assistants = append(assistants, it)
		case core.ItemThinking:
			thoughts = append(thoughts, it)
		case core.ItemNotice:
			notices = append(notices, it)
		case core.ItemTool:
			if it.Tool != nil {
				tools = append(tools, it.Tool)
			}
		}
	}

	if len(users) != 1 || users[0].Text != "Audit the auth middleware." {
		t.Fatalf("agy users = %+v", users)
	}
	// Abandoned rewind step 4 ("Abandoned draft before rewind.") must be dropped,
	// and truncated step 4 must be resolved from transcript_full.jsonl.
	if len(assistants) != 2 {
		t.Fatalf("agy assistants = %+v, want 2", assistants)
	}
	if strings.Contains(assistants[1].Text, "<truncated") || !strings.Contains(assistants[1].Text, "verified all token boundary tests pass") {
		t.Fatalf("agy transcript_full resolution failed: %q", assistants[1].Text)
	}
	if len(thoughts) != 2 {
		t.Fatalf("agy thoughts = %d, want 2", len(thoughts))
	}
	if len(tools) != 4 {
		t.Fatalf("agy tools = %d, want 4", len(tools))
	}
	// Check read_file -> Read, ask_question -> ask_user_question + formatted answer, edit_file -> Edit, run_command -> Bash.
	if tools[0].Name != "Read" || tools[0].FilePath != "/work/agy-app/auth.go" || tools[0].Summary != "Reading auth.go" || !tools[0].Done || strings.Contains(tools[0].Result, "Created At:") {
		t.Fatalf("agy read tool = %+v", tools[0])
	}
	if tools[1].Name != "ask_user_question" || !tools[1].Done || !strings.Contains(tools[1].Result, `"Enforce strict token expiry?"="Allow 30s skew"`) {
		t.Fatalf("agy ask tool = %+v", tools[1])
	}
	if tools[2].Name != "Edit" || tools[2].Diff == nil || tools[2].Diff.OldString != "return true" || tools[2].Diff.NewString != "return withinSkew(30)" {
		t.Fatalf("agy edit tool = %+v", tools[2])
	}
	if tools[3].Name != "Bash" || tools[3].Command != "go test ./auth/..." || !tools[3].Done {
		t.Fatalf("agy bash tool = %+v", tools[3])
	}
	if len(notices) != 2 || notices[0].Text != "Context compacted" || notices[1].Text != "Temporary network hiccup" {
		t.Fatalf("agy notices = %+v", notices)
	}

	settings, err := r.Settings()
	if err != nil {
		t.Fatalf("agy Settings: %v", err)
	}
	if settings.Model != "Gemini 4 Neon" || settings.Effort != "high" || settings.ContextTokens != 26000 {
		t.Fatalf("agy settings = %+v", settings)
	}
}

func TestPiFixtureParsingAndSettings(t *testing.T) {
	reg := DefaultRegistry()
	path := filepath.Join("testdata", "pi_session.jsonl")
	r, err := reg.Open(core.AgentPi, path)
	if err != nil {
		t.Fatalf("Open pi: %v", err)
	}
	page, err := r.ReadInitial(100)
	if err != nil {
		t.Fatalf("ReadInitial pi: %v", err)
	}

	var skillNotice *core.ChatItem
	var users, thoughts, assistants, notices []core.ChatItem
	var tools []*core.ToolCall
	for i := range page.Items {
		it := page.Items[i]
		switch it.Kind {
		case core.ItemUser:
			users = append(users, it)
		case core.ItemThinking:
			thoughts = append(thoughts, it)
		case core.ItemAssistant:
			assistants = append(assistants, it)
		case core.ItemNotice:
			notices = append(notices, it)
			if it.Command == "input" && strings.HasPrefix(it.Text, "/skill:") {
				cp := it
				skillNotice = &cp
			}
		case core.ItemTool:
			if it.Tool != nil {
				tools = append(tools, it.Tool)
			}
		}
	}

	if skillNotice == nil || skillNotice.Text != "/skill:review" {
		t.Fatalf("expected /skill:review notice, got %+v", notices)
	}
	if len(users) != 1 || users[0].Text != "Check parser.ts for edge cases." {
		t.Fatalf("pi users = %+v", users)
	}
	// Redacted thinking must be skipped.
	if len(thoughts) != 1 || strings.Contains(thoughts[0].Text, "secret") {
		t.Fatalf("pi thoughts = %+v", thoughts)
	}
	if len(tools) != 3 {
		t.Fatalf("pi tools = %d, want 3 (Read, Edit, bashExecution)", len(tools))
	}
	if tools[0].Name != "Read" || tools[0].FilePath != "src/parser.ts" || !tools[0].Done {
		t.Fatalf("pi read = %+v", tools[0])
	}
	if tools[1].Name != "Edit" || tools[1].Diff == nil || tools[1].Diff.NewString != "if (!line.trim()) return" {
		t.Fatalf("pi edit = %+v", tools[1])
	}
	if tools[2].Name != "Bash" || tools[2].Command != "npm test" || tools[2].Result != "12 passing" || tools[2].IsError {
		t.Fatalf("pi bashExecution = %+v", tools[2])
	}
	if len(assistants) != 1 {
		t.Fatalf("pi assistants = %+v", assistants)
	}

	settings, err := r.Settings()
	if err != nil {
		t.Fatalf("pi Settings: %v", err)
	}
	if settings.Model != "claude-sonnet-4-5" || settings.Effort != "medium" ||
		settings.Cwd != "/work/pi-proj" || settings.ContextTokens != 26000 {
		t.Fatalf("pi settings = %+v", settings)
	}
}

func TestOmpFixtureParsingBlobAndSettings(t *testing.T) {
	reg := DefaultRegistry()
	path := filepath.Join("testdata", "omp_session.jsonl")
	r, err := reg.Open(core.AgentOmp, path)
	if err != nil {
		t.Fatalf("Open omp: %v", err)
	}
	page, err := r.ReadInitial(100)
	if err != nil {
		t.Fatalf("ReadInitial omp: %v", err)
	}

	tools := map[string]*core.ToolCall{}
	var notices []string
	for _, it := range page.Items {
		if it.Kind == core.ItemTool && it.Tool != nil {
			tools[it.Tool.ID] = it.Tool
		}
		if it.Kind == core.ItemNotice {
			notices = append(notices, it.Text)
		}
	}

	if got := tools["oc-find"]; got == nil || got.Name != "Glob" || got.Summary != "renderPipeline" {
		t.Fatalf("omp find = %+v", got)
	}
	if got := tools["oc-read"]; got == nil || got.Name != "WebFetch" || ToolGist(got) != "https://docs.example.dev/viva" {
		t.Fatalf("omp url read = %+v", got)
	}
	if got := tools["oc-edit"]; got == nil || got.Name != "Edit" || got.Diff == nil ||
		got.Diff.OldString != "ctx\noldRender()\nend" || got.Diff.NewString != "ctx\nnewRender()\nend" {
		t.Fatalf("omp pruned diff reconstruction = %+v", got)
	}
	if got := tools["oc-multi"]; got == nil || got.Name != "MultiEdit" {
		t.Fatalf("omp perFileResults upgrade = %+v", got)
	} else {
		det := ExtractToolDetail(got)
		if det.Kind != DetailMultiDiff || len(det.Diffs) != 2 || det.Diffs[0].FilePath != "/work/omp-proj/src/a.ts" || det.Diffs[1].FilePath != "/work/omp-proj/src/b.ts" {
			t.Fatalf("omp multi diff detail = %+v", det)
		}
	}
	if got := tools["oc-bash"]; got == nil || got.Name != "Bash" || got.Summary != "Run unit tests" || got.Command != "go test ./..." {
		t.Fatalf("omp bash = %+v", got)
	}
	todos, ok := ExtractTodos(page.Items)
	if !ok || len(todos) != 2 || todos[0].Status != "completed" || todos[1].Status != "in_progress" {
		t.Fatalf("omp phased todos = %+v (ok=%v)", todos, ok)
	}
	if len(notices) != 2 ||
		notices[0] != `Background command "go-test" completed` ||
		notices[1] != `Background command "build-1" failed (exit code 2)` {
		t.Fatalf("omp async-result notices = %q", notices)
	}

	// Synthetic 1-token cacheRead assistant record must be skipped by Settings.
	settings, err := r.Settings()
	if err != nil {
		t.Fatalf("omp Settings: %v", err)
	}
	if settings.Model != "auto/gemini-4-neon" || settings.Effort != "high" ||
		settings.Cwd != "/work/omp-proj" || settings.ContextTokens != 42476 {
		t.Fatalf("omp settings = %+v", settings)
	}

	// Verify omp blob:sha256 image resolution from sibling blobs directory.
	tmp := t.TempDir()
	sessDir := filepath.Join(tmp, ".omp", "agent", "sessions", "-proj")
	blobsDir := filepath.Join(tmp, ".omp", "agent", "blobs")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(blobsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pngBytes, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+ip1sAAAAASUVORK5CYII=")
	hash := strings.Repeat("a", 64)
	if err := os.WriteFile(filepath.Join(blobsDir, hash), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	blobFile := filepath.Join(sessDir, "2026-12-20T14-00-00-000Z_blob1.jsonl")
	line := `{"type":"message","id":"u-img","timestamp":"2026-12-20T14:00:01.000Z","message":{"role":"user","content":[{"type":"image","data":"blob:sha256:` + hash + `","mimeType":"image/png"}]}}` + "\n"
	if err := os.WriteFile(blobFile, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	br, err := reg.Open(core.AgentOmp, blobFile)
	if err != nil {
		t.Fatal(err)
	}
	bp, err := br.ReadInitial(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(bp.Items) != 1 || len(bp.Items[0].Images) != 1 || !strings.HasPrefix(bp.Items[0].Images[0].URL, "data:image/png;base64,") {
		t.Fatalf("omp blob image not resolved: %+v", bp.Items)
	}
}

func TestIncrementalTailingAndToolPairingAcrossChunks(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "live.jsonl")

	line1 := `{"type":"user","uuid":"u1","timestamp":"2026-12-20T10:00:00.000Z","message":{"role":"user","content":"Run tests"}}` + "\n"
	line2 := `{"type":"assistant","uuid":"a1","timestamp":"2026-12-20T10:00:01.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"call-1","name":"Bash","input":{"command":"go test ./..."}}]}}` + "\n"
	// Write a partial third line without newline to verify Reader waits for complete lines.
	partial3 := `{"type":"user","uuid":"u2","timestamp":"2026-12-20T10:00:03.000Z","message":{"role":"user","content":[{"type":"tool_result"`

	if err := os.WriteFile(file, []byte(line1+line2+partial3), 0o600); err != nil {
		t.Fatal(err)
	}

	reg := DefaultRegistry()
	r, err := reg.Open(core.AgentClaude, file)
	if err != nil {
		t.Fatal(err)
	}

	p1, err := r.ReadInitial(50)
	if err != nil {
		t.Fatalf("ReadInitial: %v", err)
	}
	if len(p1.Items) != 2 || p1.Items[1].Tool == nil || p1.Items[1].Tool.Done {
		t.Fatalf("expected 2 items with pending tool, got %+v", p1.Items)
	}
	if r.Offset() != int64(len(line1)+len(line2)) {
		t.Fatalf("offset = %d, want %d", r.Offset(), len(line1)+len(line2))
	}

	// Complete line 3 and append assistant reply line 4.
	rest3 := `,"tool_use_id":"call-1","content":"ok  alma-herdr 0.05s"}]}}` + "\n"
	line4 := `{"type":"assistant","uuid":"a2","timestamp":"2026-12-20T10:00:04.000Z","message":{"role":"assistant","content":[{"type":"text","text":"All green!"}]}}` + "\n"
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(rest3 + line4); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	p2, err := r.Tail()
	if err != nil {
		t.Fatalf("Tail: %v", err)
	}
	if len(p2.Items) != 2 {
		t.Fatalf("Tail expected 2 items (updated tool + assistant reply), got %d: %+v", len(p2.Items), p2.Items)
	}
	if p2.Items[0].Kind != core.ItemTool || p2.Items[0].Tool == nil || !p2.Items[0].Tool.Done || p2.Items[0].Tool.Result != "ok  alma-herdr 0.05s" {
		t.Fatalf("paired tool item = %+v", p2.Items[0])
	}
	if p2.Items[1].Kind != core.ItemAssistant || p2.Items[1].Text != "All green!" {
		t.Fatalf("reply item = %+v", p2.Items[1])
	}

	// Next Tail with no new bytes is a no-op.
	p3, err := r.Tail()
	if err != nil {
		t.Fatalf("Tail no-op: %v", err)
	}
	if len(p3.Items) != 0 {
		t.Fatalf("expected 0 items on idle Tail, got %d", len(p3.Items))
	}
}

func TestLoadOlderPagingAndReadSince(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "long.jsonl")

	// Build a file > 160 KB so ReadInitial(5) only reads a tail chunk and LoadOlder pages backwards.
	var sb strings.Builder
	pad := strings.Repeat("x", 1200)
	totalLines := 150
	for i := 0; i < totalLines; i++ {
		fmt.Fprintf(&sb, `{"type":"user","uuid":"u-%03d","timestamp":"2026-12-20T10:%02d:%02d.000Z","message":{"role":"user","content":"msg-%03d %s"}}`+"\n",
			i, i/60, i%60, i, pad)
	}
	if err := os.WriteFile(file, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	reg := DefaultRegistry()
	r, err := reg.Open(core.AgentClaude, file)
	if err != nil {
		t.Fatal(err)
	}

	latest, err := r.ReadInitial(10)
	if err != nil {
		t.Fatalf("ReadInitial: %v", err)
	}
	if !latest.HasMore || latest.Start == 0 {
		t.Fatalf("expected HasMore=true on large file; got start=%d hasMore=%v", latest.Start, latest.HasMore)
	}

	var allIDs []string
	var pages [][]core.ChatItem
	pages = append(pages, latest.Items)

	for r.OldestOffset() > 0 {
		older, err := r.LoadOlder(10)
		if err != nil {
			t.Fatalf("LoadOlder: %v", err)
		}
		if len(older.Items) == 0 {
			t.Fatalf("LoadOlder returned 0 items before offset 0")
		}
		pages = append([][]core.ChatItem{older.Items}, pages...)
	}

	for _, pg := range pages {
		for _, it := range pg {
			allIDs = append(allIDs, it.ID)
		}
	}
	if len(allIDs) != totalLines {
		t.Fatalf("total paged items = %d, want %d", len(allIDs), totalLines)
	}
	if allIDs[0] != "u-000" || allIDs[len(allIDs)-1] != fmt.Sprintf("u-%03d", totalLines-1) {
		t.Fatalf("paging order mismatch: first=%s last=%s", allIDs[0], allIDs[len(allIDs)-1])
	}

	// ReadSince from latest.Start should return the same tail items.
	sincePage, err := r.ReadSince(latest.Start, 500, 4*mb)
	if err != nil || sincePage == nil || len(sincePage.Items) != len(latest.Items) {
		t.Fatalf("ReadSince = %+v, err=%v", sincePage, err)
	}

	// ReadHead should return the opening messages.
	headItems, err := r.ReadHead(3)
	if err != nil || len(headItems) < 3 || headItems[0].ID != "u-000" {
		t.Fatalf("ReadHead = %+v, err=%v", headItems, err)
	}
}

func TestStepGroupSummarizationAndDurationSpans(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	items := []core.ChatItem{
		{ID: "u1", Kind: core.ItemUser, Time: t0, Text: "Fix auth"},
		{ID: "th1", Kind: core.ItemThinking, Time: t0.Add(2 * time.Second), Text: "Inspecting files"},
		{ID: "t1", Kind: core.ItemTool, Time: t0.Add(3 * time.Second), Tool: &core.ToolCall{
			ID: "c1", Name: "Read", FilePath: "a.go", Summary: "a.go", Done: true, StartedAt: t0.Add(3 * time.Second), FinishedAt: t0.Add(4 * time.Second),
		}},
		{ID: "t2", Kind: core.ItemTool, Time: t0.Add(5 * time.Second), Tool: &core.ToolCall{
			ID: "c2", Name: "Read", FilePath: "b.go", Summary: "b.go", Done: true, StartedAt: t0.Add(5 * time.Second), FinishedAt: t0.Add(6 * time.Second),
		}},
		{ID: "t3", Kind: core.ItemTool, Time: t0.Add(7 * time.Second), Tool: &core.ToolCall{
			ID: "c3", Name: "Grep", Summary: "VerifyToken", Done: true, StartedAt: t0.Add(7 * time.Second), FinishedAt: t0.Add(8 * time.Second),
		}},
		{ID: "t4", Kind: core.ItemTool, Time: t0.Add(10 * time.Second), Tool: &core.ToolCall{
			ID: "c4", Name: "Edit", FilePath: "a.go", Summary: "a.go", Done: true, StartedAt: t0.Add(10 * time.Second), FinishedAt: t0.Add(12 * time.Second),
		}},
		{ID: "t5", Kind: core.ItemTool, Time: t0.Add(14 * time.Second), Tool: &core.ToolCall{
			ID: "c5", Name: "Edit", FilePath: "a.go", Summary: "a.go", Done: true, StartedAt: t0.Add(14 * time.Second), FinishedAt: t0.Add(15 * time.Second),
		}},
		{ID: "a1", Kind: core.ItemAssistant, Time: t0.Add(242 * time.Second), Text: "Done!"},
	}

	groups := GroupItems(items)
	if len(groups) != 3 {
		t.Fatalf("expected 3 groups (user, steps, assistant), got %d", len(groups))
	}
	sg := groups[1]
	if !sg.IsSteps || sg.ThoughtCount != 1 || sg.ToolCount != 5 {
		t.Fatalf("steps group metadata = %+v", sg)
	}
	// Repeated edits to a.go deduplicate to "edited 1 file".
	wantSummary := "Edited 1 file, read 2 files, searched once"
	if sg.Summary != wantSummary {
		t.Fatalf("Summary = %q, want %q", sg.Summary, wantSummary)
	}
	if sg.Duration != 240*time.Second || sg.DurationText != "4m 00s" {
		t.Fatalf("Duration = %v (%q), want 4m 00s", sg.Duration, sg.DurationText)
	}
}

func TestToolGistAndDetailNeverRawJSON(t *testing.T) {
	tc := &core.ToolCall{
		ID:   "mcp-1",
		Name: "mcp__github__list_pull_requests",
		Input: map[string]any{
			"repo":  "vivaui/viva",
			"state": "open",
			"limit": float64(10),
		},
	}
	enrichToolCall(tc)
	det := ExtractToolDetail(tc)
	if det.Kind != DetailFields || len(det.Fields) != 3 {
		t.Fatalf("expected 3 clean fields, got %+v", det)
	}
	for _, f := range det.Fields {
		if strings.Contains(f.Value, "{") || strings.Contains(f.Value, `":`) {
			t.Fatalf("tool field contains raw JSON: %+v", f)
		}
	}
}

func TestAgyIncrementalToolPairingAcrossChunks(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "transcript.jsonl")
	step0 := `{"step_index":0,"type":"USER_INPUT","created_at":"2026-12-20T12:00:00Z","content":"<USER_REQUEST>Check status</USER_REQUEST>"}` + "\n"
	step1 := `{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-12-20T12:00:01Z","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"git status\""}}]}` + "\n"
	if err := os.WriteFile(file, []byte(step0+step1), 0o600); err != nil {
		t.Fatal(err)
	}

	reg := DefaultRegistry()
	r, err := reg.Open(core.AgentAgy, file)
	if err != nil {
		t.Fatal(err)
	}
	p1, err := r.ReadInitial(20)
	if err != nil || len(p1.Items) != 2 || p1.Items[1].Tool == nil || p1.Items[1].Tool.Done {
		t.Fatalf("agy initial = %+v, err=%v", p1, err)
	}

	step2 := `{"step_index":2,"type":"GENERIC","created_at":"2026-12-20T12:00:02Z","status":"DONE","content":"Created At: 2026-12-20T12:00:02Z\n\nnothing to commit"}` + "\n"
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(step2)
	f.Close()

	p2, err := r.Tail()
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Items) != 1 || p2.Items[0].Tool == nil || !p2.Items[0].Tool.Done || p2.Items[0].Tool.Result != "nothing to commit" {
		t.Fatalf("agy incremental tail = %+v", p2.Items)
	}
}

func TestOmpHTMLAskFormAndAnswers(t *testing.T) {
	html := `<form><fieldset><legend>Choose target</legend><label><input type="radio" name="target" value="macos">macOS</label><label><input type="radio" name="target" value="linux">Linux</label></fieldset></form>`
	qs := ParsePiAskHTML(html)
	if len(qs) != 1 || qs[0].Question != "Choose target" || len(qs[0].Options) != 2 || qs[0].Options[0].Label != "macOS" {
		t.Fatalf("ParsePiAskHTML = %+v", qs)
	}
	in := map[string]any{"questions": askQuestionsToInput(qs)}
	formatted := FormatPiAskAnswers(`User answers: {"target":"macOS"}`, nil, in)
	if formatted != `Your questions have been answered: "Choose target"="macOS". You can now continue with these answers in mind.` {
		t.Fatalf("FormatPiAskAnswers = %q", formatted)
	}
}

func TestTailResetsOnFileTruncation(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "trunc.jsonl")
	l1 := `{"type":"user","uuid":"u1","timestamp":"2026-12-20T10:00:00Z","message":{"role":"user","content":"First long message padding padding padding"}}` + "\n"
	l2 := `{"type":"user","uuid":"u2","timestamp":"2026-12-20T10:00:01Z","message":{"role":"user","content":"Second long message padding padding padding"}}` + "\n"
	if err := os.WriteFile(file, []byte(l1+l2), 0o600); err != nil {
		t.Fatal(err)
	}

	r, err := DefaultRegistry().Open(core.AgentClaude, file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadInitial(20); err != nil {
		t.Fatal(err)
	}

	// Truncate and write a smaller fresh session.
	fresh := `{"type":"user","uuid":"u-new","timestamp":"2026-12-20T10:05:00Z","message":{"role":"user","content":"Fresh"}}` + "\n"
	if err := os.WriteFile(file, []byte(fresh), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := r.Tail()
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 1 || p.Items[0].ID != "u-new" || r.Offset() != int64(len(fresh)) {
		t.Fatalf("truncated tail = %+v, offset=%d", p, r.Offset())
	}
}

// Codex shows a failed turn only on its screen, but logs it: the chat must tell.
func TestCodexTurnEnd(t *testing.T) {
	const (
		started = `{"timestamp":"2026-12-25T10:00:00Z","type":"event_msg","payload":{"type":"task_started"}}` + "\n" +
			`{"timestamp":"2026-12-25T10:00:00Z","type":"turn_context","payload":{"model":"m","effort":"low","cwd":"/p","approval_policy":"on-request","sandbox_policy":{"type":"workspace-write"}}}` + "\n" +
			`{"timestamp":"2026-12-25T10:00:00Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"m","reasoning_effort":"high","cwd":"/p"}}}` + "\n"
		failed = `{"timestamp":"2026-12-25T10:00:05Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":null,"error":{"message":"unexpected status 401 Unauthorized"}}}` + "\n"
		ended  = `{"timestamp":"2026-12-25T10:00:05Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"ok"}}` + "\n"
	)
	c := NewCodexParser()

	open := c.ReadSettings([]byte(started), nil, "")
	if open.TurnOpenedAt.IsZero() || open.PermissionMode != core.PermissionAuto || open.Effort != "high" {
		t.Errorf("during the turn: %+v", open)
	}
	for _, tail := range []string{started + failed, started + ended} {
		if got := c.ReadSettings([]byte(tail), nil, ""); !got.TurnOpenedAt.IsZero() {
			t.Errorf("turn still open after its end: %+v", got)
		}
	}

	items := c.ParseLines([]byte(started+failed), &ParseState{})
	if len(items) != 1 || items[0].Kind != core.ItemNotice || items[0].Text != "Codex stopped: unexpected status 401 Unauthorized" {
		t.Errorf("failed turn: %+v", items)
	}
	if items := c.ParseLines([]byte(started+ended), &ParseState{}); len(items) != 0 {
		t.Errorf("finished turn: %+v", items)
	}
}
