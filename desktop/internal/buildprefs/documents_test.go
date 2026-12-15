package buildprefs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestReadRejectsCorruptTeamAndLocalDocuments(t *testing.T) {
	t.Run("corrupt team document", func(t *testing.T) {
		for _, bad := range []string{`{invalid`, ``} {
			root := t.TempDir()
			teamPath := filepath.Join(root, filepath.FromSlash(TeamFile))
			if err := os.MkdirAll(filepath.Dir(teamPath), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(teamPath, []byte(bad), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Read(context.Background(), nil, root); err == nil {
				t.Fatalf("expected Read error for corrupt team document %q", bad)
			}
		}
	})

	t.Run("corrupt local document", func(t *testing.T) {
		for _, bad := range []string{`{invalid`, `[]`, `null`} {
			storeDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(storeDir, LocalFile), []byte(bad), 0o600); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			if _, err := Read(context.Background(), store.At(storeDir), root); err == nil {
				t.Fatalf("expected Read error for corrupt local document %q", bad)
			}
		}
	})
}

func TestReadLeavesStoreDirectoryUncreated(t *testing.T) {
	storeDir := filepath.Join(t.TempDir(), "missing-store-dir")
	root := t.TempDir()
	docs, err := Read(context.Background(), store.At(storeDir), root)
	if err != nil {
		t.Fatalf("Read returned error: %v", err)
	}
	if string(docs.Team) != string(emptyTeam) || string(docs.Local) != string(EmptyLocal) {
		t.Fatalf("unexpected default docs: team=%s local=%s", docs.Team, docs.Local)
	}
	if _, err := os.Stat(storeDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected Read not to create store dir, stat err = %v", err)
	}
}

func TestUpdateLocalPreservesCorruptLocalDocument(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{name: "invalid syntax", raw: `{corrupt`},
		{name: "array", raw: `[1,2,3]`},
		{name: "null", raw: `null`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storeDir := t.TempDir()
			localPath := filepath.Join(storeDir, LocalFile)
			if err := os.WriteFile(localPath, []byte(tc.raw), 0o600); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			editCalled := false
			err := UpdateLocal(context.Background(), store.At(storeDir), root, func(context.Context, Documents) (json.RawMessage, bool, error) {
				editCalled = true
				return json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"a":{}}}}`), true, nil
			})
			if err == nil {
				t.Fatal("expected UpdateLocal error on corrupt local file")
			}
			if editCalled {
				t.Fatal("edit callback must not be called when local file fails to decode")
			}
			got, readErr := os.ReadFile(localPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(got) != tc.raw {
				t.Fatalf("corrupt local file was overwritten: got %q, want %q", string(got), tc.raw)
			}
		})
	}

	t.Run("corrupt team document leaves existing local file intact", func(t *testing.T) {
		storeDir := t.TempDir()
		root := t.TempDir()
		teamPath := filepath.Join(root, filepath.FromSlash(TeamFile))
		if err := os.MkdirAll(filepath.Dir(teamPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(teamPath, []byte(`{bad-team`), 0o600); err != nil {
			t.Fatal(err)
		}
		editCalled := false
		err := UpdateLocal(context.Background(), store.At(storeDir), root, func(context.Context, Documents) (json.RawMessage, bool, error) {
			editCalled = true
			return json.RawMessage(`{"version":1,"document":{"version":1,"systems":{}}}`), true, nil
		})
		if err == nil {
			t.Fatal("expected UpdateLocal error on corrupt team file")
		}
		if editCalled {
			t.Fatal("edit callback must not be called when team file fails to decode")
		}
		if _, statErr := os.Stat(filepath.Join(storeDir, LocalFile)); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("expected no local file written on corrupt team file, stat err = %v", statErr)
		}
	})
}

func TestUpdateLocalSerializesConcurrentProjectsWithoutLostUpdates(t *testing.T) {
	storeDir := t.TempDir()
	storeA := store.At(storeDir)
	storeB := store.At(storeDir)
	rootA := filepath.Join(t.TempDir(), "proj-a")
	rootB := filepath.Join(t.TempDir(), "proj-b")

	var orderMu sync.Mutex
	var order []string
	recordOrder := func(step string) {
		orderMu.Lock()
		order = append(order, step)
		orderMu.Unlock()
	}

	firstEntered := make(chan struct{})
	firstGate := make(chan struct{})
	releaseFirst := sync.OnceFunc(func() { close(firstGate) })
	defer releaseFirst()

	secondEntered := make(chan struct{})
	secondDone := make(chan error, 1)
	firstDone := make(chan error, 1)

	docA := json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"alpha":{"options":{"opt":"a"}}}}}`)
	docB := json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"beta":{"options":{"opt":"b"}}}}}`)

	go func() {
		firstDone <- UpdateLocal(context.Background(), storeA, rootA, func(_ context.Context, docs Documents) (json.RawMessage, bool, error) {
			recordOrder("first:enter")
			close(firstEntered)
			<-firstGate
			recordOrder("first:exit")
			return docA, true, nil
		})
	}()

	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	select {
	case <-firstEntered:
	case <-deadline.C:
		t.Fatal("first UpdateLocal did not enter edit")
	}

	go func() {
		secondDone <- UpdateLocal(context.Background(), storeB, rootB, func(_ context.Context, docs Documents) (json.RawMessage, bool, error) {
			recordOrder("second:enter")
			close(secondEntered)
			return docB, true, nil
		})
	}()

	// While first holds the lock, second must not enter edit.
	select {
	case <-secondEntered:
		t.Fatal("second UpdateLocal entered edit while first still held the lock")
	default:
	}

	releaseFirst()

	waitDeadline := time.NewTimer(5 * time.Second)
	defer waitDeadline.Stop()
	for i := 0; i < 2; i++ {
		select {
		case err := <-firstDone:
			if err != nil {
				t.Fatalf("first UpdateLocal failed: %v", err)
			}
		case err := <-secondDone:
			if err != nil {
				t.Fatalf("second UpdateLocal failed: %v", err)
			}
		case <-waitDeadline.C:
			t.Fatal("timed out waiting for serialized UpdateLocal calls")
		}
	}

	orderMu.Lock()
	gotOrder := slices.Clone(order)
	orderMu.Unlock()
	if !slices.Equal(gotOrder, []string{"first:enter", "first:exit", "second:enter"}) {
		t.Fatalf("UpdateLocal order = %v, want [first:enter first:exit second:enter]", gotOrder)
	}

	gotA, err := Read(context.Background(), store.At(storeDir), rootA)
	if err != nil {
		t.Fatal(err)
	}
	gotB, err := Read(context.Background(), store.At(storeDir), rootB)
	if err != nil {
		t.Fatal(err)
	}
	compact := func(raw json.RawMessage) string {
		var buf bytes.Buffer
		if err := json.Compact(&buf, raw); err != nil {
			t.Fatalf("compact %s: %v", raw, err)
		}
		return buf.String()
	}
	if compact(gotA.Local) != compact(docA) {
		t.Fatalf("project A local = %s, want %s", gotA.Local, docA)
	}
	if compact(gotB.Local) != compact(docB) {
		t.Fatalf("project B local = %s, want %s", gotB.Local, docB)
	}
}

func TestUpdateLocalRespectsContextCancellationWhileWaiting(t *testing.T) {
	storeDir := t.TempDir()
	prefs := store.At(storeDir)
	rootA := filepath.Join(t.TempDir(), "proj-a")
	rootB := filepath.Join(t.TempDir(), "proj-b")

	firstEntered := make(chan struct{})
	firstGate := make(chan struct{})
	releaseFirst := sync.OnceFunc(func() { close(firstGate) })
	defer releaseFirst()

	firstDone := make(chan error, 1)
	go func() {
		firstDone <- UpdateLocal(context.Background(), prefs, rootA, func(context.Context, Documents) (json.RawMessage, bool, error) {
			close(firstEntered)
			<-firstGate
			return EmptyLocal, false, nil
		})
	}()

	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	select {
	case <-firstEntered:
	case <-deadline.C:
		t.Fatal("first UpdateLocal did not acquire lock")
	}

	waitCtx, cancel := context.WithCancel(context.Background())
	secondErr := make(chan error, 1)
	var secondEditCalled atomic.Bool
	go func() {
		secondErr <- UpdateLocal(waitCtx, prefs, rootB, func(context.Context, Documents) (json.RawMessage, bool, error) {
			secondEditCalled.Store(true)
			return EmptyLocal, true, nil
		})
	}()

	cancel()
	cancelDeadline := time.NewTimer(2 * time.Second)
	defer cancelDeadline.Stop()
	select {
	case err := <-secondErr:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled waiter err = %v, want context.Canceled", err)
		}
	case <-cancelDeadline.C:
		t.Fatal("waiting UpdateLocal did not stop promptly on context cancellation")
	}
	if secondEditCalled.Load() {
		t.Fatal("cancelled waiter must not invoke edit callback")
	}

	releaseFirst()
	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatalf("first UpdateLocal failed: %v", err)
		}
	case <-deadline.C:
		t.Fatal("first UpdateLocal did not finish")
	}

	lockKey := filepath.Clean(prefs.Path(LocalLockFile))
	localLocks.mu.Lock()
	_, remaining := localLocks.entries[lockKey]
	localLocks.mu.Unlock()
	if remaining {
		t.Fatalf("expected lock entry %q to be pruned after zero refs", lockKey)
	}
}

func TestUpdateLocalDoesNotSaveOnCancelledContextOrSaveFalse(t *testing.T) {
	storeDir := t.TempDir()
	prefs := store.At(storeDir)
	root := t.TempDir()

	if err := UpdateLocal(context.Background(), prefs, root, func(context.Context, Documents) (json.RawMessage, bool, error) {
		return json.RawMessage(`{"version":1}`), false, nil
	}); err != nil {
		t.Fatalf("no-op UpdateLocal failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(storeDir, LocalFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("save=false should not write %s, stat err = %v", LocalFile, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	err := UpdateLocal(ctx, prefs, root, func(context.Context, Documents) (json.RawMessage, bool, error) {
		cancel()
		return json.RawMessage(`{"version":1}`), true, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled post-edit UpdateLocal err = %v, want context.Canceled", err)
	}
	if _, statErr := os.Stat(filepath.Join(storeDir, LocalFile)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("cancelled context should not write %s, stat err = %v", LocalFile, statErr)
	}
}

type gatedLocalStore struct {
	inner  *store.Store
	onLoad func()
	onSave func()
}

func (g *gatedLocalStore) Dir() string             { return g.inner.Dir() }
func (g *gatedLocalStore) Path(name string) string { return g.inner.Path(name) }
func (g *gatedLocalStore) Load(name string, value any) (bool, error) {
	if g.onLoad != nil {
		g.onLoad()
	}
	return g.inner.Load(name, value)
}
func (g *gatedLocalStore) Save(name string, value any) error {
	if g.onSave != nil {
		g.onSave()
	}
	return g.inner.Save(name, value)
}

func TestWriteLocalSerializesAndPreservesCorruptFile(t *testing.T) {
	t.Run("preserves corrupt local file", func(t *testing.T) {
		for _, corrupt := range []string{`{bad`, `[]`, `null`} {
			storeDir := t.TempDir()
			localPath := filepath.Join(storeDir, LocalFile)
			if err := os.WriteFile(localPath, []byte(corrupt), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := WriteLocal(context.Background(), store.At(storeDir), t.TempDir(), json.RawMessage(`{"version":1}`)); err == nil {
				t.Fatalf("expected WriteLocal error on corrupt local file %q", corrupt)
			}
			got, err := os.ReadFile(localPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != corrupt {
				t.Fatalf("corrupt local file %q was overwritten: got %q", corrupt, string(got))
			}
		}
	})

	t.Run("serializes concurrently with UpdateLocal", func(t *testing.T) {
		storeDir := t.TempDir()
		prefs := store.At(storeDir)
		rootA := filepath.Join(t.TempDir(), "proj-a")
		rootB := filepath.Join(t.TempDir(), "proj-b")
		docA := json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"alpha":{"options":{"opt":"a"}}}}}`)
		docB := json.RawMessage(`{"version":1,"document":{"version":1,"systems":{"beta":{"options":{"opt":"b"}}}}}`)

		var orderMu sync.Mutex
		var order []string
		record := func(step string) {
			orderMu.Lock()
			order = append(order, step)
			orderMu.Unlock()
		}

		writeEntered := make(chan struct{})
		writeGate := make(chan struct{})
		releaseWrite := sync.OnceFunc(func() { close(writeGate) })
		defer releaseWrite()

		gated := &gatedLocalStore{
			inner: prefs,
			onLoad: func() {
				record("write:load")
				close(writeEntered)
				<-writeGate
			},
			onSave: func() {
				record("write:save")
			},
		}

		writeDone := make(chan error, 1)
		go func() {
			writeDone <- WriteLocal(context.Background(), gated, rootA, docA)
		}()

		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		select {
		case <-writeEntered:
		case <-deadline.C:
			t.Fatal("WriteLocal did not acquire lock")
		}

		updateEntered := make(chan struct{})
		updateDone := make(chan error, 1)
		go func() {
			updateDone <- UpdateLocal(context.Background(), prefs, rootB, func(context.Context, Documents) (json.RawMessage, bool, error) {
				record("update:enter")
				close(updateEntered)
				record("update:exit")
				return docB, true, nil
			})
		}()

		select {
		case <-updateEntered:
			t.Fatal("UpdateLocal entered edit while WriteLocal still held the lock")
		default:
		}

		releaseWrite()

		waitDeadline := time.NewTimer(5 * time.Second)
		defer waitDeadline.Stop()
		for i := 0; i < 2; i++ {
			select {
			case err := <-writeDone:
				if err != nil {
					t.Fatalf("WriteLocal failed: %v", err)
				}
			case err := <-updateDone:
				if err != nil {
					t.Fatalf("UpdateLocal failed: %v", err)
				}
			case <-waitDeadline.C:
				t.Fatal("timed out waiting for WriteLocal and UpdateLocal")
			}
		}

		orderMu.Lock()
		gotOrder := slices.Clone(order)
		orderMu.Unlock()
		wantOrder := []string{"write:load", "write:save", "update:enter", "update:exit"}
		if !slices.Equal(gotOrder, wantOrder) {
			t.Fatalf("order = %v, want %v", gotOrder, wantOrder)
		}

		gotA, err := Read(context.Background(), store.At(storeDir), rootA)
		if err != nil {
			t.Fatal(err)
		}
		gotB, err := Read(context.Background(), store.At(storeDir), rootB)
		if err != nil {
			t.Fatal(err)
		}
		compact := func(raw json.RawMessage) string {
			var buf bytes.Buffer
			if err := json.Compact(&buf, raw); err != nil {
				t.Fatalf("compact %s: %v", raw, err)
			}
			return buf.String()
		}
		if compact(gotA.Local) != compact(docA) {
			t.Fatalf("project A local = %s, want %s", gotA.Local, docA)
		}
		if compact(gotB.Local) != compact(docB) {
			t.Fatalf("project B local = %s, want %s", gotB.Local, docB)
		}
	})
}
