//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestVisualProjectWizard(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range visualDialogLooks {
		t.Run(look.theme, func(t *testing.T) {
			h, session := newVisualDialogHarness(t, &testKernel{Client: core.NewClient()}, look)
			plugin := wizardGeneratorPlugin(t)
			h.offerGenerators(plugin)
			h.openNewProjectSheet()
			h.chooseGenerator("Sample", plugin.PluginID+"/native")
			h.chooseGenerator("Build one", plugin.PluginID+"/one")
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "project-variants-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
			h.chooseGenerator("Web application", plugin.PluginID+"/features")
			h.clickNamed(i18n.Shared(h.app.language(), "desktop.newProject.next"))
			h.await("options", func() bool { return h.shows("Database") })
			h.clickNamed("Database")
			h.clickNamed("Routing")
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "project-options-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
