package pluginstate

import (
	"maps"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestExecutionChoicesOutliveTheStoreAndAutomaticDropsOne(t *testing.T) {
	dir := t.TempDir()
	want := map[string]core.NativeExecutionMode{}
	for _, step := range []struct {
		id   string
		mode core.NativeExecutionMode
	}{
		{"first", core.NativeExecutionIsolated}, {"second", core.NativeExecutionInProcess},
		{"first", core.NativeExecutionInProcess}, {"first", core.NativeExecutionAuto}, {"third", core.NativeExecutionAuto},
	} {
		if err := SetExecution(store.At(dir), step.id, step.mode); err != nil {
			t.Fatal(err)
		}
		if want[step.id] = step.mode; step.mode == core.NativeExecutionAuto {
			delete(want, step.id)
		}
		if got, err := Executions(store.At(dir)); err != nil || !maps.Equal(got, want) {
			t.Fatalf("after %+v: got %v, %v; want %v", step, got, err, want)
		}
	}
	if err := SetExecution(store.At(dir), "", core.NativeExecutionIsolated); err == nil {
		t.Error("a choice for no plugin was recorded")
	}
}

func TestDefaultExecutionPersistsAlongsidePluginChoices(t *testing.T) {
	dir := t.TempDir()
	preferences := store.At(dir)
	if err := SetExecution(preferences, "first", core.NativeExecutionIsolated); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []core.NativeExecutionMode{
		core.NativeExecutionInProcess,
		core.NativeExecutionIsolated,
		core.NativeExecutionAuto,
	} {
		if err := SetDefaultExecution(preferences, mode); err != nil {
			t.Fatal(err)
		}
		wantDefault := mode
		if mode == core.NativeExecutionAuto {
			wantDefault = ""
		}
		gotDefault, gotPlugins, err := ExecutionChoices(store.At(dir))
		if err != nil || gotDefault != wantDefault || gotPlugins["first"] != core.NativeExecutionIsolated {
			t.Fatalf("after default %q: got (%q, %v, %v), want (%q, first=isolated)", mode, gotDefault, gotPlugins, err, wantDefault)
		}
	}
	if err := SetDefaultExecution(preferences, "sandboxed"); err == nil {
		t.Error("invalid default mode was accepted")
	}
}

func TestAutomaticRepairsUnreadableExecutionFile(t *testing.T) {
	for _, global := range []bool{true, false} {
		preferences := store.At(t.TempDir())
		if err := os.WriteFile(preferences.Path(ExecutionFileName), []byte(`{"plugins":`), 0o600); err != nil {
			t.Fatal(err)
		}
		var err error
		if global {
			err = SetDefaultExecution(preferences, core.NativeExecutionAuto)
		} else {
			err = SetExecution(preferences, "dev.lithe.test.reset", core.NativeExecutionAuto)
		}
		if err != nil {
			t.Fatal(err)
		}
		mode, plugins, err := ExecutionChoices(store.At(preferences.Dir()))
		if err != nil || mode != "" || len(plugins) != 0 {
			t.Errorf("automatic (global=%v) after reopening: %q %v %v", global, mode, plugins, err)
		}
	}
}

func TestUnreadableExecutionChoicesAreAnErrorUntilOneIsMadeAgain(t *testing.T) {
	preferences := store.At(t.TempDir())
	if err := os.WriteFile(preferences.Path(ExecutionFileName), []byte(`{"plugins":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Executions(preferences); err == nil {
		t.Fatalf("an unreadable file reads as %v", got)
	}
	if got, err := DefaultExecution(preferences); err == nil {
		t.Fatalf("an unreadable file reads default as %q", got)
	}
	if err := SetDefaultExecution(preferences, core.NativeExecutionInProcess); err != nil {
		t.Fatal(err)
	}
	if got, err := DefaultExecution(preferences); err != nil || got != core.NativeExecutionInProcess {
		t.Fatalf("got default %q, %v", got, err)
	}
	if err := SetExecution(preferences, "first", core.NativeExecutionIsolated); err != nil {
		t.Fatal(err)
	}
	if gotDefault, gotPlugins, err := ExecutionChoices(preferences); err != nil || gotDefault != core.NativeExecutionInProcess || gotPlugins["first"] != core.NativeExecutionIsolated {
		t.Fatalf("got (%q, %v), %v", gotDefault, gotPlugins, err)
	}
}
