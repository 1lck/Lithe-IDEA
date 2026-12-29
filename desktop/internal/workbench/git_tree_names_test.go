package workbench

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestGitReferenceNamePreview(t *testing.T) {
	dir := newTestRepository(t)
	name := strings.Repeat("W", 45)
	gitRun(t, dir, "branch", name)
	h := newHarness(t, gitKernel{core.NewClient()})
	h.openLog(t, dir)
	v := &h.app.logView
	i := slices.IndexFunc(v.refItems, func(r logRefRow) bool { return r.short == name })
	if i < 0 {
		t.Fatal("long branch missing from reference tree")
	}
	checkGitNamePreview(t, h, h.topHit(v.refs.RowID(i)), name)
	h.logRefMenu(name)
}

func TestCommitFileNamePreview(t *testing.T) {
	dir := newTestRepository(t)
	name := strings.Repeat("W", 45) + ".go"
	writeTreeFiles(t, dir, name)
	gitRun(t, dir, "add", name)
	h := newHarness(t, gitKernel{core.NewClient()})
	h.openCommit(dir)
	row := h.pageHit(name).Bounds
	checkGitNamePreview(t, h, row, name)
	if after := h.pageHit(name).Bounds; after != row {
		t.Fatalf("hover changed file row bounds: %v -> %v", row, after)
	}
}

func checkGitNamePreview(t *testing.T, h *harness, row gfx.Rect, name string) {
	t.Helper()
	edge := func() float32 {
		for _, label := range h.driver.Snapshot().Texts {
			if label.Layer == uint16(ui.LayerPaneChrome) && label.Value == name {
				return label.ClipOf.Right()
			}
		}
		return 0
	}
	at := center(row)
	if err := h.driver.Move(at.X, at.Y); err != nil {
		t.Fatal(err)
	}
	start := edge()
	if err := h.driver.Advance(250 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if end := edge(); start == 0 || end <= start {
		t.Fatalf("preview of %q did not expand: %v -> %v", name, start, end)
	}
}
