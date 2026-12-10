package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestPlanHistoryEventMatchesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("history/event-plan-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Events []struct {
			Event     string                `json:"event"`
			Snapshots []HistorySnapshotPlan `json:"snapshots"`
		} `json:"events"`
		UnknownEvents []string `json:"unknownEvents"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Events {
		t.Run("event/"+tc.Event, func(t *testing.T) {
			got, err := client.PlanHistoryEvent(ctx, tc.Event)
			if err != nil {
				t.Fatalf("PlanHistoryEvent(%q): %v", tc.Event, err)
			}
			if !reflect.DeepEqual(got, tc.Snapshots) {
				t.Fatalf("PlanHistoryEvent(%q) = %+v, want %+v", tc.Event, got, tc.Snapshots)
			}
		})
	}
	for _, unknown := range fixture.UnknownEvents {
		t.Run("unknown/"+unknown, func(t *testing.T) {
			_, err := client.PlanHistoryEvent(ctx, unknown)
			requireCode(t, err, CodeInvalidRequest)
		})
	}
}

func TestHistoryLifecycleRenameDeleteDedupAndClear(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("history/basic.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Path    string   `json:"path"`
		Reasons []string `json:"reasons"`
		Rules   struct {
			DeduplicateLatestContent bool `json:"deduplicateLatestContent"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Reasons) < 2 {
		t.Fatalf("fixture reasons = %v, want at least 2 entries", fixture.Reasons)
	}

	client := NewClient()
	ctx := testContext(t)
	workspaceRoot := t.TempDir()
	storageRoot := t.TempDir()
	actor := &HistoryActor{Kind: HistoryActorUser}

	contents := make([]string, len(fixture.Reasons))
	for i, reason := range fixture.Reasons {
		contents[i] = fmt.Sprintf("snapshot-%d-%s\n", i, reason)
		entry, err := client.RecordHistory(ctx, workspaceRoot, storageRoot, fixture.Path, reason, contents[i], actor, HistoryPolicy{})
		if err != nil {
			t.Fatalf("RecordHistory(%s): %v", reason, err)
		}
		if entry == nil || entry.Reason != reason || entry.RelativePath != fixture.Path {
			t.Fatalf("RecordHistory(%s) = %+v", reason, entry)
		}
	}

	if fixture.Rules.DeduplicateLatestContent {
		dup, err := client.RecordHistory(ctx, workspaceRoot, storageRoot, fixture.Path, "saved", contents[len(contents)-1], actor, HistoryPolicy{})
		if err != nil {
			t.Fatalf("RecordHistory duplicate: %v", err)
		}
		if dup != nil {
			t.Fatalf("duplicate snapshot was recorded: %+v", dup)
		}
	}

	entries, err := client.HistoryEntries(ctx, workspaceRoot, storageRoot, fixture.Path)
	if err != nil {
		t.Fatalf("HistoryEntries: %v", err)
	}
	if len(entries) != len(fixture.Reasons) {
		t.Fatalf("HistoryEntries len = %d, want %d", len(entries), len(fixture.Reasons))
	}
	for i, entry := range entries {
		origIdx := len(fixture.Reasons) - 1 - i
		if entry.Reason != fixture.Reasons[origIdx] {
			t.Fatalf("entries[%d].Reason = %q, want %q (newest first)", i, entry.Reason, fixture.Reasons[origIdx])
		}
		if entry.ByteCount != len(contents[origIdx]) {
			t.Fatalf("entries[%d].ByteCount = %d, want %d", i, entry.ByteCount, len(contents[origIdx]))
		}
		text, err := client.HistoryContent(ctx, storageRoot, entry.ContentPath)
		if err != nil {
			t.Fatalf("HistoryContent(%s): %v", entry.ContentPath, err)
		}
		if text != contents[origIdx] {
			t.Fatalf("HistoryContent(%d) = %q, want %q", i, text, contents[origIdx])
		}
	}

	targetID := entries[0].ID
	if err := client.RenameHistory(ctx, storageRoot, fixture.Path, targetID, "checkpoint"); err != nil {
		t.Fatalf("RenameHistory(set): %v", err)
	}
	entries, err = client.HistoryEntries(ctx, workspaceRoot, storageRoot, fixture.Path)
	if err != nil {
		t.Fatal(err)
	}
	if entries[0].Label != "checkpoint" {
		t.Fatalf("Label after rename = %q, want %q", entries[0].Label, "checkpoint")
	}

	if err := client.RenameHistory(ctx, storageRoot, fixture.Path, targetID, ""); err != nil {
		t.Fatalf("RenameHistory(clear): %v", err)
	}
	entries, err = client.HistoryEntries(ctx, workspaceRoot, storageRoot, fixture.Path)
	if err != nil {
		t.Fatal(err)
	}
	if entries[0].Label != "" {
		t.Fatalf("Label after clearing = %q, want empty", entries[0].Label)
	}

	if err := client.DeleteHistory(ctx, storageRoot, fixture.Path, targetID); err != nil {
		t.Fatalf("DeleteHistory: %v", err)
	}
	entries, err = client.HistoryEntries(ctx, workspaceRoot, storageRoot, fixture.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(fixture.Reasons)-1 {
		t.Fatalf("entries len after delete = %d, want %d", len(entries), len(fixture.Reasons)-1)
	}
	if slices.ContainsFunc(entries, func(e HistoryEntry) bool { return e.ID == targetID }) {
		t.Fatalf("deleted snapshot %q still listed", targetID)
	}

	usage, err := client.LocalHistoryUsage(ctx, storageRoot, 0)
	if err != nil {
		t.Fatalf("LocalHistoryUsage: %v", err)
	}
	if usage.UsedBytes == 0 || usage.LimitBytes != 100<<20 {
		t.Fatalf("LocalHistoryUsage = %+v, want UsedBytes > 0 and LimitBytes == 100 MiB", usage)
	}

	if err := client.ClearHistory(ctx, storageRoot); err != nil {
		t.Fatalf("ClearHistory: %v", err)
	}
	entries, err = client.HistoryEntries(ctx, workspaceRoot, storageRoot, fixture.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("entries after ClearHistory = %+v, want empty", entries)
	}
	usage, err = client.LocalHistoryUsage(ctx, storageRoot, 0)
	if err != nil {
		t.Fatal(err)
	}
	if usage.UsedBytes != 0 {
		t.Fatalf("UsedBytes after ClearHistory = %d, want 0", usage.UsedBytes)
	}
}

func TestRelocateHistoryMatchesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("history/relocation-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Source      string   `json:"source"`
			Destination string   `json:"destination"`
			Files       []string `json:"files"`
		} `json:"cases"`
		Unaffected string `json:"unaffected"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}

	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.Source+"->"+tc.Destination, func(t *testing.T) {
			workspaceRoot := t.TempDir()
			storageRoot := t.TempDir()
			for _, file := range tc.Files {
				if _, err := client.RecordHistory(ctx, workspaceRoot, storageRoot, file, "saved", "body:"+file, nil, HistoryPolicy{}); err != nil {
					t.Fatalf("RecordHistory(%s): %v", file, err)
				}
			}
			if _, err := client.RecordHistory(ctx, workspaceRoot, storageRoot, fixture.Unaffected, "saved", "untouched", nil, HistoryPolicy{}); err != nil {
				t.Fatalf("RecordHistory(%s): %v", fixture.Unaffected, err)
			}

			if err := client.RelocateHistory(ctx, storageRoot, tc.Source, tc.Destination); err != nil {
				t.Fatalf("RelocateHistory: %v", err)
			}

			for _, src := range tc.Files {
				oldEntries, err := client.HistoryEntries(ctx, workspaceRoot, storageRoot, src)
				if err != nil {
					t.Fatal(err)
				}
				if len(oldEntries) != 0 {
					t.Fatalf("source %q still has %d entries after relocate", src, len(oldEntries))
				}
				dest := tc.Destination
				if src != tc.Source {
					dest = tc.Destination + strings.TrimPrefix(src, tc.Source)
				}
				newEntries, err := client.HistoryEntries(ctx, workspaceRoot, storageRoot, dest)
				if err != nil {
					t.Fatal(err)
				}
				if len(newEntries) != 1 || newEntries[0].RelativePath != dest {
					t.Fatalf("destination %q entries = %+v", dest, newEntries)
				}
				text, err := client.HistoryContent(ctx, storageRoot, newEntries[0].ContentPath)
				if err != nil || text != "body:"+src {
					t.Fatalf("HistoryContent(%q) = %q, err=%v", dest, text, err)
				}
			}

			kept, err := client.HistoryEntries(ctx, workspaceRoot, storageRoot, fixture.Unaffected)
			if err != nil || len(kept) != 1 {
				t.Fatalf("unaffected %q entries = %+v, err=%v", fixture.Unaffected, kept, err)
			}
		})
	}
}

func TestSnapshotHistoryBatchAndActorsMatchSharedFixture(t *testing.T) {
	requireGit(t)
	data, err := os.ReadFile(contractfixture.CoreFixture("history/snapshot-batch-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		RejectedReasons []string       `json:"rejectedReasons"`
		Actors          []HistoryActor `json:"actors"`
		RejectedActors  []HistoryActor `json:"rejectedActors"`
		Repository      struct {
			Base        map[string]string `json:"base"`
			OtherCommit struct {
				Write  map[string]string `json:"write"`
				Remove []string          `json:"remove"`
			} `json:"otherCommit"`
			MainCommit struct {
				Write  map[string]string `json:"write"`
				Remove []string          `json:"remove"`
			} `json:"mainCommit"`
			Working struct {
				Write map[string]string `json:"write"`
			} `json:"working"`
		} `json:"repository"`
		Cases []struct {
			Name   string   `json:"name"`
			Reason string   `json:"reason"`
			Paths  []string `json:"paths"`
			Vcs    *struct {
				Target         string `json:"target"`
				MergeBase      bool   `json:"mergeBase"`
				WorkingChanges bool   `json:"workingChanges"`
			} `json:"vcs"`
			Recorded []string `json:"recorded"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}

	client := NewClient()
	ctx := testContext(t)

	t.Run("actors", func(t *testing.T) {
		workspaceRoot := t.TempDir()
		storageRoot := t.TempDir()
		for i, actor := range fixture.Actors {
			a := actor
			entry, err := client.RecordHistory(ctx, workspaceRoot, storageRoot, "actor.txt", "saved", fmt.Sprintf("actor-%d", i), &a, HistoryPolicy{})
			if err != nil {
				t.Fatalf("RecordHistory(actor %+v): %v", actor, err)
			}
			if entry == nil || entry.Actor == nil || *entry.Actor != actor {
				t.Fatalf("recorded actor = %+v, want %+v", entry, actor)
			}
		}
		for _, actor := range fixture.RejectedActors {
			a := actor
			_, err := client.RecordHistory(ctx, workspaceRoot, storageRoot, "actor.txt", "saved", "rejected", &a, HistoryPolicy{})
			requireCode(t, err, CodeInvalidRequest)
		}
	})

	repo := newRepository(t)
	for rel, body := range fixture.Repository.Base {
		writeFile(t, filepath.Join(repo, filepath.FromSlash(rel)), body)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-m", "base")

	runGit(t, repo, "checkout", "-b", "other")
	for rel, body := range fixture.Repository.OtherCommit.Write {
		writeFile(t, filepath.Join(repo, filepath.FromSlash(rel)), body)
	}
	for _, rel := range fixture.Repository.OtherCommit.Remove {
		if err := os.Remove(filepath.Join(repo, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-m", "other")

	runGit(t, repo, "checkout", "main")
	for rel, body := range fixture.Repository.MainCommit.Write {
		writeFile(t, filepath.Join(repo, filepath.FromSlash(rel)), body)
	}
	for _, rel := range fixture.Repository.MainCommit.Remove {
		if err := os.Remove(filepath.Join(repo, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-m", "main")

	for rel, body := range fixture.Repository.Working.Write {
		writeFile(t, filepath.Join(repo, filepath.FromSlash(rel)), body)
	}

	t.Run("rejected-reasons", func(t *testing.T) {
		storageRoot := t.TempDir()
		for _, reason := range fixture.RejectedReasons {
			_, err := client.SnapshotHistoryBatch(ctx, repo, storageRoot, reason, []string{"b.txt"}, nil, nil, HistoryPolicy{})
			requireCode(t, err, CodeInvalidRequest)
		}
	})

	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			storageRoot := t.TempDir()
			var vcs *HistorySnapshotVcs
			if tc.Vcs != nil {
				vcs = &HistorySnapshotVcs{
					RepositoryRoot: repo,
					Target:         tc.Vcs.Target,
					MergeBase:      tc.Vcs.MergeBase,
					WorkingChanges: tc.Vcs.WorkingChanges,
				}
			}
			actor := &HistoryActor{Kind: HistoryActorUser}
			batch, err := client.SnapshotHistoryBatch(ctx, repo, storageRoot, tc.Reason, tc.Paths, vcs, actor, HistoryPolicy{})
			if err != nil {
				t.Fatalf("SnapshotHistoryBatch(%s): %v", tc.Name, err)
			}
			if batch.OperationID == "" {
				t.Fatal("SnapshotHistoryBatch returned empty OperationID")
			}
			var gotPaths []string
			for _, e := range batch.Entries {
				gotPaths = append(gotPaths, e.RelativePath)
			}
			slices.Sort(gotPaths)
			want := slices.Clone(tc.Recorded)
			slices.Sort(want)
			if !slices.Equal(gotPaths, want) {
				t.Fatalf("recorded paths = %v, want %v", gotPaths, want)
			}

			dirEvents, err := client.HistoryDirectoryEvents(ctx, repo, storageRoot, "", false)
			if err != nil {
				t.Fatalf("HistoryDirectoryEvents: %v", err)
			}
			idx := slices.IndexFunc(dirEvents.Events, func(ev HistoryDirectoryEvent) bool {
				return ev.ID == batch.OperationID
			})
			if idx < 0 || !dirEvents.Events[idx].Batch || dirEvents.Events[idx].Reason != tc.Reason {
				t.Fatalf("directory events missing batch %q: %+v", batch.OperationID, dirEvents.Events)
			}
		})
	}

	t.Run("directory-events-deleted-files", func(t *testing.T) {
		storageRoot := t.TempDir()
		actor := &HistoryActor{Kind: HistoryActorUser}
		batch, err := client.SnapshotHistoryBatch(ctx, repo, storageRoot, "beforeDelete", []string{"dir", "b.txt"}, nil, actor, HistoryPolicy{})
		if err != nil {
			t.Fatalf("SnapshotHistoryBatch: %v", err)
		}
		if err := os.Remove(filepath.Join(repo, "b.txt")); err != nil {
			t.Fatal(err)
		}
		deleted, err := client.HistoryDirectoryEvents(ctx, repo, storageRoot, "", true)
		if err != nil {
			t.Fatalf("HistoryDirectoryEvents(deletedOnly): %v", err)
		}
		if !slices.Equal(deleted.DeletedPaths, []string{"b.txt"}) {
			t.Fatalf("DeletedPaths = %v, want [b.txt]", deleted.DeletedPaths)
		}
		if len(deleted.Events) != 1 || deleted.Events[0].ID != batch.OperationID || !deleted.Events[0].Batch ||
			len(deleted.Events[0].Entries) != 1 || deleted.Events[0].Entries[0].RelativePath != "b.txt" || deleted.Events[0].Entries[0].Exists {
			t.Fatalf("deletedOnly events = %+v, want single batch with deleted b.txt", deleted.Events)
		}
		subEvents, err := client.HistoryDirectoryEvents(ctx, repo, storageRoot, "dir", false)
		if err != nil {
			t.Fatalf("HistoryDirectoryEvents(dir): %v", err)
		}
		if len(subEvents.DeletedPaths) != 0 || len(subEvents.Events) != 1 || len(subEvents.Events[0].Entries) != 2 {
			t.Fatalf("subdirectory events = %+v, want 2 dir entries and no deletedPaths", subEvents)
		}
	})
}
