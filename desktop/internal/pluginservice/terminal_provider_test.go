//go:build cgo

package pluginservice

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

func terminalImage(t *testing.T, id string, flags ...string) []byte {
	t.Helper()
	root := t.TempDir()
	name := contractfixture.TerminalLibrary(t, root, id, terminalTestExt(), flags...)
	image, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return image
}

func terminalTestExt() string {
	return map[string]string{"darwin": ".dylib", "linux": ".so", "windows": ".dll"}[runtime.GOOS]
}

func installTerminal(t *testing.T, s *Service, id string, image []byte, bundled bool, changes ...func(map[string]any, core.PluginNativeView)) nativeFixture {
	t.Helper()
	ctx := t.Context()
	declaration := fixtureDeclaration(t, "ui/native-terminal.plugin.json", id)
	view := core.PluginNativeView{Library: "lib/display" + terminalTestExt(), SHA256: hashHex(image)}
	provider := declaration["ui"].(map[string]any)["terminalProviders"].([]any)[0].(map[string]any)
	provider["nativeView"] = view
	if !bundled {
		declaration["vendor"].(map[string]any)["signatureRequirement"] = "none"
	}
	for _, change := range changes {
		change(declaration, view)
	}
	f := nativeFixture{service: s, approvals: plugintrust.New(s.preferences), source: NativeSource{
		PluginID: id, Version: "1.0.0", Package: t.TempDir(), Surface: "terminalProvider:" + id + ".main",
		View: view, manifest: []byte(encodeManifest(t, declaration)),
	}}
	f.write(t, pluginpkg.ManifestFile, f.source.manifest)
	f.write(t, view.Library, image)
	if bundled {
		public, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		doc := publisherSignature{SchemaVersion: 1, Algorithm: "ed25519", KeyID: "terminal-test", PluginID: id, PluginVersion: f.source.Version, Files: f.inspect(t).Files}
		doc.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, doc.payload()))
		f.write(t, publisherFile, mustMarshal(doc))
		pin := hashHex([]byte(packageLines(f.inspect(t).Files, "")))
		f.catalog = nativeCatalog{keys: map[string]string{doc.KeyID: hex.EncodeToString(public)}, releases: []nativeRelease{{id, f.source.Version, doc.KeyID, pin}}}
		if err := nativeArchive(t, f).install(ctx, s); err != nil {
			t.Fatal(err)
		}
	} else {
		plan := nativeArchive(t, f).prepare(t, ctx, s, plugintrust.Disk)
		if out := s.CommitInstall(ctx, nil, plan, nil); !out.Installed || out.ApprovalErr != nil || out.EnableErr != nil {
			t.Fatalf("install: %+v", out)
		}
	}
	f.source.Package = filepath.Join(s.Root, id, f.source.Version)
	record, found, err := s.Manager.Approval(id, f.source.Version)
	if err != nil || !found || !nativeApproved(record, f.source) {
		t.Fatalf("missing reviewed library or grants: %+v, %v", record, err)
	}
	f.record = record
	t.Cleanup(func() { s.ReserveLifecycle(id).Release() })
	return f
}

func terminalOptions() TerminalProviderOptions {
	return TerminalProviderOptions{
		Authority: "remote",
		Stream: &nativeplugin.TerminalStream{
			Read:   func([]byte) (int, nativeplugin.TerminalStatus) { return 0, nativeplugin.TerminalLater },
			Write:  func([]byte) (int, nativeplugin.TerminalStatus) { return 0, nativeplugin.TerminalLater },
			Resize: func(uint32, uint32, uint32, uint32) nativeplugin.TerminalStatus { return nativeplugin.TerminalOK },
		},
		Wake: func() {}, Emit: func(json.RawMessage) nativeplugin.TerminalStatus { return nativeplugin.TerminalOK },
		GrantedFeatures: nativeplugin.TerminalInteractive, RequiredFeatures: []string{"interactive"},
		Go: func(work func()) { work() },
	}
}

func checkTerminalLog(t *testing.T, id, event, code string) {
	t.Helper()
	drained, err := core.NewClient().DrainCoreEvents(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var found []core.CoreEvent
	for _, fact := range drained.Events {
		if fact.Channel == "plugins/"+id+"/host" && strings.HasPrefix(fact.Event, "plugins.operation.") {
			found = append(found, fact)
		}
	}
	if event == "" && len(found) == 0 {
		return
	}
	if len(found) != 1 || found[0].Event != event || found[0].Op == "" || found[0].Fields["operation"] != "terminalProvider/open" ||
		(code != "" && found[0].Fields["code"] != code) {
		t.Fatalf("expected %q %q exactly once: %+v", event, code, found)
	}
}

func TestTerminalProviderInstalledToBinding(t *testing.T) {
	const id = "org.example.canvas"
	image := terminalImage(t, id)
	for _, bundled := range []bool{false, true} {
		t.Run(map[bool]string{false: "community", true: "bundled"}[bundled], func(t *testing.T) {
			s := openBundleService(t, t.TempDir())
			f := installTerminal(t, s, id, image, bundled)
			o := terminalOptions()
			if !bundled {
				if _, load, err := s.OpenTerminalProvider(t.Context(), o); load != nil || !errors.Is(err, ErrNativeConsent) {
					t.Fatalf("installation alone consented: %v", err)
				}
				o.Explicit = &core.TerminalProviderPreference{PluginID: id, ProviderID: id + ".main", VariantID: "B"}
				o.Consent = func(source NativeSource) NativeConsent {
					if source.PluginID != id || !source.View.SameView(f.source.View) || source.Package != f.source.Package {
						t.Fatal("wrong consent target")
					}
					return NativeSession
				}
			}
			result, load, err := s.OpenTerminalProvider(t.Context(), o)
			if err != nil || load == nil || result.Selected == nil || result.Selected.VariantID != "B" {
				t.Fatalf("open: %+v, %v", result, err)
			}
			checkTerminalLog(t, id, "", "")
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			terminal, err := load.Mount()
			if err != nil {
				t.Fatal(err)
			}
			if terminal.Features() != nativeplugin.TerminalInteractive {
				t.Errorf("granted unapproved features: %x", terminal.Features())
			}
			if err := terminal.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := load.Mount(); err == nil {
				t.Fatal("mounted twice")
			}
			checkTerminalLog(t, id, "plugins.operation.finished", "")
			o.Explicit, o.Consent = nil, nil
			_, load, err = s.OpenTerminalProvider(t.Context(), o)
			if err != nil || load == nil {
				t.Fatalf("lost reusable consent: %v", err)
			}
			s.ReserveLifecycle(id).Release()
			if _, err := load.Mount(); !errors.Is(err, ErrBackendSuperseded) {
				t.Fatalf("stale mount: %v", err)
			}
			checkTerminalLog(t, id, "", "")
		})
	}
}

func TestTerminalProviderRejectsIncompatibleViva(t *testing.T) {
	const id = "org.example.incompatible"
	image := terminalImage(t, id, "-DOLD_BUILD")
	for _, mode := range []core.NativeExecutionMode{core.NativeExecutionAuto, core.NativeExecutionInProcess} {
		for _, bundled := range []bool{true, false} {
			t.Run(string(mode)+"/"+map[bool]string{false: "community", true: "bundled"}[bundled], func(t *testing.T) {
				s := openBundleService(t, t.TempDir())
				if err := s.SetDefaultNativeExecution(mode); err != nil {
					t.Fatal(err)
				}
				installTerminal(t, s, id, image, bundled)
				o := terminalOptions()
				before := nativeplugin.Stats()
				if !bundled {
					if _, load, err := s.OpenTerminalProvider(t.Context(), o); load != nil || !errors.Is(err, ErrNativeConsent) || nativeplugin.Stats() != before {
						t.Fatalf("inspected a library without load consent: %v", err)
					}
					o.Explicit = &core.TerminalProviderPreference{PluginID: id, ProviderID: id + ".main"}
					o.Consent = func(NativeSource) NativeConsent { return NativeAlways }
				}
				result, load, err := s.OpenTerminalProvider(t.Context(), o)
				if result.Selected == nil || load != nil || !errors.Is(err, nativeplugin.ErrTerminalViva) {
					t.Fatalf("expected incompatible Viva after selection: %+v %v", result, err)
				}
				after := nativeplugin.Stats()
				if mode == core.NativeExecutionInProcess {
					if after.Checks != before.Checks+1 {
						t.Fatalf("missing in-process digest check: before %+v, after %+v", before, after)
					}
				} else if after != before {
					t.Fatalf("isolated preflight touched the host loader: before %+v, after %+v", before, after)
				}
				checkTerminalLog(t, id, "plugins.operation.failed", "host.initializeFailed")
				if !bundled {
					o.Explicit, o.Consent = nil, nil
					if _, load, err := s.OpenTerminalProvider(t.Context(), o); load != nil || !errors.Is(err, ErrNativeConsent) {
						t.Fatalf("remembered consent after failed preflight: %v", err)
					}
				}
			})
		}
	}
}

func TestTerminalProviderFiltersAndRechecks(t *testing.T) {
	ctx := t.Context()
	s := openBundleService(t, t.TempDir())
	image := []byte("synthetic invalid image")
	const id = "org.example.trusted"
	installTerminal(t, s, id, image, true)
	other := installTerminal(t, s, "org.example.unapproved", image, false)
	o := terminalOptions()
	result, load, err := s.OpenTerminalProvider(ctx, o)
	if !errors.Is(err, nativeplugin.ErrLaunch) || load != nil || result.Selected == nil || result.Selected.PluginID != id {
		t.Fatalf("unapproved peer competed or invalid library opened: %+v %v", result, err)
	}
	checkTerminalLog(t, id, "plugins.operation.failed", "host.launchFailed")
	before := nativeplugin.Stats()
	o.Explicit = &core.TerminalProviderPreference{PluginID: other.source.PluginID, ProviderID: other.source.PluginID + ".main"}
	o.Consent = func(NativeSource) NativeConsent { return NativeOnce }
	bad := other.record
	bad.Permissions = []string{"ui.contribute"}
	other.approve(t, bad)
	if _, load, err := s.OpenTerminalProvider(ctx, o); load != nil || !errors.Is(err, ErrPackageRead) {
		t.Fatalf("declaration replaced approval: %v", err)
	}
	other.approve(t, other.record)
	other.write(t, publisherFile, []byte("{}"))
	other.record.ContentDigest = other.inspect(t).ContentDigest
	other.approve(t, other.record)
	if _, load, err := s.OpenTerminalProvider(ctx, o); load != nil || !errors.Is(err, ErrPackageRead) {
		t.Fatalf("ignored invalid community signature: %v", err)
	}
	// Swap the library during a real prompt, between discovery and recheck.
	f := installTerminal(t, s, "org.example.swapped", image, false)
	o.Explicit = &core.TerminalProviderPreference{PluginID: f.source.PluginID, ProviderID: f.source.PluginID + ".main"}
	o.Consent = func(NativeSource) NativeConsent {
		f.write(t, f.source.View.Library, []byte("changed after selection"))
		return NativeOnce
	}
	if _, load, err := s.OpenTerminalProvider(ctx, o); load != nil || !errors.Is(err, ErrPackageRead) {
		t.Fatalf("swapped library: %v", err)
	}
	checkTerminalLog(t, f.source.PluginID, "plugins.operation.failed", "host.executableUnavailable")
	if nativeplugin.Stats() != before {
		t.Fatal("denied load reached the native loader")
	}
}

func TestTerminalProviderChoicesRequireLiveGrants(t *testing.T) {
	ctx := t.Context()
	s := openBundleService(t, t.TempDir())
	image := []byte("selection should not map this")
	first := installTerminal(t, s, "org.example.one", image, true)
	second := installTerminal(t, s, "org.example.two", image, false)
	o := terminalOptions()
	before := nativeplugin.Stats()
	o.Explicit = &core.TerminalProviderPreference{PluginID: second.source.PluginID, ProviderID: second.source.PluginID + ".main", VariantID: "A"}
	prompts := 0
	o.Consent = func(NativeSource) NativeConsent { prompts++; return NativeCheck }
	if result, load, err := s.OpenTerminalProvider(ctx, o); err != nil || load != nil || result.Status != "unavailable" || prompts != 0 {
		t.Fatalf("prompt for incompatible variant: %+v, %v", result, err)
	}
	o.Explicit.VariantID = "B"
	if _, load, err := s.OpenTerminalProvider(ctx, o); !errors.Is(err, ErrNativeConsent) || load != nil || prompts != 1 {
		t.Fatalf("denial fell back: %v", err)
	}
	// The host's existing plugin-wide, exact-tree grant qualifies a peer.
	tree := hashHex([]byte(packageLines(second.inspect(t).Files, "")))
	if err := plugintrust.NewNativeTrust(s.preferences).Trust(second.source.PluginID, tree); err != nil {
		t.Fatal(err)
	}
	o.Explicit, o.Consent = nil, nil
	result, load, err := s.OpenTerminalProvider(ctx, o)
	if err != nil || load != nil || result.Status != "needsSelection" || len(result.Choices) != 2 ||
		result.Choices[0].PluginID != first.source.PluginID || result.Choices[1].PluginID != second.source.PluginID {
		t.Fatalf("multiple eligible providers: %+v, %v", result, err)
	}
	if err := s.Disable(ctx, second.source.PluginID, nil); err != nil {
		t.Fatal(err)
	}
	o.Explicit = &core.TerminalProviderPreference{PluginID: second.source.PluginID, ProviderID: second.source.PluginID + ".main"}
	if result, load, err := s.OpenTerminalProvider(ctx, o); err != nil || load != nil || result.Status != "unavailable" {
		t.Fatalf("disabled selection: %+v, %v", result, err)
	}
	if nativeplugin.Stats() != before {
		t.Fatal("selection mapped a library")
	}
	checkTerminalLog(t, second.source.PluginID, "", "")
}

func TestTerminalProviderBindingFailureAndCancellation(t *testing.T) {
	const id = "org.example.unbound"
	image := terminalImage(t, "org.example.different")
	s := openBundleService(t, t.TempDir())
	installTerminal(t, s, id, image, true)
	o := terminalOptions()
	// The isolated helper binds before open returns; a failed bind never reaches Mount.
	before := nativeplugin.Stats()
	result, failed, openErr := s.OpenTerminalProvider(t.Context(), o)
	var call *nativeplugin.TerminalCallError
	if result.Selected == nil || failed != nil || !errors.As(openErr, &call) || call.Operation != "bind" || call.Status != nativeplugin.TerminalFailed {
		t.Fatalf("expected isolated bind failure during open: %+v, %v", result, openErr)
	}
	if nativeplugin.Stats() != before {
		t.Fatal("failed helper bind touched the host loader")
	}
	checkTerminalLog(t, id, "plugins.operation.failed", "host.initializeFailed")

	// Only the in-process path defers binding until Mount.
	if err := s.SetDefaultNativeExecution(core.NativeExecutionInProcess); err != nil {
		t.Fatal(err)
	}
	for _, retire := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		_, load, err := s.OpenTerminalProvider(ctx, o)
		if err != nil || load == nil {
			cancel()
			t.Fatalf("open: %v", err)
		}
		if retire {
			cancel()
		}
		runtime.LockOSThread()
		_, err = load.Mount()
		runtime.UnlockOSThread()
		cancel()
		if err == nil {
			t.Fatal("unexpected bind")
		}
		if retire {
			checkTerminalLog(t, id, "", "")
		} else {
			checkTerminalLog(t, id, "plugins.operation.failed", "host.initializeFailed")
		}
	}
}

// A terminal's tabs, its settings page and a tool window that uses the same library get one
// answer: automatically none of them maps it into this process (terminals isolate by default),
// and a tool window on a host that cannot isolate it is refused instead; with a global in-process
// default all of them run in process.
func TestEverySurfaceOfATerminalLibraryRunsWhereItWasDecided(t *testing.T) {
	const id = "org.example.shared"
	image := terminalImage(t, id)
	s := openBundleService(t, t.TempDir())
	f := installTerminal(t, s, id, image, true, func(manifest map[string]any, view core.PluginNativeView) {
		manifest["activationEvents"] = append(manifest["activationEvents"].([]any), "onView:"+id+".panel")
		manifest["ui"].(map[string]any)["toolWindows"] = []any{
			map[string]any{"id": id + ".panel", "title": "Panel", "placement": "right", "nativeView": view},
		}
	})
	panel := f.source
	panel.Surface = "toolWindow:" + id + ".panel"
	for _, isolated := range []bool{true, false} { // isolated first, while nothing has mapped the library
		defaultMode := core.NativeExecutionInProcess
		if isolated {
			defaultMode = core.NativeExecutionAuto
		}
		if err := s.SetDefaultNativeExecution(defaultMode); err != nil {
			t.Fatal(err)
		}
		before := nativeplugin.Stats()
		_, load, err := s.OpenTerminalProvider(t.Context(), terminalOptions())
		if err != nil || load == nil {
			t.Fatalf("isolated %v: open terminal: %v", isolated, err)
		}
		if _, inside := load.terminal.(*nativeplugin.Terminal); inside == isolated {
			t.Errorf("isolated %v: got %T", isolated, load.terminal)
		}
		settings, err := s.OpenTerminalSettings(t.Context(), id, id+".main", func(json.RawMessage) nativeplugin.TerminalStatus { return nativeplugin.TerminalOK }, nil)
		if err != nil {
			t.Fatalf("isolated %v: open settings: %v", isolated, err)
		}
		if _, inside := settings.(*nativeplugin.TerminalSettings); inside == isolated {
			t.Errorf("isolated %v: got %T", isolated, settings)
		}
		if err := errors.Join(settings.Close(), load.Close()); err != nil {
			t.Error(err)
		}
		admission, err := s.ResolveNative(t.Context(), panel, NativeCheck)
		if isolated {
			if err != nil || admission.Execution.Mode != nativeplugin.Isolated || admission.Execution.Executable == "" {
				t.Errorf("the tool window with the terminal's library: %+v, %v", admission.Execution, err)
			}
			s.nativeIsolable = []string{"terminalProvider"} // on a host that can do less, it is refused
			if admission, err := s.ResolveNative(t.Context(), panel, NativeCheck); !errors.Is(err, nativeplugin.ErrIsolated) || admission.Execution != (nativeplugin.Execution{}) {
				t.Errorf("a tool window got the terminal's library: %+v, %v", admission.Execution, err)
			}
			s.nativeIsolable = nativeplugin.IsolableSurfaces()
			if after := nativeplugin.Stats(); after != before {
				t.Errorf("the library reached this process: %+v, was %+v", after, before)
			}
		} else if err != nil || admission.Execution.Mode != nativeplugin.InProcess || nativeplugin.Stats().Mappings != before.Mappings+1 {
			t.Errorf("in process: %+v, %v, %+v", admission.Execution, err, nativeplugin.Stats())
		}
	}
}

// The user's choice for a plugin wins over the global default and automatic rule, in both
// directions, and lasts until the plugin is uninstalled. While it cannot be read, nothing runs:
// the user may have isolated the plugin.
func TestUserChoosesWhereATerminalLibraryRuns(t *testing.T) {
	const id = "org.example.chosen"
	s := openBundleService(t, t.TempDir())
	installTerminal(t, s, id, terminalImage(t, id), true)
	for _, tc := range []struct {
		defaultMode        core.NativeExecutionMode
		choice             core.NativeExecutionMode
		automatic, applies core.NativeExecutionMode
	}{
		{core.NativeExecutionAuto, core.NativeExecutionAuto, core.NativeExecutionIsolated, core.NativeExecutionIsolated},
		{core.NativeExecutionAuto, core.NativeExecutionInProcess, core.NativeExecutionIsolated, core.NativeExecutionInProcess},
		{core.NativeExecutionInProcess, core.NativeExecutionAuto, core.NativeExecutionInProcess, core.NativeExecutionInProcess},
		{core.NativeExecutionInProcess, core.NativeExecutionIsolated, core.NativeExecutionInProcess, core.NativeExecutionIsolated},
		{core.NativeExecutionIsolated, core.NativeExecutionInProcess, core.NativeExecutionIsolated, core.NativeExecutionInProcess},
		{core.NativeExecutionIsolated, core.NativeExecutionAuto, core.NativeExecutionIsolated, core.NativeExecutionIsolated},
		{core.NativeExecutionInProcess, core.NativeExecutionIsolated, core.NativeExecutionInProcess, core.NativeExecutionIsolated}, // uninstalled with it
	} {
		if err := s.SetDefaultNativeExecution(tc.defaultMode); err != nil {
			t.Fatal(err)
		}
		if err := s.SetNativeExecution(id, tc.choice); err != nil {
			t.Fatal(err)
		}
		entries, err := s.CurrentInstalled(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		shown, err := s.NativeExecutions(t.Context(), entries)
		if got := shown[id]; err != nil || got.Choice != tc.choice || got.Automatic != tc.automatic || len(got.Modes) != 2 {
			t.Errorf("%+v: the page shows %+v, %v", tc, got, err)
		}
		_, load, err := s.OpenTerminalProvider(t.Context(), terminalOptions())
		if err != nil {
			t.Fatalf("%+v: %v", tc, err)
		}
		if _, inside := load.terminal.(*nativeplugin.Terminal); inside != (tc.applies == core.NativeExecutionInProcess) {
			t.Errorf("%+v: got %T", tc, load.terminal)
		}
		if err := load.Close(); err != nil {
			t.Error(err)
		}
	}

	path := s.preferences.Path(pluginstate.ExecutionFileName)
	recorded, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, load, err := s.OpenTerminalProvider(t.Context(), terminalOptions()); err == nil || load != nil {
		t.Errorf("a terminal opened while the choice could not be read: %v", err)
	}
	if err := os.WriteFile(path, recorded, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Uninstall(t.Context(), id, nil); err != nil {
		t.Fatal(err)
	}
	if left, err := pluginstate.Executions(s.preferences); err != nil || len(left) != 0 {
		t.Errorf("after the uninstall: %v, %v", left, err)
	}
}

// A version that crashed Lithe repeatedly does not get into Lithe's process again: what can run
// in a process of its own does, the rest does not run at all. Neither ends by itself, only when
// the user allows the plugin again.
func TestPluginThatCrashedRepeatedlyStaysOutOfThisProcess(t *testing.T) {
	if !slices.Contains(nativeplugin.IsolableSurfaces(), "terminalProvider") {
		t.Skip("this build cannot run a terminal in a process of its own")
	}
	const id = "org.example.crashing"
	s := openBundleService(t, t.TempDir())
	s.nativeIsolable = []string{"terminalProvider"}
	f := installTerminal(t, s, id, terminalImage(t, id), true, func(manifest map[string]any, view core.PluginNativeView) {
		manifest["activationEvents"] = append(manifest["activationEvents"].([]any), "onView:"+id+".panel")
		manifest["ui"].(map[string]any)["toolWindows"] = []any{
			map[string]any{"id": id + ".panel", "title": "Panel", "placement": "right", "nativeView": view},
		}
	})
	panel := f.source
	panel.Surface = "toolWindow:" + id + ".panel"
	crash := func(version string, day int64) {
		t.Helper()
		if err := pluginstate.RecordCrash(s.preferences, id, core.NativeCrash{Version: version, AtMS: day * 24 * 60 * 60 * 1000}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, out bool) {
		t.Helper()
		before := nativeplugin.Stats()
		_, load, err := s.OpenTerminalProvider(t.Context(), terminalOptions())
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if _, inside := load.terminal.(*nativeplugin.Terminal); inside == out {
			t.Errorf("%s: got %T", when, load.terminal)
		}
		if err := load.Close(); err != nil {
			t.Error(err)
		}
		admission, err := s.ResolveNative(t.Context(), panel, NativeCheck)
		if out != errors.Is(err, ErrNativePaused) || out == (admission.Execution.Mode == nativeplugin.InProcess) {
			t.Errorf("%s: the tool window got %+v, %v", when, admission.Execution, err)
		}
		if out && nativeplugin.Stats() != before {
			t.Errorf("%s: the library reached this process", when)
		}
		entries, err := s.CurrentInstalled(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		// The tool window cannot be isolated here, so the page offers no mode and marks the plugin.
		if shown, err := s.NativeExecutions(t.Context(), entries); err != nil || shown[id].Paused() != out || shown[id].Moved() {
			t.Errorf("%s: the page shows %+v, %v", when, shown[id], err)
		}
	}
	// Out first, while nothing has mapped the library. Global in-process default keeps the
	// non-isolable tool window eligible to run in process once resumed, while repeated crashes
	// still keep it out of Lithe's process.
	if err := s.SetDefaultNativeExecution(core.NativeExecutionInProcess); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNativeExecution(id, core.NativeExecutionInProcess); err != nil {
		t.Fatal(err)
	}
	crash("1.0.0", 1)
	crash("1.0.0", 2)
	check("after two crashes, against an older choice", true)
	if err := s.SetNativeExecution(id, core.NativeExecutionAuto); err != nil {
		t.Fatal(err)
	}
	check("the automatic choice does not lift it", true)
	if err := s.ResumeNative(id); err != nil {
		t.Fatal(err)
	}
	check("resumed", false)
	crash("1.0.0", 3)
	crash("0.9.0", 3)
	check("after one more crash and one of another version", false)
	crash("1.0.0", 4)
	check("after the second one since", true)
	if err := s.SetNativeExecution(id, core.NativeExecutionInProcess); err != nil {
		t.Fatal(err)
	}
	check("the user chose this process again", false)

	path := s.preferences.Path(pluginstate.CrashesFileName)
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveNative(t.Context(), panel, NativeCheck); err != nil {
		t.Errorf("a damaged record keeps the plugin from running: %v", err)
	}
	crash("1.0.0", 5)
	if err := s.Uninstall(t.Context(), id, nil); err != nil {
		t.Fatal(err)
	}
	if left, err := pluginstate.Crashes(s.preferences); err != nil || len(left) != 0 {
		t.Errorf("after the uninstall: %v, %v", left, err)
	}
}

func TestEnabledTerminalProvidersAndSettingsOpen(t *testing.T) {
	ctx := t.Context()
	const id = "org.example.settings"
	image := terminalImage(t, id)
	s := openBundleService(t, t.TempDir())
	providers, err := s.EnabledTerminalProviders(ctx)
	if err != nil || len(providers) != 0 {
		t.Fatalf("empty service providers = %+v, err = %v", providers, err)
	}
	installTerminal(t, s, id, image, true)
	providers, err = s.EnabledTerminalProviders(ctx)
	if err != nil || len(providers) != 1 || providers[0].PluginID != id || providers[0].ProviderID != id+".main" || providers[0].Version != "1.0.0" {
		t.Fatalf("enabled providers = %+v, err = %v", providers, err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, defaultMode := range []core.NativeExecutionMode{core.NativeExecutionInProcess, core.NativeExecutionAuto} {
		if err := s.SetDefaultNativeExecution(defaultMode); err != nil {
			t.Fatal(err)
		}
		var gotPatch string
		settings, err := s.OpenTerminalSettings(ctx, id, id+".main", func(patch json.RawMessage) nativeplugin.TerminalStatus {
			gotPatch = string(patch)
			return nativeplugin.TerminalOK
		}, nil)
		if err != nil || settings == nil {
			t.Fatalf("OpenTerminalSettings: %v", err)
		}
		if err := settings.Mount(); err != nil {
			t.Fatalf("Mount: %v", err)
		}
		for limit := time.Now().Add(10 * time.Second); gotPatch == "" && time.Now().Before(limit); { // a process may answer later
			if err := settings.Configure(json.RawMessage(`{"trigger":true}`)); err != nil {
				t.Fatalf("Configure: %v", err)
			}
		}
		if err := settings.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if gotPatch != `{"scrollback":2000}` {
			t.Fatalf("gotPatch = %q, want {\"scrollback\":2000}", gotPatch)
		}
	}
	stale, err := s.OpenTerminalSettings(ctx, id, id+".main", func(json.RawMessage) nativeplugin.TerminalStatus {
		t.Error("stale update reached the settings owner")
		return nativeplugin.TerminalOK
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := stale.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := s.Disable(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	if err := stale.Mount(); !errors.Is(err, ErrBackendSuperseded) {
		t.Fatalf("mounted stale provider after disable: %v", err)
	}
	providers, err = s.EnabledTerminalProviders(ctx)
	if err != nil || len(providers) != 0 {
		t.Fatalf("disabled plugin still listed: %+v, err = %v", providers, err)
	}
	if disabled, err := s.OpenTerminalSettings(ctx, id, id+".main", func(json.RawMessage) nativeplugin.TerminalStatus { return nativeplugin.TerminalOK }, nil); disabled != nil || !errors.Is(err, ErrBackendSuperseded) {
		t.Fatalf("opened settings for disabled plugin: %v, %v", disabled, err)
	}
}
