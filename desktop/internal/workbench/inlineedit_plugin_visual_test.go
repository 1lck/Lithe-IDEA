//go:build vivahead && lithevisual

package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"testing"
)

func TestVisualInlineExport(t *testing.T) {
	const id = "dev.lithe.test.generator"
	kernel := newWorkbenchPluginViewKernel()
	h, _, shot := ellipsisVisual(t, kernel, "dark", "zh-Hans", "inline")
	h.open(t.TempDir())
	a := h.app
	p, d := openSyncDocumentText(t, h, a.project.root, "hello.go", "package main\n")
	service, err := pluginservice.Open(kernel, h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.plugins = service
	a.aiKernel = nil
	a.settings.AIGeneration.InlineEditPluginID = id
	a.inlineGenerators = map[string]bool{id: true}
	d.view.GoToNavigation(0, 0, false)
	a.requestInlineEdit(p, d.view)
	a.inline.instruction.SetText("把包名改为 example")
	h.frames()
	if !a.inline.open {
		t.Fatal("inline dialog not visible")
	}
	shot("provider")
}
