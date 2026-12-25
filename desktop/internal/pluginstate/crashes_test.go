package pluginstate

import (
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestCrashesOutliveTheStoreUntilTheyAreForgotten(t *testing.T) {
	dir := t.TempDir()
	var want []core.NativeCrash
	for i := range crashesKept + 2 {
		// The files of the crashed sessions are found in no particular order.
		crash := core.NativeCrash{Version: "1.0.0", AtMS: int64(1000 * (i ^ 1))}
		if err := RecordCrash(store.At(dir), "first", crash); err != nil {
			t.Fatal(err)
		}
		want = append(want, core.NativeCrash{Version: "1.0.0", AtMS: int64(1000 * i)})
	}
	other := core.NativeCrash{Version: "2.0.0", AtMS: 5}
	if err := RecordCrash(store.At(dir), "second", other); err != nil {
		t.Fatal(err)
	}
	got, err := Crashes(store.At(dir))
	if err != nil || !slices.Equal(got["first"], want[2:]) || !slices.Equal(got["second"], []core.NativeCrash{other}) {
		t.Fatalf("got %+v, %v; want the newest %d of %+v", got, err, crashesKept, want)
	}
	for range 2 { // forgetting what is not there is no error
		if err := ForgetCrashes(store.At(dir), "first"); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := Crashes(store.At(dir)); err != nil || !reflect.DeepEqual(got, map[string][]core.NativeCrash{"second": {other}}) {
		t.Fatalf("after forgetting the first: %+v, %v", got, err)
	}
	if err := RecordCrash(store.At(dir), "", other); err == nil {
		t.Error("a crash of no plugin was recorded")
	}
}

func TestUnreadableCrashesAreAnErrorUntilTheNextOne(t *testing.T) {
	preferences := store.At(t.TempDir())
	if err := os.WriteFile(preferences.Path(CrashesFileName), []byte(`{"plugins":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Crashes(preferences); err == nil {
		t.Fatalf("an unreadable file reads as %v", got)
	}
	if err := RecordCrash(preferences, "first", core.NativeCrash{Version: "1.0.0", AtMS: 1}); err != nil {
		t.Fatal(err)
	}
	if got, err := Crashes(preferences); err != nil || len(got["first"]) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
}
