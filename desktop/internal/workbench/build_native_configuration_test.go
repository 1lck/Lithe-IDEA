package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildconfig"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

func providerNativeConfigManifest(t *testing.T, withProjectWrapper bool) string {
	t.Helper()
	var manifest map[string]any
	if err := json.Unmarshal([]byte(providerTestsManifest), &manifest); err != nil {
		t.Fatal(err)
	}
	system := manifest["buildSystems"].([]any)[0].(map[string]any)
	system["configuration"] = map[string]any{"source": "provider"}
	system["provider"].(map[string]any)["executesProjectCode"] = true
	if withProjectWrapper {
		system["invocation"].(map[string]any)["executables"] = []any{
			map[string]any{"kind": "projectFile", "path": "gradlew"},
		}
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func installStubFixtureTool(t *testing.T) {
	t.Helper()
	binDir := t.TempDir()
	name := "fixture-tool"
	body := "#!/bin/sh\nexit 0\n"
	if runtime.GOOS == "windows" {
		name = "fixture-tool.cmd"
		body = "@echo off\r\nexit /b 0\r\n"
	}
	if err := os.WriteFile(filepath.Join(binDir, name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func runOnApp(t *testing.T, h *harness, fn func(*App)) {
	t.Helper()
	h.app.post(fn)
	h.settle()
}

func readNativeConfigAsync(t *testing.T, h *harness, p *project, instanceID string, allowProjectTool bool) (settingswindow.BuildNativeConfigSession, error) {
	t.Helper()
	host := buildNativeConfigHost{app: h.app}
	var session settingswindow.BuildNativeConfigSession
	var failure error
	done := false
	h.app.background(p, 30*time.Second, func(ctx context.Context) func(*App) {
		got, err := host.ReadBuildNativeConfiguration(ctx, instanceID, allowProjectTool, allowProjectTool)
		return func(*App) { session, failure, done = got, err, true }
	})
	awaitStateWithin(t, h, 30*time.Second, "ReadBuildNativeConfiguration", func() bool { return done })
	return session, failure
}

func saveNativeConfigAsync(t *testing.T, h *harness, p *project, session settingswindow.BuildNativeConfigSession, edits core.BuildConfigurationEdits) (settingswindow.BuildNativeConfigSession, error) {
	t.Helper()
	host := buildNativeConfigHost{app: h.app}
	var updated settingswindow.BuildNativeConfigSession
	var failure error
	done := false
	h.app.background(p, 30*time.Second, func(ctx context.Context) func(*App) {
		got, err := host.SaveBuildNativeConfiguration(ctx, session, edits)
		return func(*App) { updated, failure, done = got, err, true }
	})
	awaitStateWithin(t, h, 30*time.Second, "SaveBuildNativeConfiguration", func() bool { return done })
	return updated, failure
}

func openNativeConfigProject(t *testing.T, manifest string, trusted bool, extraFiles map[string]string) (*harness, *project, buildInstance) {
	t.Helper()
	installStubFixtureTool(t)
	h := providerTestsHarnessWith(t, manifest)
	h.app.trustEveryWorkspace = true
	p := openProviderSettingsFixture(t, h)
	if p == nil {
		t.Fatal("openProviderSettingsFixture opened no project")
	}
	for name, content := range extraFiles {
		full := filepath.Join(p.root, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o600)
		if name == "gradlew" {
			mode = 0o755
		}
		if err := os.WriteFile(full, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	awaitStateWithin(t, h, 30*time.Second, "build system detection", func() bool {
		return p.build.loaded && len(p.build.instances) > 0
	})
	var inst buildInstance
	runOnApp(t, h, func(a *App) {
		a.applyProjectTrust(p, trusted)
		inst = p.build.instances[0]
		if !inst.System.NativeConfiguration {
			t.Errorf("detected build instance did not expose NativeConfiguration: %+v", inst.System)
		}
		a.publishBuildNativeConfigs(p)
	})
	return h, p, inst
}

func TestBuildNativeConfigurationEndToEndSaveAndReadBack(t *testing.T) {
	manifest := providerNativeConfigManifest(t, false)
	h, p, inst := openNativeConfigProject(t, manifest, true, map[string]string{
		"native-config.properties": "# unrelated comment\nsecret=keep-me\noffline=false\n",
	})
	runOnApp(t, h, func(a *App) {
		p.build.instances[0].modelLoaded = true
	})

	session, err := readNativeConfigAsync(t, h, p, inst.ID, false)
	if err != nil {
		t.Fatalf("ReadBuildNativeConfiguration: %v", err)
	}
	if len(session.Captured.Sources) != 2 {
		t.Fatalf("sources = %d, want 2", len(session.Captured.Sources))
	}
	if session.Captured.Sources[0].Editable {
		t.Fatal("installation source must be read-only")
	}
	ws := session.Captured.Sources[1]
	if !ws.Editable || string(ws.Source.Fields[0].Value) != "null" {
		t.Fatalf("workspace source = %+v", ws)
	}

	updated, err := saveNativeConfigAsync(t, h, p, session, core.BuildConfigurationEdits{
		SourceID: "workspace",
		Revision: ws.Source.Revision,
		Values: map[string]json.RawMessage{
			"offline": json.RawMessage("true"),
		},
	})
	if err != nil {
		t.Fatalf("SaveBuildNativeConfiguration: %v", err)
	}
	savedBytes, err := os.ReadFile(filepath.Join(p.root, "native-config.properties"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(savedBytes)
	if !strings.Contains(got, "# unrelated comment") || !strings.Contains(got, "secret=keep-me") || !strings.Contains(got, "offline=true") {
		t.Fatalf("saved native file lost unrelated content or edit: %q", got)
	}
	if updated.Captured.Sources[1].Source.Revision == ws.Source.Revision {
		t.Fatal("read-back snapshot revision did not advance")
	}
	h.await("model invalidated after native config save", func() bool {
		return !p.build.instances[0].modelLoaded
	})
}

func TestBuildNativeConfigurationWrapperConsentAndTrustGates(t *testing.T) {
	wrapperManifest := providerNativeConfigManifest(t, true)
	h, p, inst := openNativeConfigProject(t, wrapperManifest, true, map[string]string{
		"gradlew": "#!/bin/sh\nexit 0\n",
	})

	// Automatic read stops before launching provider when executable comes from project wrapper.
	if _, err := readNativeConfigAsync(t, h, p, inst.ID, false); !errors.Is(err, buildconfig.ErrExplicitReadRequired) {
		t.Fatalf("automatic wrapper read = %v, want ErrExplicitReadRequired", err)
	}
	if _, err := os.Stat(filepath.Join(p.root, "native-config-read.log")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("provider was invoked before explicit read consent: %v", err)
	}
	// Explicit user confirmation allows reading via project wrapper.
	if _, err := readNativeConfigAsync(t, h, p, inst.ID, true); err != nil {
		t.Fatalf("explicit wrapper read = %v", err)
	}

	// Untrusted workspace blocks reading through Core without invoking provider.
	untrustedManifest := providerNativeConfigManifest(t, false)
	hu, pu, instu := openNativeConfigProject(t, untrustedManifest, false, nil)
	var rejection *core.MarketplaceRejection
	if _, err := readNativeConfigAsync(t, hu, pu, instu.ID, true); !errors.As(err, &rejection) || rejection.Code != core.BuildUntrustedWorkspace {
		t.Fatalf("untrusted read = %v, want %s", err, core.BuildUntrustedWorkspace)
	}
	if _, err := os.Stat(filepath.Join(pu.root, "native-config-read.log")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("provider was invoked in untrusted workspace: %v", err)
	}

	// projectFile wrapper with a version probe must NOT be executed before explicit consent.
	var probeManifest map[string]any
	if err := json.Unmarshal([]byte(wrapperManifest), &probeManifest); err != nil {
		t.Fatal(err)
	}
	sys := probeManifest["buildSystems"].([]any)[0].(map[string]any)
	// Syncing a trusted project runs its wrapper by design and would leave the same marker, so
	// this build system has nothing to sync and only the read below could run it.
	delete(sys, "model")
	delete(sys, "test")
	sys["invocation"].(map[string]any)["minimumVersion"] = "1.0.0"
	sys["invocation"].(map[string]any)["version"] = map[string]any{
		"arguments": []any{"--version"},
		"pattern":   `fixture (\d+(?:\.\d+)*)`,
	}
	probeBytes, err := json.Marshal(probeManifest)
	if err != nil {
		t.Fatal(err)
	}
	hp, pp, instp := openNativeConfigProject(t, string(probeBytes), true, map[string]string{
		"gradlew": "#!/bin/sh\necho probed > wrapper-probed.marker\necho 'fixture 1.0.0'\n",
	})
	if _, err := readNativeConfigAsync(t, hp, pp, instp.ID, false); !errors.Is(err, buildconfig.ErrExplicitReadRequired) {
		t.Fatalf("automatic wrapper probe read = %v, want ErrExplicitReadRequired", err)
	}
	if _, err := os.Stat(filepath.Join(pp.root, "wrapper-probed.marker")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrapper script was probed before explicit read consent: %v", err)
	}
}

func TestBuildNativeConfigurationConflictStaleAndCommittedReadBack(t *testing.T) {
	manifest := providerNativeConfigManifest(t, false)

	t.Run("conflict", func(t *testing.T) {
		h, p, inst := openNativeConfigProject(t, manifest, true, map[string]string{
			"native-config.properties":                  "secret=keep-me\noffline=false\n",
			"native-config-mutate-before-commit.marker": "1",
		})
		session, err := readNativeConfigAsync(t, h, p, inst.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		_, err = saveNativeConfigAsync(t, h, p, session, core.BuildConfigurationEdits{
			SourceID: "workspace",
			Revision: session.Captured.Sources[1].Source.Revision,
			Values:   map[string]json.RawMessage{"offline": json.RawMessage("true")},
		})
		if !errors.Is(err, buildconfig.ErrConflict) {
			t.Fatalf("conflict save = %v, want ErrConflict", err)
		}
		data, _ := os.ReadFile(filepath.Join(p.root, "native-config.properties"))
		if !strings.Contains(string(data), "offline=external") {
			t.Fatalf("external edit was overwritten: %q", data)
		}
	})

	t.Run("staleOptions", func(t *testing.T) {
		h, p, inst := openNativeConfigProject(t, manifest, true, map[string]string{
			"native-config.properties": "offline=false\n",
		})
		host := buildNativeConfigHost{app: h.app}
		session, err := readNativeConfigAsync(t, h, p, inst.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		runOnApp(t, h, func(a *App) {
			p.build.optionsRevision++
			a.publishBuildNativeConfigs(p)
		})
		if !host.IsBuildNativeConfigurationStale(session) {
			t.Fatal("expected session stale after optionsRevision changed")
		}
		if _, err := saveNativeConfigAsync(t, h, p, session, core.BuildConfigurationEdits{
			SourceID: "workspace",
			Revision: session.Captured.Sources[1].Source.Revision,
			Values:   map[string]json.RawMessage{"offline": json.RawMessage("true")},
		}); !errors.Is(err, buildconfig.ErrStale) {
			t.Fatalf("stale save = %v, want ErrStale", err)
		}
	})

	t.Run("committedReadBackMismatch", func(t *testing.T) {
		h, p, inst := openNativeConfigProject(t, manifest, true, map[string]string{
			"native-config.properties":              "offline=false\n",
			"native-config-corrupt-readback.marker": "1",
		})
		session, err := readNativeConfigAsync(t, h, p, inst.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		_, err = saveNativeConfigAsync(t, h, p, session, core.BuildConfigurationEdits{
			SourceID: "workspace",
			Revision: session.Captured.Sources[1].Source.Revision,
			Values:   map[string]json.RawMessage{"offline": json.RawMessage("true")},
		})
		if !errors.Is(err, buildconfig.ErrCommitted) {
			t.Fatalf("corrupt read-back save = %v, want ErrCommitted", err)
		}
	})
}
