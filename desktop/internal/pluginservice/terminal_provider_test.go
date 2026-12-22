//go:build cgo

package pluginservice

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

// Compile the native host's test provider with an owned provider ID, not
// its standalone "test" ID. Use the exact header selected by the Go build.
func terminalImage(t *testing.T, id string, flags ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	run := func(input []byte, name string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.WaitDelay = time.Second
		cmd.Stdin = bytes.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", name, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	include := run(nil, "go", "list", "-f", "{{.Dir}}", "github.com/vivaui/viva/capi")
	source, err := os.ReadFile("../nativeplugin/testdata/terminal.c")
	if err != nil {
		t.Fatal(err)
	}
	source = bytes.Replace(source, []byte(`\"test\"`), []byte(`\"`+id+`.main\"`), 1)
	flag := "-shared"
	if runtime.GOOS == "darwin" {
		flag = "-dynamiclib"
	}
	out := filepath.Join(t.TempDir(), "terminal"+terminalTestExt())
	header, err := os.ReadFile(filepath.Join(include, "viva.h"))
	if err != nil {
		t.Fatal(err)
	}
	args := []string{flag, "-fPIC", "-I../nativeplugin", "-I" + include, "-DTEST_VIVA_SHA256=" + hashHex(header), "-x", "c", "-", "-o", out}
	run(source, run(nil, "go", "env", "CC"), append(args, flags...)...)
	image, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return image
}

func terminalTestExt() string {
	return map[string]string{"darwin": ".dylib", "linux": ".so", "windows": ".dll"}[runtime.GOOS]
}

func installTerminal(t *testing.T, s *Service, id string, image []byte, bundled bool) nativeFixture {
	t.Helper()
	ctx := t.Context()
	declaration := fixtureDeclaration(t, "ui/native-terminal.plugin.json", id)
	view := core.PluginNativeView{Library: "lib/display" + terminalTestExt(), SHA256: hashHex(image)}
	provider := declaration["ui"].(map[string]any)["terminalProviders"].([]any)[0].(map[string]any)
	provider["nativeView"] = view
	if !bundled {
		declaration["vendor"].(map[string]any)["signatureRequirement"] = "none"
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
					if source.PluginID != id || source.View != f.source.View || source.Package != f.source.Package {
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
	for _, bundled := range []bool{true, false} {
		t.Run(map[bool]string{false: "community", true: "bundled"}[bundled], func(t *testing.T) {
			s := openBundleService(t, t.TempDir())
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
			if result.Selected == nil || load != nil || !errors.Is(err, nativeplugin.ErrTerminalViva) || nativeplugin.Stats().Checks != before.Checks+1 {
				t.Fatalf("expected preflight after selection and digest verification: %+v %v", result, err)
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
	var gotPatch string
	settings, err := s.OpenTerminalSettings(ctx, id, id+".main", func(patch json.RawMessage) nativeplugin.TerminalStatus {
		gotPatch = string(patch)
		return nativeplugin.TerminalOK
	}, nil)
	if err != nil || settings == nil {
		t.Fatalf("OpenTerminalSettings: %v", err)
	}
	runtime.LockOSThread()
	if err := settings.Mount(); err != nil {
		runtime.UnlockOSThread()
		t.Fatalf("Mount: %v", err)
	}
	if err := settings.Configure(json.RawMessage(`{"trigger":true}`)); err != nil {
		runtime.UnlockOSThread()
		t.Fatalf("Configure: %v", err)
	}
	if err := settings.Close(); err != nil {
		runtime.UnlockOSThread()
		t.Fatalf("Close: %v", err)
	}
	runtime.UnlockOSThread()
	if gotPatch != `{"scrollback":2000}` {
		t.Fatalf("gotPatch = %q, want {\"scrollback\":2000}", gotPatch)
	}
	if err := s.Disable(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	providers, err = s.EnabledTerminalProviders(ctx)
	if err != nil || len(providers) != 0 {
		t.Fatalf("disabled plugin still listed: %+v, err = %v", providers, err)
	}
	if disabled, err := s.OpenTerminalSettings(ctx, id, id+".main", func(json.RawMessage) nativeplugin.TerminalStatus { return nativeplugin.TerminalOK }, nil); disabled != nil || !errors.Is(err, ErrBackendSuperseded) {
		t.Fatalf("opened settings for disabled plugin: %v, %v", disabled, err)
	}
}
