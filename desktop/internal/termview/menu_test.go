package termview

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
)

func TestExtrasDispatchedOnlyWhenGranted(t *testing.T) {
	v, p, n := liveTestView(t, Config{})
	n.selection = "selected"
	if !v.Find() || !v.Clear() || v.SelectionText() != "selected" {
		t.Fatal("available extras refused")
	}
	if !slices.Equal(n.calls[len(n.calls)-3:], []string{"find", "clear", "copy"}) {
		t.Fatal(n.calls)
	}
	count := len(n.calls)
	n.features = 0
	if v.Find() || v.Clear() || v.HasSelection() || v.RetainedText(100) != "" || count != len(n.calls) {
		t.Fatal("called denied capability")
	}
	if len(p.input) != 0 {
		t.Fatal("display command synthesized process input")
	}
}

func TestExtraRefusalDoesNotAffectProcess(t *testing.T) {
	var failures []Failure
	v, p, n := liveTestView(t, Config{Failed: func(f Failure) { failures = append(failures, f) }})
	n.fail = "clear"
	if v.Clear() || len(p.input) > 0 || !v.live() || len(failures) != 1 {
		t.Fatalf("clear refusal: %v", failures)
	}
	n.fail = "copy"
	n.selection = "must not escape"
	if v.SelectionText() != "" {
		t.Fatal("returned refused copy")
	}
	n.fail = "snapshot"
	n.input = []byte("must not escape")
	if v.RetainedText(100) != "" {
		t.Fatal("returned refused snapshot")
	}
}

func TestExplicitCloseUsesCurrentSnapshotBudgetOnce(t *testing.T) {
	budget := 0
	v, _, n := liveTestView(t, Config{Prefill: "history好", RetainBytes: func() int { return budget }})
	if len(n.snapshotLimits) != 0 {
		t.Fatal("eager export")
	}
	budget = 4
	v.Close()
	v.Close()
	if v.RetainedText(4) != "y好" || v.RetainedText(2) != "" || !slices.Equal(n.snapshotLimits, []int{4}) {
		t.Fatal(n.snapshotLimits)
	}
	if !slices.Equal(n.calls[len(n.calls)-3:], []string{"begin", "snapshot", "close"}) {
		t.Fatal(n.calls)
	}
	if n.Stream.Resize(1, 2, 3, 4) != nativeplugin.TerminalGone {
		t.Fatal("accepted late resize")
	}
}
