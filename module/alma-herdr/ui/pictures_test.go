package ui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/theme"
)

// pngOf is a picture of one color.
func pngOf(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func writePNG(t *testing.T, path string, w, h int, c color.Color) string {
	t.Helper()
	if err := os.WriteFile(path, pngOf(t, w, h, c), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// openPictures is a finished conversation: the user sent sent.png, a tool gave
// back two pictures, and the reply mentions reply.png and one that is not there.
func openPictures(t *testing.T) (a *App, sess *headless.Session, dir string) {
	t.Helper()
	dir = t.TempDir()
	sent, reply := writePNG(t, filepath.Join(dir, "sent.png"), 300, 100, color.White), writePNG(t, filepath.Join(dir, "reply.png"), 3000, 600, color.Black)
	var images []core.ChatImage
	for range 2 {
		images = append(images, core.ChatImage{URL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, 800, 800, color.Black))})
	}
	images[1].URL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, 100, 50, color.White))
	at := time.Now().Add(-time.Hour)
	store := NewDemoStore()
	const id = "s-omp-hosts"
	store.chats[id] = []core.ChatItem{
		{ID: "u", Kind: core.ItemUser, Time: at, Text: `"` + sent + `" look at this`},
		{ID: "t", Kind: core.ItemTool, Time: at.Add(time.Second), Tool: &core.ToolCall{ID: "shot", Name: "Screenshot", Done: true, ResultImages: images}},
		{ID: "a", Kind: core.ItemAssistant, Time: at.Add(2 * time.Second), Text: "Drawn to `" + reply + "`, not " + filepath.Join(dir, "gone.png")},
	}
	a, sess = openTestSession(t, Options{Mode: theme.ModeLight, Backend: store, Height: 1400})
	click(t, sess, "Hosts list refactor")
	await(t, sess, "the pictures", func() bool { return len(a.pane(id).shown) == 4 })
	return a, sess, dir
}

func pictureBounds(t *testing.T, sess *headless.Session, label string) []gfx.Rect {
	t.Helper()
	var out []gfx.Rect
	for _, hit := range sess.Snapshot().Hits {
		if hit.Label == label {
			out = append(out, hit.Bounds)
		}
	}
	return out
}

// The pictures of a run that is folded show below its line, and those of a reply
// below it, as large as there is room for.
func TestPicturesShowWithoutUnfolding(t *testing.T) {
	a, sess, _ := openPictures(t)
	tools := pictureBounds(t, sess, "Open Picture")
	if len(tools) != 2 || tools[0].Width != 202 || tools[0].Height != 202 || tools[1].Width != 102 || tools[1].Height != 52 {
		t.Fatalf("pictures of the tool = %v", tools)
	}
	reply := pictureBounds(t, sess, "Open reply.png")
	if len(reply) != 1 || reply[0].Width < 600 || reply[0].Width > 780 || reply[0].Height > 262 {
		t.Fatalf("picture of the reply = %v", reply)
	}
	if hasHit(sess, "Open gone.png") {
		t.Fatal("a file that is not there has a picture")
	}

	// Unfolded, each is with its tool, and not twice.
	ps := a.pane("s-omp-hosts")
	ps.folds["steps:t"] = true
	if err := sess.Rest(); err != nil {
		t.Fatal(err)
	}
	_ = sess.Frame()
	if n := len(pictureBounds(t, sess, "Open Picture")); n != 2 {
		t.Fatalf("%d pictures of the tool when unfolded, want 2", n)
	}
}

func TestAPictureOpensLargeAmongTheOthers(t *testing.T) {
	a, sess, _ := openPictures(t)
	press := func(key string) {
		t.Helper()
		if err := sess.Keys(key); err != nil {
			t.Fatal(err)
		}
	}
	click(t, sess, "Open reply.png")
	if !a.Viewing() || !sess.HasText("4 / 4") || !sess.HasText("reply.png") {
		t.Fatalf("viewer = %+v", a.viewer)
	}
	press("right")
	if !sess.HasText("1 / 4") || !sess.HasText("sent.png") {
		t.Fatal("after the last picture comes the first")
	}
	press("left")
	click(t, sess, "Previous picture")
	if !sess.HasText("3 / 4") {
		t.Fatalf("at %d", a.viewer.at)
	}

	// Leave room to scroll up behind the viewer. A frame can request the
	// end of the chat before layout clamps it to the last visible message.
	if err := sess.Resize(1240, 600); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	ps := a.pane("s-omp-hosts")
	wheel := gfx.ScrollEvent{X: 600, Y: 240, DeltaY: -30}
	before := ps.scroller.SettledOffset()
	if before <= 0 || !ps.scroller.Contains(wheel.X, wheel.Y) || !ps.scrollToEnd {
		t.Fatalf("expected the wheel over a scrollable chat at the end, offset %v", before)
	}
	if err := sess.Scroll(wheel); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if after := ps.scroller.SettledOffset(); a.viewer.scale <= 1 || after != before || !ps.scrollToEnd {
		t.Fatalf("scale = %v, offset %v → %v, following %v", a.viewer.scale, before, after, ps.scrollToEnd)
	}
	press("escape")
	if a.Viewing() || sess.HasText("3 / 4") {
		t.Fatal("Escape must close the picture")
	}
	// With the viewer gone the same wheel must reach the chat.
	if err := sess.Scroll(wheel); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if after := ps.scroller.SettledOffset(); after >= before || ps.scrollToEnd {
		t.Fatalf("after Escape the chat did not scroll up: offset %v → %v, following %v", before, after, ps.scrollToEnd)
	}
	if err := sess.Resize(1240, 1400); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	click(t, sess, "Open sent.png")
	if err := sess.Click(300, 700); err != nil {
		t.Fatal(err)
	}
	if a.Viewing() {
		t.Fatal("a click beside the picture must close it")
	}
	for key := range a.pictures {
		if strings.HasPrefix(key, fullPicture) {
			t.Fatalf("%s is kept", key)
		}
	}
}

// An agent that draws a picture again under the same name shows the new one.
func TestAPictureDrawnAgainIsReadAgain(t *testing.T) {
	a, sess, dir := openPictures(t)
	const key = "a/path0"
	old := a.pictures[key].bitmap.ID
	writePNG(t, filepath.Join(dir, "reply.png"), 40, 20, color.White)
	a.pictures[key].checked = time.Time{} // the next look is due
	await(t, sess, "the new picture", func() bool { return a.pictures[key].bitmap.ID != old })
	if pic := a.pictures[key]; pic.w != 40 || pic.h != 20 {
		t.Fatalf("%v by %v", pic.w, pic.h)
	}
}

func TestBitmapOfKeepsTheMean(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i, v := range []uint8{0, 90, 180, 0, 90, 180} {
		img.Set(i%3, i/3, color.RGBA{R: v, G: 10, B: 20, A: 255})
	}
	// Three pixels become two: the middle one is half in each.
	bm := bitmapOf(img, 2, 1)
	if want := []byte{20, 10, 30, 255, 20, 10, 150, 255}; !bytes.Equal(bm.Pix, want) {
		t.Fatalf("pixels = %v, want %v", bm.Pix, want)
	}
	if bm := bitmapOf(img, 3, 2); bm.Pix[4+2] != 90 || bm.Pix[12+8+2] != 180 {
		t.Fatalf("a copy = %v", bm.Pix)
	}
}
