package workbench

import (
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// The view cannot complete its call until documents/save replies, and a
// user save needs that completion before it can take its own snapshot.
func TestNativeCustomEditorSaveFromPluginAndWindow(t *testing.T) {
	for _, scenario := range []string{"save", "close", "changed"} {
		t.Run(scenario, func(t *testing.T) {
			h, d, editor := openDelayedEditor(t)
			a, p := h.app, h.app.project
			insertFirst(t, d, "first ")
			release := make(chan struct{})
			write := a.documentWriter
			a.documentWriter = func(path string, data, expected []byte) error {
				select {
				case <-release:
					return write(path, data, expected)
				case <-t.Context().Done():
					return t.Context().Err()
				}
			}
			var replied int
			var response error
			a.pluginSave(p, d, declarativeUIPluginID, func(err error) {
				replied++
				response = err
				editor.reply <- nil // the plugin can finish now
			})
			a.documentWriter = write
			if !d.saving || replied != 0 {
				t.Fatal("plugin save did not wait for the first write")
			}
			closed := false
			if scenario == "close" {
				a.saveBeforeClose(p, d, func(ok bool) { closed = ok })
			} else {
				saveEditorChord(t, h)
			}
			if scenario == "changed" {
				if failure := writeBackEditor(t, h, d, d.view.Revision(), "second "); failure != nil {
					t.Fatal(failure)
				}
			}
			var busy error
			a.pluginSave(p, d, declarativeUIPluginID, func(err error) { busy = err })
			if hostErrorCode(busy) != pluginservice.CodeBusy {
				t.Fatalf("recursive save joined a native save: %v", busy)
			}
			close(release)
			h.await("the plugin reply and the window save", func() bool {
				return replied != 0 && editor.released && !d.saving && (scenario != "close" || closed)
			})
			want := "first # Title\n"
			if scenario == "changed" {
				want = "second " + want
				if hostErrorCode(response) != pluginservice.CodeBusy {
					t.Fatalf("plugin claimed the unsaved revision: %v", response)
				}
			} else if response != nil {
				t.Fatal(response)
			}
			if data, err := os.ReadFile(d.path); err != nil || string(data) != want || replied != 1 || d.dirty() {
				t.Fatalf("disk=%q err=%v replies=%d dirty=%v", data, err, replied, d.dirty())
			}
		})
	}
}
