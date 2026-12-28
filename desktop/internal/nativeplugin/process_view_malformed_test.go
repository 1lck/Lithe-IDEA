//go:build cgo && !dev

package nativeplugin

import (
	"slices"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// Anything can arrive from a process in which a library went wrong. It is refused, or it
// is a page that Viva can show or refuse. A dev build of Viva stops at attributes that make
// no sense, as it does for a library in its own process.
func TestViewProcessMalformedPage(t *testing.T) {
	lockSettingsTest(t)
	malformedPage(t, viewOptions(t), "test")
	controls := compileNative(t, t.TempDir(), "process_controls")
	for _, name := range []string{"menus", "scrolls", "events", "controls", "drags", "tree", "table"} {
		malformedPage(t, controls, name)
	}
}

func malformedPage(t *testing.T, o Options, name string) {
	t.Helper()
	const theme = 8 + 24*8
	surface := "toolWindow:" + name
	link, err := startProcess(t.Context(), o, isolated(t).Executable, func() {},
		&processSurface[pageInbox]{entry: "viva_plugin_open", refused: viewRefused, receiver: pageReceiver}, append(appendWords(nil, 64, uint32(len(surface)), 0, 0, 0), surface...))
	checkTerminal(t, err)
	t.Cleanup(link.close)
	link.ask(processTextWait, true, procSeen, appendWords(nil, 9, 0, 8, theme, 0, 0), make([]byte, 8), appendWords(nil, theme), make([]byte, theme-4))
	link.ask(processTextWait, true, procFindView)
	var box pageInbox
	checkTerminal(t, link.collect(func(inbox *pageInbox) { box = *inbox }))
	if box.calls == nil || box.drawings == nil || len(box.orders) == 0 && (name == "test" || name == "tree") || box.seen != 9 {
		t.Fatalf("no page of %s: %+v", name, box)
	}
	head := appendWords(nil, box.page, 1, box.seen, uint32(len(box.orders)), uint32(len(*box.calls)))
	body := slices.Concat(head, box.orders, *box.calls, *box.drawings)
	receive := func(body []byte) (box pageInbox, err error) {
		l := &processLink[pageInbox]{wake: func() {}}
		err = pageReceiver()(l, procPage, body)
		return l.inbox, err
	}
	if _, err := receive(body); err != nil {
		t.Fatal(err)
	}

	page := &processPage{processInstance: processInstance[pageInbox]{wake: func() {}}}
	checkTerminal(t, page.mount())
	t.Cleanup(func() { checkTerminal(t, page.unmount()) })
	shown, refused := 0, 0
	root := ui.NewPage(ui.PageConfig{View: func() {
		ui.Column().Fill().Children(func() {
			if page.draw(func() error { return nil }) != nil {
				refused++
				checkTerminal(t, page.unmount())
				checkTerminal(t, page.mount())
			}
		})
	}})
	h, err := headless.Open(desktop.Configure(root, app.Config{Title: "Native", Width: 480, Height: 360}), nil, headless.Options{})
	checkTerminal(t, err)
	t.Cleanup(h.Close)
	whole, step := len(body)-len(*box.drawings), 1+len(body)/2000
	for n := range body {
		if _, err := receive(body[:n]); err == nil && n < whole {
			t.Fatalf("accepted the first %d of %d bytes", n, len(body))
		}
		broken := slices.Clone(body)
		broken[n] ^= 0xff
		if box, err := receive(broken); err == nil && n%step == 0 {
			page.show(box)
			checkTerminal(t, h.Frame())
			shown++
		}
	}
	t.Logf("%s: %d bytes; shown %d, of which Viva refused %d", name, len(body), shown, refused)
	if shown == 0 {
		t.Fatal("nothing was shown")
	}
}
