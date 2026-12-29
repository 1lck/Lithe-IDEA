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
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestNativePublisherVectors(t *testing.T) {
	data, err := os.ReadFile(contractfixture.Path("fixtures/package-trust/signature-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var vector struct {
		Ed25519          struct{ PublicKeyHex string }
		PackageFiles     map[string]string
		CanonicalPayload struct {
			publisherSignature
			PayloadBase64, SignatureBase64 string
		}
		ContentDigest struct{ Digest string }
	}
	if err := json.Unmarshal(data, &vector); err != nil {
		t.Fatal(err)
	}
	v := vector.CanonicalPayload
	files := make(map[string]string)
	for name, data := range vector.PackageFiles {
		files[name] = hashHex([]byte(data))
	}
	v.Files = files
	key, err := hex.DecodeString(vector.Ed25519.PublicKeyHex)
	if err != nil || len(key) != ed25519.PublicKeySize {
		t.Fatal("invalid vector key")
	}
	sig, err := base64.StdEncoding.DecodeString(v.SignatureBase64)
	if err != nil || !ed25519.Verify(key, v.payload(), sig) || base64.StdEncoding.EncodeToString(v.payload()) != v.PayloadBase64 ||
		hashHex([]byte(packageLines(files, ""))) != vector.ContentDigest.Digest {
		t.Fatal("package-trust canonical bytes, signature or digest disagrees with Core")
	}
	data, err = os.ReadFile(contractfixture.CoreFixture("plugins/publisher-signature.json"))
	if err != nil {
		t.Fatal(err)
	}
	var second struct {
		Document  publisherSignature
		PublicKey []byte
		Payload   string
	}
	if err := json.Unmarshal(data, &second); err != nil {
		t.Fatal(err)
	}
	sig, err = base64.StdEncoding.DecodeString(second.Document.Signature)
	if err != nil || len(second.PublicKey) != ed25519.PublicKeySize || !ed25519.Verify(second.PublicKey, []byte(second.Payload), sig) {
		t.Fatal("legacy fixture signature is invalid over its recorded payload")
	}
	// The historical Swift example sorts the decomposed e-acute path after
	// z. Do not silently admit that alternative ordering for package-trust.
	canonical := second.Document.payload()
	if ed25519.Verify(second.PublicKey, canonical, sig) != (string(canonical) == second.Payload) {
		t.Fatal("legacy signature accepted over different bytes")
	}
}

type nativeFixture struct {
	service   *Service
	source    NativeSource
	catalog   nativeCatalog
	record    plugintrust.Record
	approvals *plugintrust.Store
}

func (f nativeFixture) write(t *testing.T, name string, data []byte) {
	t.Helper()
	path := filepath.Join(f.source.Package, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f nativeFixture) inspect(t *testing.T) plugininstall.InstalledTree {
	t.Helper()
	tree, err := plugininstall.InspectInstalled(t.Context(), f.source.Package)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func (f nativeFixture) approve(t *testing.T, record plugintrust.Record) {
	t.Helper()
	if err := f.approvals.Approve(record); err != nil {
		t.Fatal(err)
	}
}

func newNativeFixture(t *testing.T, signed bool) nativeFixture {
	return nativeVersion(t, signed, "1.0.0")
}

func nativeVersion(t *testing.T, signed bool, version string) nativeFixture {
	t.Helper()
	const id = "dev.lithe.test.panel"
	root, prefs := t.TempDir(), store.At(t.TempDir())
	s, err := Open(core.NewClient(), prefs, root)
	if err != nil {
		t.Fatal(err)
	}
	library := []byte("synthetic native image")
	view := core.PluginNativeView{Library: "lib/panel.dylib", SHA256: hashHex(library)}
	manifest := fixtureDeclaration(t, "ui/native-panel.plugin.json", id)
	manifest["version"] = version
	manifest["requires"].(map[string]any)["settings"] = 0
	manifest["settingRegions"] = []any{map[string]any{"id": "general", "nativeView": view}}
	manifest["ui"].(map[string]any)["toolWindows"].([]any)[0].(map[string]any)["nativeView"] = view
	f := nativeFixture{service: s, approvals: plugintrust.New(prefs), source: NativeSource{
		PluginID: id, Version: version, Surface: "toolWindow:" + id + ".window", Package: filepath.Join(root, id, version),
		View: view, manifest: []byte(encodeManifest(t, manifest)),
	}}
	f.write(t, pluginpkg.ManifestFile, f.source.manifest)
	f.write(t, view.Library, library)
	f.write(t, "assets/说明.txt", []byte("resource"))
	if signed {
		public, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		keyID := "test-v" + version
		doc := publisherSignature{SchemaVersion: 1, Algorithm: "ed25519", KeyID: keyID, PluginID: id, PluginVersion: version, Files: f.inspect(t).Files}
		doc.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, doc.payload()))
		data, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		f.write(t, publisherFile, data)
		f.catalog = nativeCatalog{keys: map[string]string{doc.KeyID: hex.EncodeToString(public)}, releases: []nativeRelease{{id, version, doc.KeyID, hashHex([]byte(packageLines(f.inspect(t).Files, "")))}}}
	}
	review, err := NewReviewer(s.kernel).ReviewPluginInstall(t.Context(), f.source.manifest, id, version, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.record = plugintrust.RecordFor(id, version, plugintrust.Request{Source: plugintrust.Disk, Review: review, ContentDigest: f.inspect(t).ContentDigest})
	f.approve(t, f.record)
	if _, err := s.Enable(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	entries, err := s.Manager.Installed()
	if err != nil {
		t.Fatal(err)
	}
	windows, err := s.ToolWindows(t.Context(), entries)
	if err != nil || len(windows) != 1 {
		t.Fatalf("native projection: %d windows: %v", len(windows), err)
	}
	f.source = windows[0].NativeSource("")
	t.Cleanup(func() { s.ReserveLifecycle(id).Release() })
	return f
}

func (f nativeFixture) resolve(ctx context.Context, mode NativeConsent) error {
	_, err := f.service.resolveNative(ctx, f.source, mode, f.catalog)
	return err
}

func TestNativeAdmissionPendingIdentity(t *testing.T) {
	ctx := t.Context()
	f := newNativeFixture(t, false)
	f.source.View.MaxPending = 64 // The signed/installed manifest omits the default.
	grant, err := f.service.ResolveNative(ctx, f.source, NativeSession)
	if err != nil {
		t.Fatal(err)
	}
	grant.Remember()
	f.source.View.MaxPending = 0
	if err := f.resolve(ctx, NativeCheck); err != nil {
		t.Fatalf("omitted default lost grant: %v", err)
	}
	f.source.View.MaxPending = 128
	for _, mode := range []NativeConsent{NativeCheck, NativeOnce, NativeSession} {
		if err := f.resolve(ctx, mode); !errors.Is(err, ErrPackageRead) {
			t.Errorf("mode %d accepted mismatched limit or failed for wrong reason: %v", mode, err)
		}
	}
}

func TestNativeAdmissionReceiptRequired(t *testing.T) {
	f := newNativeFixture(t, false)
	f.write(t, "assets/说明.txt", []byte("changed"))
	for _, mode := range []NativeConsent{NativeOnce, NativeSession} {
		if err := f.resolve(t.Context(), mode); !errors.Is(err, ErrPackageRead) {
			t.Errorf("mode %d did not reject changed package: %v", mode, err)
		}
	}
}

func TestNativeOfficialRequiresBothHostPinAndPublisher(t *testing.T) {
	f := newNativeFixture(t, true)
	if err := f.resolve(t.Context(), NativeCheck); !errors.Is(err, ErrNativeConsent) {
		t.Fatalf("a signed and pinned disk install bypassed consent: %v", err)
	}
	if err := f.resolve(t.Context(), NativeOnce); err != nil {
		t.Fatal(err)
	}
	if f.service.NativeCandidate(f.source) {
		t.Fatal("test package trusted by production defaults")
	}
	for _, change := range []string{"empty", "other id", "other version", "no key", "wrong digest", "wrong key", "wrong surface", "wrong library", "no approval", "other permissions"} {
		t.Run(change, func(t *testing.T) {
			g := f
			g.catalog.releases = []nativeRelease{f.catalog.releases[0]}
			switch change {
			case "empty":
				g.catalog = nativeCatalog{}
			case "other id":
				g.catalog.releases[0].id += ".other"
			case "other version":
				g.catalog.releases[0].version = "1.0.1"
			case "no key":
				g.catalog.keys = nil
			case "wrong digest":
				g.catalog.releases[0].treeSHA256 = strings.Repeat("0", 64)
			case "wrong key":
				public, _, err := ed25519.GenerateKey(rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
				g.catalog.keys = map[string]string{g.catalog.releases[0].keyID: hex.EncodeToString(public)}
			case "wrong surface":
				g.source.Surface = "settingRegion:other"
			case "wrong library":
				g.source.View.Library = "assets/说明.txt"
			case "no approval":
				if err := f.approvals.Forget(f.source.PluginID, f.source.Version); err != nil {
					t.Fatal(err)
				}
				defer f.approve(t, f.record)
			case "other permissions":
				g.record.Permissions = []string{"ui.contribute", "backend.launch"}
				g.approve(t, g.record)
				defer f.approve(t, f.record)
			}
			if err := g.resolve(t.Context(), NativeCheck); err == nil {
				t.Fatal("admitted changed evidence")
			}
		})
	}
}

func TestNativeOfficialRejectsReplacedBytesEvenWithRewrittenApproval(t *testing.T) {
	for _, change := range []string{"assets/说明.txt", "lib/panel.dylib", "plugin.json", "extra", "missing", "signature", "duplicate", "no signature"} {
		t.Run(change, func(t *testing.T) {
			f := newNativeFixture(t, true)
			switch change {
			case "plugin.json":
				f.source.manifest = append(bytes.Clone(f.source.manifest), '\n')
				f.write(t, change, f.source.manifest)
			case "missing", "no signature":
				path := publisherFile
				if change == "missing" {
					path = "assets/说明.txt"
				}
				if err := os.Remove(filepath.Join(f.source.Package, path)); err != nil {
					t.Fatal(err)
				}
			case "signature", "duplicate":
				data, err := os.ReadFile(filepath.Join(f.source.Package, publisherFile))
				if err != nil {
					t.Fatal(err)
				}
				if change == "duplicate" {
					data = append([]byte(`{"keyID":"wrong",`), data[1:]...)
				} else {
					var doc publisherSignature
					if err := json.Unmarshal(data, &doc); err != nil {
						t.Fatal(err)
					}
					doc.Signature = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
					data, err = json.Marshal(doc)
					if err != nil {
						t.Fatal(err)
					}
				}
				f.write(t, publisherFile, data)
			default:
				f.write(t, change, []byte("replaced"))
			}
			tree := f.inspect(t)
			f.record.ContentDigest = tree.ContentDigest
			f.approve(t, f.record)
			// Even a pin over the damaged package cannot substitute for a signature.
			f.catalog.releases[0].treeSHA256 = hashHex([]byte(packageLines(tree.Files, "")))
			for _, mode := range []NativeConsent{NativeCheck, NativeOnce, NativeSession} {
				if err := f.resolve(t.Context(), mode); err == nil {
					t.Fatalf("admitted with mode %d", mode)
				}
			}
		})
	}
}

func TestNativeSessionRechecksAndRevokes(t *testing.T) {
	for _, change := range []string{"disable", "uninstall", "approval", "tree", "reinstall", "displaced", "cancel"} {
		t.Run(change, func(t *testing.T) {
			f := newNativeFixture(t, false)
			s, source, ctx := f.service, f.source, t.Context()
			if err := f.resolve(ctx, NativeOnce); err != nil || s.NativeCandidate(source) {
				t.Fatalf("one-shot consent: %v", err)
			}
			grant, err := s.ResolveNative(ctx, source, NativeSession)
			if err != nil || grant.Remember == nil || s.NativeCandidate(source) {
				t.Fatalf("premature grant: %v", err)
			}
			grant.Remember()
			if err := f.resolve(ctx, NativeCheck); err != nil || !s.NativeCandidate(source) {
				t.Fatalf("reopen failed: %v", err)
			}
			other := source
			other.Surface = "settingRegion:panel"
			if s.NativeCandidate(other) {
				t.Fatal("shared across surfaces")
			}
			switch change {
			case "disable":
				if err := s.Disable(ctx, source.PluginID, nil); err != nil {
					t.Fatal(err)
				}
				if err := f.resolve(ctx, NativeOnce); err == nil {
					t.Fatal("disabled plugin opened")
				}
				if _, err := s.Enable(ctx, source.PluginID); err != nil {
					t.Fatal(err)
				}
				grant.Remember()
			case "uninstall":
				if err := s.Uninstall(ctx, source.PluginID, nil); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(source.Package); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("package survived")
				}
				if _, ok, err := s.Manager.Approval(source.PluginID, source.Version); ok || err != nil {
					t.Fatal("approval survived")
				}
			case "approval":
				f.record.ArchiveSHA256 = strings.Repeat("ab", 32)
				f.approve(t, f.record)
			case "tree":
				f.write(t, "assets/说明.txt", []byte("substitute"))
				f.record.ContentDigest = f.inspect(t).ContentDigest
				f.approve(t, f.record)
			case "reinstall":
				if err := os.Rename(source.Package, source.Package+".old"); err != nil {
					t.Fatal(err)
				}
				if err := os.CopyFS(source.Package, os.DirFS(source.Package+".old")); err != nil {
					t.Fatal(err)
				}
			case "displaced":
				s.ObserveDisplaced(source.PluginID)
			case "cancel":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				if err := f.resolve(cancelled, NativeCheck); !errors.Is(err, context.Canceled) {
					t.Fatalf("cancel: %v", err)
				}
				return
			}
			if err := f.resolve(ctx, NativeCheck); err == nil || s.NativeCandidate(source) {
				t.Fatal("stale session grant survived")
			}
		})
	}
}

func TestNativeAlwaysTrustCoversPluginUntilUninstall(t *testing.T) {
	f := newNativeFixture(t, false)
	s, source, ctx := f.service, f.source, t.Context()
	trust := plugintrust.NewNativeTrust(s.preferences)
	if err := f.resolve(ctx, NativeCheck); !errors.Is(err, ErrNativeConsent) || s.NativeCandidate(source) {
		t.Fatalf("untrusted plugin skipped consent: %v", err)
	}
	grant, err := s.ResolveNative(ctx, source, NativeAlways)
	if err != nil || grant.Persist == nil {
		t.Fatalf("always consent: %v", err)
	}
	if ok, _ := trust.Known(source.PluginID); ok {
		t.Fatal("trust saved before the view mounted")
	}
	if err := grant.Persist(); err != nil {
		t.Fatal(err)
	}
	other := source
	other.Surface = "settingRegion:general"
	other.Package = source.Package
	if !s.NativeCandidate(other) {
		t.Fatal("always trust did not cover the plugin's other surfaces")
	}
	if err := f.resolve(ctx, NativeCheck); err != nil {
		t.Fatalf("trusted plugin asked again: %v", err)
	}
	f.write(t, "assets/说明.txt", []byte("changed"))
	if err := f.resolve(ctx, NativeCheck); !errors.Is(err, ErrPackageRead) {
		t.Fatalf("always trust skipped the package check: %v", err)
	}
	f.write(t, "assets/说明.txt", []byte("resource"))
	if err := s.Uninstall(ctx, source.PluginID, nil); err != nil {
		t.Fatal(err)
	}
	if ok, err := trust.Present(source.PluginID); err != nil || ok || s.NativeCandidate(source) {
		t.Fatalf("uninstall kept the trust: %v", err)
	}
}

// A grant remembered for a different package digest does not cover the installed
// one: the worker inspects the package and still returns to the consent dialog.
func TestNativeAlwaysTrustBoundToInstalledDigest(t *testing.T) {
	f := newNativeFixture(t, false)
	s, source, ctx := f.service, f.source, t.Context()
	trust := plugintrust.NewNativeTrust(s.preferences)
	if err := trust.Trust(source.PluginID, strings.Repeat("0", 64)); err != nil {
		t.Fatal(err)
	}
	if err := f.resolve(ctx, NativeCheck); !errors.Is(err, ErrNativeConsent) {
		t.Fatalf("a grant for another package was honoured: %v", err)
	}
	grant, err := s.ResolveNative(ctx, source, NativeAlways)
	if err != nil || grant.Persist == nil || grant.Persist() != nil {
		t.Fatalf("always consent for the installed package: %v", err)
	}
	if err := f.resolve(ctx, NativeCheck); err != nil {
		t.Fatalf("installed digest asked again after re-trust: %v", err)
	}
}

// The declared dependencies are part of what a showing loads, so the package
// must still hold the exact bytes the manifest pins for each of them.
func TestNativeInspectionPinsDeclaredDependencies(t *testing.T) {
	const id, version = "dev.lithe.test.panel", "1.0.0"
	root := t.TempDir()
	library, dependency := []byte("synthetic native image"), []byte("synthetic dependency")
	view := core.PluginNativeView{
		Library: "lib/panel.dylib", SHA256: hashHex(library),
		Dependencies: []core.PluginNativeLibrary{{Library: "lib/helper.dylib", SHA256: hashHex(dependency)}},
	}
	source := NativeSource{
		PluginID: id, Version: version, Surface: "toolWindow:window", Package: root, View: view,
		manifest: []byte(encodeManifest(t, map[string]any{
			"id": id, "version": version,
			"ui": map[string]any{"toolWindows": []any{map[string]any{"id": "window", "nativeView": view}}},
		})),
	}
	write := func(name string, data []byte) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(pluginpkg.ManifestFile, source.manifest)
	write(view.Library, library)
	write(view.Dependencies[0].Library, dependency)

	catalog := nativeCatalog{}
	grant, _, err := catalog.inspect(t.Context(), source, false)
	if err != nil || grant.view.SHA256 != view.SHA256 {
		t.Fatalf("a pinned package was rejected: %v", err)
	}
	// A session grant must retain its own copy of the approved declaration.
	source.View.Dependencies[0].SHA256 = hashHex(library)
	if grant.view.Dependencies[0].SHA256 != hashHex(dependency) {
		t.Fatal("changing the source rewrote a previously approved dependency")
	}
	source.View.Dependencies[0].SHA256 = hashHex(dependency)
	// Bytes that no longer match the pinned dependency digest are refused even
	// though the entry library and the manifest are untouched.
	write(view.Dependencies[0].Library, []byte("replaced dependency"))
	if _, _, err := catalog.inspect(t.Context(), source, false); !errors.Is(err, ErrPackageRead) {
		t.Fatalf("accepted replaced dependency bytes: %v", err)
	}
	write(view.Dependencies[0].Library, dependency)
	// A source that loads more than the manifest declares is not the manifest.
	extra := source
	extra.View.Dependencies = append(slices.Clone(view.Dependencies),
		core.PluginNativeLibrary{Library: "lib/other.dylib", SHA256: hashHex(library)})
	if _, _, err := catalog.inspect(t.Context(), extra, false); !errors.Is(err, ErrPackageRead) {
		t.Fatalf("accepted a dependency the manifest does not declare: %v", err)
	}
	// Neither is one that drops a declared dependency.
	omitted := source
	omitted.View.Dependencies = nil
	if _, _, err := catalog.inspect(t.Context(), omitted, false); !errors.Is(err, ErrPackageRead) {
		t.Fatalf("accepted a view that skips a declared dependency: %v", err)
	}
}
