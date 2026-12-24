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

func TestUnreadableExecutionChoicesAreAnErrorUntilOneIsMadeAgain(t *testing.T) {
	preferences := store.At(t.TempDir())
	if err := os.WriteFile(preferences.Path(ExecutionFileName), []byte(`{"plugins":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Executions(preferences); err == nil {
		t.Fatalf("an unreadable file reads as %v", got)
	}
	if err := SetExecution(preferences, "first", core.NativeExecutionIsolated); err != nil {
		t.Fatal(err)
	}
	if got, err := Executions(preferences); err != nil || got["first"] != core.NativeExecutionIsolated {
		t.Fatalf("got %v, %v", got, err)
	}
}
