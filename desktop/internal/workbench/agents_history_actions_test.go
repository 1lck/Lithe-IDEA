package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestAgentArchiveLeavesInstalledPackageUnchanged(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := agents.NewClient(core.NewClient())
	if _, err := client.ConfigureRecords(ctx, config); err != nil {
		t.Fatal(err)
	}
	ctx = core.WithOrigin(ctx, core.Origin{Operation: core.NewOperation(), Trigger: "agents.history.archive"})
	path := filepath.Join(config.DataDirectory, "archived-sessions.json")
	installedpackagetest.Outside(t, config.CacheDirectory)
	installedpackagetest.Outside(t, path)
	const agent = "dev.lithe.test.agent/sample"
	for _, archived := range []bool{true, false} {
		if err := client.Archive(ctx, agent, "test-session", archived); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var saved struct {
			Sessions map[string]map[string]int64 `json:"sessions"`
		}
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		if _, ok := saved.Sessions[agent]["test-session"]; ok != archived {
			t.Fatalf("persisted archive mark = %v, want %v", ok, archived)
		}
	}
}

type historyActionCore struct {
	mu      sync.Mutex
	session agents.RecordedSession
	plan    agents.SessionFiles
	failure error
}

func (f *historyActionCore) Execute(ctx context.Context, command string, params, result any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch command {
	case "agentSessions.archive", "agentSessions.files":
		req := params.(map[string]any)
		if req["agent"] != f.session.Agent || req["sessionID"] != f.session.SessionID || core.OriginOf(ctx).Operation == "" {
			return errors.New("missing user operation or wrong session")
		}
		if command == "agentSessions.files" {
			*result.(*agents.SessionFiles) = f.plan
			return nil
		}
		if f.failure != nil {
			return f.failure
		}
		f.session.Archived = req["archived"].(bool)
		return nil
	case "agentSessions.list":
		q := params.(agents.ListQuery)
		page := result.(*agents.SessionList)
		if q.Archived == "only" && f.session.Archived || q.Archived == "hide" && !f.session.Archived {
			page.Sessions, page.Total = []agents.RecordedSession{f.session}, 1
		}
		return nil
	}
	return errors.New("unexpected history action")
}

func historyActionFiles(t *testing.T, count int) *historyActionCore {
	t.Helper()
	f := &historyActionCore{session: recordedSession(&recordCore{}, "Review totals")}
	f.session.FileCount = count
	f.plan.Trashable = true
	for i := 0; i < count; i++ {
		path := filepath.Join(t.TempDir(), "record.jsonl")
		if err := os.WriteFile(path, []byte("sample"), 0o600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		f.plan.Files = append(f.plan.Files, agents.SessionFile{Path: path, Generation: f.session.Generation,
			Size: uint64(info.Size()), ModifiedMs: info.ModTime().UnixMilli()})
	}
	f.session.Path = f.plan.Files[0].Path
	return f
}

func TestAgentHistoryRowArchiveRestoreAndCancelDelete(t *testing.T) {
	fake := historyActionFiles(t, 1)
	s := fake.session
	h := showAgentHistory(t, &recordCore{sessions: []agents.RecordedSession{s}})
	h.app.agentKernel = agents.NewClient(fake)
	state := &h.app.agentsView.history
	rowAction := func(label string) {
		t.Helper()
		at := center(h.shownText(s.Title))
		if err := h.driver.Move(at.X, at.Y); err != nil {
			t.Fatal(err)
		}
		h.settle()
		h.click(center(h.hitLabeled(h.shared(label))))
		h.settleUntil("history action and subsequent list reload", func() bool { return !state.mutating && !state.loading })
		if state.record != nil {
			t.Fatal("row action also opened the record")
		}
	}
	rowAction("desktop.agents.history.archive")
	if state.total != 0 || len(state.sessions) != 0 {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		t.Fatalf("archive click left %d sessions, persisted=%t loading=%t generation=%d failure=%q", len(state.sessions), fake.session.Archived, state.loading, state.generation, state.failure)
	}
	h.clickNamed(h.shared("desktop.agents.history.showArchived"))
	h.settle()
	if !state.archived || len(state.sessions) != 1 || !state.sessions[0].Archived {
		t.Fatal("archived session missing from archive")
	}
	rowAction("desktop.agents.history.unarchive")
	if len(state.sessions) != 0 {
		t.Fatal("restored session remained in archive")
	}
	h.clickNamed(h.shared("desktop.agents.history.showActive"))
	h.settle()
	rowAction("desktop.agents.history.delete")
	if state.removal == nil || !h.shows(h.shared("desktop.agents.history.deleteTitle")) {
		t.Fatal("missing confirmation")
	}
	h.clickNamed(h.shared("desktop.files.cancel"))
	h.settle()
	if _, err := os.Stat(s.Path); err != nil || state.removal != nil || len(state.sessions) != 1 {
		t.Fatalf("cancel changed the session or kept the dialog open: %v", err)
	}
	fake.mu.Lock()
	fake.failure = errors.New("write failed")
	fake.mu.Unlock()
	rowAction("desktop.agents.history.archive")
	if state.mutating || len(state.sessions) != 1 || state.sessions[0].Archived {
		t.Fatal("failed archive changed the list or blocked retries")
	}
}

func TestAgentHistoryRemovalRejectsSymlinkToOriginal(t *testing.T) {
	file := historyActionFiles(t, 1).plan.Files[0]
	original := file.Path + ".old"
	if err := os.Rename(file.Path, original); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(original, file.Path); err != nil {
		const privilegeNotHeld = syscall.Errno(1314) // Windows ERROR_PRIVILEGE_NOT_HELD
		if runtime.GOOS == "windows" && errors.Is(err, privilegeNotHeld) {
			t.Skipf("symlink permission unavailable: %v", err)
		}
		t.Fatal(err)
	}
	if _, err := historyFileInfo(file); !errors.Is(err, errHistoryChanged) {
		t.Fatalf("symlink to original: got %v, want errHistoryChanged", err)
	}
}

func TestAgentHistoryRemovalChecksAllFilesBeforeTrash(t *testing.T) {
	ctx := core.WithOrigin(context.Background(), core.Origin{Operation: core.NewOperation(), Trigger: "agents.history.delete"})
	for _, scenario := range []string{"changed", "replaced", "replaced-after-first", "shared", "incomplete", "revoked", "cancelled", "partial", "success"} {
		t.Run(scenario, func(t *testing.T) {
			fake := historyActionFiles(t, 2)
			client := agents.NewClient(fake)
			r, err := inspectHistoryRemoval(ctx, client, fake.session)
			if err != nil {
				t.Fatal(err)
			}
			last := r.files[1].Path
			confirm, cancel := context.WithCancel(ctx)
			defer cancel()
			want := 0
			replaceLast := func() {
				t.Helper()
				if err := os.Rename(last, last+".old"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(last, []byte("sample"), 0o600); err != nil {
					t.Fatal(err)
				}
				stamp := r.info[1].ModTime()
				if err := os.Chtimes(last, stamp, stamp); err != nil {
					t.Fatal(err)
				}
			}
			switch scenario {
			case "changed":
				if err := os.WriteFile(last, []byte("changed"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "replaced":
				replaceLast()
			case "replaced-after-first":
				want = 1
			case "shared":
				fake.plan.Files[1].OtherSessions = 1
			case "incomplete":
				fake.plan.Files = fake.plan.Files[:1]
			case "revoked":
				fake.plan.Trashable = false
			case "cancelled":
				cancel()
			case "partial":
				want = 1
			case "success":
				want = 2
			}
			calls := 0
			moved, err := r.trash(confirm, client, func(_ context.Context, path string) error {
				calls++
				if scenario == "partial" && path == last {
					return errors.New("trash unavailable")
				}
				if err := os.Rename(path, path+".trash"); err != nil {
					return err
				}
				if scenario == "replaced-after-first" && calls == 1 {
					replaceLast()
				}
				return nil
			})
			if (scenario == "replaced" || scenario == "replaced-after-first") && (!errors.Is(err, errHistoryChanged) || calls != want) {
				t.Fatalf("replacement: calls %d, error %v, want %d calls and errHistoryChanged", calls, err, want)
			}
			if moved != want || (err == nil) != (want == 2) || want == 0 && calls != 0 {
				t.Fatalf("moved %d, calls %d, error %v, want %d moved", moved, calls, err, want)
			}
			for i, file := range r.files {
				path := file.Path
				if i < want {
					path += ".trash"
				}
				if _, err := os.Stat(path); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestAgentHistoryArchiveFilterReachesSearchAndPages(t *testing.T) {
	for _, view := range []string{"hide", "only"} {
		fake := &historyQueryCore{hits: []agents.SearchHit{{Agent: "p/a", SessionID: "gone"}}}
		client := agents.NewClient(fake)
		req := agentHistoryRequest{scope: agentScopeAll, archived: view, offset: 100}
		if answer := runAgentHistory(context.Background(), client, nil, req); answer.err != nil {
			t.Fatal(answer.err)
		}
		req.query = "sample"
		answer := runAgentHistory(context.Background(), client, nil, req)
		if answer.err != nil || len(answer.sessions) != 0 || len(answer.hits) != 0 {
			t.Fatalf("stale hit escaped %s: %+v", view, answer)
		}
		if len(fake.lists) != 2 || fake.lists[0].Offset != 100 || fake.lists[0].Archived != view || fake.lists[1].Archived != view || len(fake.searches) != 1 || fake.searches[0].Archived != view {
			t.Fatalf("wrong archive query: %+v %+v", fake.lists, fake.searches)
		}
	}
}
