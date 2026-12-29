package workbench

import (
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func loadedPresentedProvider(t *testing.T) (*harness, *project, string) {
	t.Helper()
	h, p := loadedRunConfigs(t, &testKernel{Client: core.NewClient()}, t.TempDir())
	a := h.app
	s := &p.runConfigs
	id := s.selected
	a.post(func(a *App) {
		p.build.instances[0].System.Runs[0].Editor = &core.ProviderRunEditor{
			DisplayName: "Web service", EntrypointTitle: "Main class", RuntimeArgumentsTitle: "VM options",
			EnvironmentFields: []core.ProviderRunEnvironmentField{{Variable: "APP_PROFILES", DisplayName: "Active profiles"}},
		}
		a.finishRunConfigurations(p, s.generation, core.RunConfigResolution{Configurations: s.list}, nil)
	})
	h.settle()
	return h, p, id
}

func TestProviderEditorEnvironmentRoundTrip(t *testing.T) {
	h, p, id := loadedPresentedProvider(t)
	a, s, d := h.app, &p.runConfigs, &p.runConfigs.dialog
	open := func() *runConfigEditor {
		t.Helper()
		a.post(func(a *App) { a.editRunConfiguration(p, id) })
		awaitStateWithin(t, h, 10*time.Second, "provider form", func() bool {
			draft := d.drafts[id]
			return d.open && draft != nil && draft.editor != nil && draft.editor.ready()
		})
		h.settle()
		e := d.drafts[id].editor
		if len(e.namedEnvironment) != 1 || !h.shows("Web service") || !h.shows("Main class") || !h.shows("Active profiles") {
			t.Fatalf("provider editor fields = %d, group=%t, entrypoint=%t, environment=%t", len(e.namedEnvironment), h.shows("Web service"), h.shows("Main class"), h.shows("Active profiles"))
		}
		return e
	}
	e := open()
	a.post(func(*App) { e.namedEnvironment[0].value = "dev,test" })
	h.settle()
	if !d.dirty() {
		t.Fatal("editing only the dedicated field left the form clean")
	}
	a.post(func(*App) { e.environment = "TRACE=1\nAPP_PROFILES=other" })
	h.settle()
	save := func() {
		t.Helper()
		h.clickNamed(i18n.Shared(a.language(), "desktop.runConfig.ok"))
		h.settle()
	}
	save()
	if !d.open || !strings.Contains(e.failure, "APP_PROFILES") {
		t.Fatal("two sources for the same environment key were silently saved")
	}
	a.post(func(*App) { e.environment = "TRACE=1" })
	h.settle()
	save()
	awaitStateWithin(t, h, 10*time.Second, "saved provider options", func() bool {
		return !d.open && !s.loading && len(s.list) == 1 && s.list[0].Env["APP_PROFILES"] == "dev,test"
	})
	e = open()
	if e.environment != "TRACE=1" || e.namedEnvironment[0].value != "dev,test" || d.dirty() {
		t.Fatal("the stored environment was duplicated, lost or changed on open")
	}
	a.post(func(*App) { e.namedEnvironment[0].value = "" })
	h.settle()
	save()
	awaitStateWithin(t, h, 10*time.Second, "remove the override", func() bool {
		if d.open || s.loading || len(s.list) != 1 {
			return false
		}
		_, present := s.list[0].Env["APP_PROFILES"]
		return !present && s.list[0].Env["TRACE"] == "1"
	})
}

func TestProviderEditorAddVariant(t *testing.T) {
	h, p, id := loadedPresentedProvider(t)
	a, s, d := h.app, &p.runConfigs, &p.runConfigs.dialog
	a.post(func(a *App) { a.editRunConfiguration(p, id) })
	awaitStateWithin(t, h, 10*time.Second, "original editor", func() bool { return d.open && d.drafts[id] != nil && !d.busy() })
	h.settle()
	h.clickNamed(i18n.Shared(a.language(), "desktop.runConfig.newConfiguration"))
	h.popupClick("Web service")
	awaitStateWithin(t, h, 10*time.Second, "provider template", func() bool {
		draft := d.drafts[d.selected]
		return draft != nil && draft.pendingCopy() && draft.editor != nil && draft.editor.ready()
	})
	draft := d.drafts[d.selected]
	if !d.dirty() || draft.copyOf != id || !a.runConfigDialogRunnable(p) {
		t.Fatal("variant missing, clean or not runnable")
	}
	save := func() {
		t.Helper()
		h.clickNamed(i18n.Shared(a.language(), "desktop.runConfig.ok"))
		h.settle()
	}
	a.post(func(*App) {
		draft.copyName = " "
		draft.editor.namedEnvironment[0].value = "dev,test"
		draft.editor.entrypoint = "demo.Other"
		draft.editor.runtimeArguments = `-ea "-Dtitle=two words"`
	})
	h.settle()
	save()
	if !d.open || len(s.list) != 1 || s.list[0].Env["APP_PROFILES"] != "" {
		t.Fatal("an invalid variant altered the source")
	}
	a.post(func(*App) { draft.copyName = "Test server" })
	h.settle()
	save()
	awaitStateWithin(t, h, 10*time.Second, "saved variant", func() bool { return !d.open && !s.loading && len(s.list) == 2 })
	copied := s.configuration(s.selected)
	if copied == nil || !copied.UserDefined() || copied.Name != "Test server" || copied.Env["APP_PROFILES"] != "dev,test" || s.configuration(id) == nil || s.configuration(id).Env["APP_PROFILES"] != "" {
		t.Fatalf("wrong configurations after save, selected %q list %+v", s.selected, s.list)
	}
	a.post(func(a *App) { a.editRunConfiguration(p, copied.ID) })
	awaitStateWithin(t, h, 10*time.Second, "reopened variant", func() bool { return d.open && d.drafts[copied.ID] != nil && !d.busy() })
	e := d.drafts[copied.ID].editor
	if e == nil || e.entrypoint != "demo.Other" || len(e.namedEnvironment) != 1 || e.namedEnvironment[0].value != "dev,test" || !strings.Contains(e.runtimeArguments, "two words") || d.dirty() {
		t.Fatal("saved settings were not restored in the variant editor")
	}
}

// Page selection changes visibility, never which provider values survive.
func TestProviderEditorOptionsAcrossPages(t *testing.T) {
	h, p, id := loadedPresentedProvider(t)
	a, dialog := h.app, &p.runConfigs.dialog
	a.post(func(a *App) { a.editRunConfiguration(p, id) })
	awaitStateWithin(t, h, 10*time.Second, "provider draft", func() bool {
		return dialog.open && dialog.drafts[id] != nil && dialog.drafts[id].editor != nil && dialog.drafts[id].editor.ready()
	})
	e := dialog.drafts[id].editor
	a.post(func(*App) {
		e.presentation = &core.ProviderRunEditor{
			DisplayName: "Web service", ConfigurationTab: "Server", OptionsTab: "Deployment",
			ConfigurationOptions: []string{"port"}, HideProgramArguments: true,
		}
		e.arguments = ""
		e.optionFields = []runOptionField{
			{id: "port", kind: "text", title: "Service port", text: "8080"},
			{id: "live", kind: "boolean", title: "Serve saved resources"},
		}
	})
	h.settle()
	arguments := i18n.Shared(a.language(), "desktop.runConfig.arguments")
	if !h.shows("Service port") || h.shows("Serve saved resources") || h.shows(arguments) {
		t.Fatal("wrong fields on Server")
	}
	h.clickNamed("Deployment")
	if h.shows("Service port") || !h.shows("Serve saved resources") {
		t.Fatal("wrong fields on Deployment")
	}
	h.clickNamed("Serve saved resources")
	a.post(func(*App) { e.arguments = "--old" })
	h.settle()
	h.clickNamed("Server")
	if !h.shows(arguments) || !e.optionFields[1].flag || e.optionFields[0].text != "8080" {
		t.Fatal("page switch lost an override or hid an existing argument")
	}
}
