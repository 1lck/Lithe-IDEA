//go:build vivahead

package main

import (
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func checkSyncFrame(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func scrollSyncPane(t *testing.T, s *headless.Session, pane gfx.Rect, dy float32) {
	t.Helper()
	checkSyncFrame(t, s.Scroll(gfx.ScrollEvent{X: pane.X + 100, Y: pane.Y + 100, DeltaY: dy, Precise: true}))
	checkSyncFrame(t, s.Frame())
}

func gutterLabel(t *testing.T, s *headless.Session, pane gfx.Rect, textLeft float32, line int) gfx.Rect {
	t.Helper()
	label := strconv.Itoa(line)
	for _, text := range s.Snapshot().Texts {
		r := text.Bounds
		if text.Value == label && r.X >= pane.X && r.X < textLeft && r.Y >= pane.Y && r.Y < pane.Bottom() {
			return r
		}
	}
	t.Fatalf("missing file line %d in gutter of %v", line, pane)
	return gfx.Rect{}
}

func TestIssue3328SplitScrollAcrossImage(t *testing.T) {
	h := newTestHost(t)
	w := h.w
	w.rootID = "root"
	w.m.settings.data = moduleSettings{DefaultViewMode: string(modeSplit), ShowSourceLineNumbers: true}
	before := "---\r\ntitle: Field guide\r\n---\r\n\r\n" +
		strings.Repeat("Trail notes.\r\n\r\n", 64) + "![[maps/summit-trail-map.png]]\r\n\r\n"
	line := strings.Count(before, "\n") + 1
	src := before + "## Summit\r\n\r\nFollow the ridge to the lookout.\r\n\r\n" +
		"### Descent\r\n\r\nTake the **west fork** below the cairn.\r\n\r\n" +
		"- Cross the footbridge.\r\n- Turn left at the trail sign.\r\n- Follow the river to the lodge.\r\n\r\n" +
		"### Field journal\r\n\r\nThe clouds cleared just before noon.\r\n\r\n" +
		"We could see the entire valley from the ridge.\r\n\r\n" +
		"> The last water stop is at the lodge.\r\n\r\n" +
		"### Return route\r\n\r\nThe path bends east at the old mill.\r\n\r\n" +
		"Cross the meadow to reach the trailhead.\r\n\r\n" + strings.Repeat("Trail notes.\r\n\r\n", 12)
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "guide.md", Version: 1, Text: src})
	s := openHeadlessWindow(t, w, 1100, 640)
	checkSyncFrame(t, s.Frame())
	id, _ := h.request("workspace/readFile")
	checkSummit := func() {
		t.Helper()
		if first, _, ok := w.sourceView.VisibleLineRange(); !ok || first+1 != line {
			t.Fatalf("source starts on line %d, want %d", first+1, line)
		}
		y := gutterLabel(t, s, w.area, w.contentX, line).Y
		if math.Abs(float64(y-w.area.Y-previewPadding)) > 1 {
			t.Fatalf("file line %d moved away from preview top to y=%v", line, y)
		}
		for _, text := range s.Snapshot().Texts {
			if text.Value == "Summit" && text.Bounds.X >= w.contentX && math.Abs(float64(text.Bounds.Y-y)) < float64(w.sourceView.LineHeight()) {
				return
			}
		}
		t.Fatalf("missing preview heading next to file line %d", line)
	}

	// Reach the heading before the image above it has finished loading.
	scrollSyncPane(t, s, w.sourceArea, float32(line-1)*w.sourceView.LineHeight())
	checkSummit()
	old := w.scroll
	h.reply(id, object{"base64": makeTestPNG(t, 240, 160, color.RGBA{45, 104, 96, 255})})
	h.dispatch()
	checkSyncFrame(t, s.Frame())
	checkSummit()
	if w.scroll <= old {
		t.Fatal("image did not increase the height above Summit")
	}

	// Returning from the preview must use the original bytes of the image embed.
	top := w.scroll
	scrollSyncPane(t, s, w.area, -top)
	if first, _, ok := w.sourceView.VisibleLineRange(); !ok || first != w.fmLines {
		t.Fatalf("preview top led to source line %d, want first body line %d", first+1, w.fmLines+1)
	}
	scrollSyncPane(t, s, w.area, top)
	checkSummit()
	if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
		checkSyncFrame(t, os.MkdirAll(dir, 0o755))
		checkSyncFrame(t, s.Advance(300*time.Millisecond))
		checkSyncFrame(t, s.Screenshot(filepath.Join(dir, "issue-3328-split.png")))
	}
}

func TestIssue3328LiveWindowGutter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := "---\ntitle: Notes\n---\n\n# Start\n\n" + strings.Repeat("A paragraph.\n\n", 180) + "# Finish"
		h, s := openLiveEditor(t, src)
		w, v := h.w, h.w.sourceView
		openMarkdownTools(t, s, w)
		checkSyncFrame(t, s.ClickLabel(tr(w.lang, "gutter.show")))
		checkSyncFrame(t, s.Frame())
		checkHeading := func(line int) {
			t.Helper()
			label := gutterLabel(t, s, w.sourceArea, v.TextLeft(), line)
			center := label.Y + label.Height/2
			block, ok := v.DocBlockBounds(line - 1)
			if !ok || center < block.Y || center >= block.Bottom() {
				t.Fatalf("file line %d at %v does not label the rendered heading at %v", line, label, block)
			}
		}
		checkHeading(5)
		last := strings.Count(src, "\n") + 1
		distance := float32(last) * v.LineHeight()
		scrollSyncPane(t, s, w.sourceArea, distance)
		// The new viewport installs candidates before laying out its visible blocks.
		checkSyncFrame(t, s.Frame())
		checkHeading(last)
		scrollSyncPane(t, s, w.sourceArea, -distance)
		checkSyncFrame(t, s.Frame())
		checkHeading(5)
	})
}
