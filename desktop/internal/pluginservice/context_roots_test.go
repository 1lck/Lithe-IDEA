package pluginservice

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestWorkspaceRootsTrackEachOpenContext(t *testing.T) {
	state := t.TempDir()
	first, second := newWorkspaceContexts(state), newWorkspaceContexts(state)
	t.Cleanup(first.CloseAll)
	t.Cleanup(second.CloseAll)
	alpha, beta := filepath.Join(t.TempDir(), "alpha"), filepath.Join(t.TempDir(), "beta")
	first.Open(alpha)
	first.Open(alpha) // Opening the same context twice retains one owner.
	second.Open(alpha)
	second.Open(beta)
	if got := first.workspaceRoots(); len(got) != 2 {
		t.Fatalf("shared open roots = %v", got)
	}
	if _, local := first.List(); len(local) != 1 || local[0].Path != alpha {
		t.Fatalf("shared runtime facts changed plugin context visibility: %v", local)
	}
	first.Close(alpha)
	first.Close(alpha)
	if got := first.workspaceRoots(); len(got) != 2 {
		t.Fatalf("closing one owner removed another workbench's roots: %v", got)
	}
	snapshot := first.workspaceRoots()
	second.CloseAll()
	second.CloseAll()
	if got := first.workspaceRoots(); len(got) != 0 {
		t.Fatalf("closed contexts retained roots: %v", got)
	}
	if len(snapshot) != 2 {
		t.Fatalf("closing contexts mutated an in-flight snapshot: %v", snapshot)
	}
	first.Open(beta)
	if got := second.workspaceRoots(); !reflect.DeepEqual(got, []string{beta}) {
		t.Fatalf("reopened roots = %v", got)
	}
	independent := newWorkspaceContexts(t.TempDir())
	if got := independent.workspaceRoots(); len(got) != 0 {
		t.Fatalf("roots crossed independent plugin state directories: %v", got)
	}
}

func TestOpenPreservesHostSecretPersistErrorsWithoutLeakingSecret(t *testing.T) {
	t.Run("mkdir failure", func(t *testing.T) {
		stateFile := filepath.Join(t.TempDir(), "state-as-file")
		if err := os.WriteFile(stateFile, []byte("not a directory"), 0o600); err != nil {
			t.Fatal(err)
		}
		contexts := newWorkspaceContexts(stateFile)
		if contexts.secretErr == nil {
			t.Fatal("secretErr = nil, want MkdirAll error")
		}
		if strings.Contains(contexts.secretErr.Error(), string(contexts.secret)) || strings.Contains(contexts.secretErr.Error(), hex.EncodeToString(contexts.secret)) {
			t.Fatalf("secretErr leaked host secret: %v", contexts.secretErr)
		}
		if first, second := contexts.RootID("dev.lithe.test.one", "/repo"), contexts.RootID("dev.lithe.test.one", "/repo"); first != second || first == "" {
			t.Fatalf("RootID not stable in memory after persist error: %q vs %q", first, second)
		}
	})

	t.Run("write failure via Open", func(t *testing.T) {
		root := t.TempDir()
		secretDir := filepath.Join(root, pluginpkg.StateDirectory, "host-secret")
		if err := os.MkdirAll(secretDir, 0o700); err != nil {
			t.Fatal(err)
		}
		service, err := Open(&fakeKernel{}, store.At(t.TempDir()), root)
		if err != nil {
			t.Fatalf("Open failed when host-secret could not be written: %v", err)
		}
		t.Cleanup(func() { service.DetachWorkspaces()() })
		secretErr := service.HostSecretError()
		if secretErr == nil {
			t.Fatal("HostSecretError = nil, want WriteFile error")
		}
		if strings.Contains(secretErr.Error(), string(service.Contexts.secret)) || strings.Contains(secretErr.Error(), hex.EncodeToString(service.Contexts.secret)) {
			t.Fatalf("HostSecretError leaked host secret: %v", secretErr)
		}
	})
}
