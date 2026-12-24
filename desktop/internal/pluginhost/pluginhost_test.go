package pluginhost

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// fakeValidator records what Validate passed to Core and returns a fixed answer.
type fakeValidator struct {
	manifest     json.RawMessage
	err          error
	capabilities map[string][]int
	called       bool
}

func (v *fakeValidator) ValidatePluginManifest(_ context.Context, _ json.RawMessage, capabilities map[string][]int) (json.RawMessage, error) {
	v.called = true
	v.capabilities = capabilities
	return v.manifest, v.err
}

func TestValidatePassesCapabilitiesToCore(t *testing.T) {
	validator := &fakeValidator{manifest: json.RawMessage(`{"id":"example"}`)}
	capabilities := Declared()
	normalised, err := Validate(context.Background(), validator, json.RawMessage(`{"id":"example"}`), capabilities)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if string(normalised) != `{"id":"example"}` {
		t.Fatalf("manifest = %s", normalised)
	}
	if !validator.called {
		t.Fatal("the validator was never called")
	}
	if versions := validator.capabilities["backend"]; len(versions) != 1 || versions[0] != 0 {
		t.Fatalf("capabilities = %v", validator.capabilities)
	}
}

func TestValidateRefusesBrokenValidator(t *testing.T) {
	if _, err := Validate(context.Background(), nil, json.RawMessage(`{}`), Declared()); err == nil {
		t.Fatal("a missing validator was accepted")
	}
	refusal := errors.New("core refused the manifest")
	if _, err := Validate(context.Background(), &fakeValidator{err: refusal}, json.RawMessage(`{}`), Declared()); !errors.Is(err, refusal) {
		t.Fatalf("err = %v", err)
	}
	if _, err := Validate(context.Background(), &fakeValidator{}, json.RawMessage(`{}`), Declared()); err == nil {
		t.Fatal("an empty normalised manifest was accepted")
	}
}

func TestDeclaredServesTheBaselineOfEveryWiredCapability(t *testing.T) {
	declared := Declared()
	want := []string{
		"agents", "backend", "beforeLaunchTasks", "buildModelInputs", "buildProviders", "buildSystems", "commandInstallers", "debugAdapters",
		"keymapImportProviders", "languageServers", "languages", "managedRuntimes", "nativeUI", "outputLinkMatchers", "pluginExtensions", "pluginFunctions",
		"projectGenerators", "runConfigurationTypes", "settings", "sourceSettings", "toolDefinitions", "toolchainProviders", "ui",
		"vcsProviders",
	}
	if len(declared) != len(want) {
		t.Fatalf("declared = %v", declared)
	}
	for _, name := range want {
		wanted := []int{0}
		// The settings window renders the module sidebars, sections and entry
		// lists that version 1 adds.
		if name == "sourceSettings" {
			wanted = []int{0, 1}
		}
		// Version 1 adds test discovery, and version 2 adds registry attach for provider applications.
		if name == "buildSystems" {
			wanted = []int{0, 1, 2}
		}
		// Run on Current File starts the entrypoint runs version 1 adds.
		if name == "buildProviders" {
			wanted = []int{0, 1}
		}
		// The Toolchains page groups tools by the category and audience version 1
		// adds.
		if name == "toolDefinitions" {
			wanted = []int{0, 1}
		}
		// Managed runtime artifacts can use the mirror URLs version 1 adds.
		if name == "managedRuntimes" {
			wanted = []int{0, 1}
		}
		// Plugin management installs the pinned archive downloads version 1 adds.
		if name == "commandInstallers" {
			wanted = []int{0, 1}
		}
		// Safe mode starts the servers that declare the executesProjectCode version 1 adds as false.
		if name == "languageServers" {
			wanted = []int{0, 1}
		}
		// Version 1 moves toolchain provider permissionDenied (-32082) and
		// authorityUnsupported (-32083) off the relayed function error codes (#2260).
		if name == "toolchainProviders" {
			wanted = []int{0, 1}
		}
		if versions := declared[name]; !slices.Equal(versions, wanted) {
			t.Fatalf("%s = %v, want %v", name, versions, wanted)
		}
	}
	// Capabilities nothing here serves stay absent so their plugins are not
	// offered for installation.
	for _, name := range []string{
		"executionProviders", "packageTrust",
	} {
		if _, ok := declared[name]; ok {
			t.Fatalf("%s was declared", name)
		}
	}
}

func TestDeclaredAcceptsBuildModelInputFixtures(t *testing.T) {
	client := core.NewClient()
	ctx := context.Background()
	without := Declared().Clone()
	delete(without, "buildModelInputs")
	for _, name := range []string{
		"build-model-producer.plugin.json",
		"build-model-consumer.plugin.json",
	} {
		manifest, err := os.ReadFile(filepath.Join(contractfixture.Path("fixtures/build-systems"), name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Validate(ctx, client, manifest, Declared()); err != nil {
			t.Fatalf("Declared() rejected %s: %v", name, err)
		}
		_, err = Validate(ctx, client, manifest, without)
		var rejection *core.MarketplaceRejection
		if !errors.As(err, &rejection) || rejection.Code != "plugin.api.unsupported" || rejection.Field != "requires.buildModelInputs" {
			t.Fatalf("without buildModelInputs, %s returned %v, want plugin.api.unsupported on requires.buildModelInputs", name, err)
		}
	}
}

func TestCapabilitiesAreIndependent(t *testing.T) {
	base := Declared().With("fixture", 1)
	extended := base.With("fixture", 2)
	if len(base["fixture"]) != 1 || base["fixture"][0] != 1 {
		t.Fatalf("the original was mutated: %v", base)
	}
	if len(extended["fixture"]) != 2 || extended["fixture"][1] != 2 {
		t.Fatalf("extended = %v", extended)
	}
	cloned := base.Clone()
	cloned["fixture"][0] = 99
	if base["fixture"][0] != 1 {
		t.Fatalf("the clone shares storage: %v", base)
	}
}

// writePackage creates a package directory holding the given files.
func writePackage(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestResolvePackagePath(t *testing.T) {
	root := writePackage(t, map[string]string{
		"plugin.json":     "{}",
		"bin/server":      "binary",
		"lib/nested/a.js": "code",
	})
	resolved, err := ResolvePackagePath(root, "lib/nested/a.js")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if want := filepath.Join(root, "lib", "nested", "a.js"); resolved != want {
		t.Fatalf("resolved = %q, want %q", resolved, want)
	}
}

func TestResolvePackagePathRefusesUnsafeNames(t *testing.T) {
	root := writePackage(t, map[string]string{"plugin.json": "{}"})
	for _, name := range []string{"", "/etc/passwd", "../escape", `lib\a`, "CON"} {
		if _, err := ResolvePackagePath(root, name); !errors.Is(err, ErrPackagePath) {
			t.Fatalf("ResolvePackagePath(%q) = %v", name, err)
		}
	}
	if _, err := ResolvePackagePath("relative", "plugin.json"); !errors.Is(err, ErrPackagePath) {
		t.Fatalf("a relative package directory was accepted: %v", err)
	}
}

func TestResolvePackagePathRefusesMissingFile(t *testing.T) {
	root := writePackage(t, map[string]string{"plugin.json": "{}"})
	if _, err := ResolvePackagePath(root, "bin/absent"); !errors.Is(err, ErrPackagePath) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v", err)
	}
}

func TestResolvePackagePathRefusesDirectory(t *testing.T) {
	root := writePackage(t, map[string]string{"lib/a.js": "code"})
	if _, err := ResolvePackagePath(root, "lib"); !errors.Is(err, ErrPackagePath) {
		t.Fatalf("err = %v", err)
	}
}

func TestResolvePackagePathRefusesPathThroughFile(t *testing.T) {
	root := writePackage(t, map[string]string{"lib": "not a directory"})
	if _, err := ResolvePackagePath(root, "lib/a.js"); !errors.Is(err, ErrPackagePath) {
		t.Fatalf("err = %v", err)
	}
}

func TestResolvePackagePathRefusesSymlinkLeaf(t *testing.T) {
	root := writePackage(t, map[string]string{"plugin.json": "{}"})
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked.txt")); err != nil {
		t.Skipf("this platform cannot create symbolic links: %v", err)
	}
	if _, err := ResolvePackagePath(root, "linked.txt"); !errors.Is(err, ErrPackageSymlink) {
		t.Fatalf("err = %v", err)
	}
}

func TestResolvePackagePathRefusesSymlinkAncestor(t *testing.T) {
	root := writePackage(t, map[string]string{"plugin.json": "{}"})
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "lib")); err != nil {
		t.Skipf("this platform cannot create symbolic links: %v", err)
	}
	// The leaf is a regular file and the path is package-relative, but it would
	// resolve outside the package.
	if _, err := ResolvePackagePath(root, "lib/secret.txt"); !errors.Is(err, ErrPackageSymlink) {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveExecutableRequiresExecuteBit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses native image validation, covered by TestResolveExecutableAcceptsWindowsImageAndRejectsData")
	}
	root := writePackage(t, map[string]string{"bin/server": "binary"})
	if _, err := ResolveExecutable(root, "bin/server"); !errors.Is(err, ErrNotExecutable) {
		t.Fatalf("err = %v", err)
	}
	if err := os.Chmod(filepath.Join(root, "bin", "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := ResolveExecutable(root, "bin/server")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if want := filepath.Join(root, "bin", "server"); resolved != want {
		t.Fatalf("resolved = %q, want %q", resolved, want)
	}
}

func TestResolvePackagePathsKeepsOrder(t *testing.T) {
	root := writePackage(t, map[string]string{"a.txt": "a", "b.txt": "b"})
	resolved, err := ResolvePackagePaths(root, []string{"b.txt", "a.txt"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(resolved) != 2 || resolved[0] != filepath.Join(root, "b.txt") || resolved[1] != filepath.Join(root, "a.txt") {
		t.Fatalf("resolved = %v", resolved)
	}
}

func TestResolvePackagePathsRefusesAnyUnusablePath(t *testing.T) {
	root := writePackage(t, map[string]string{"a.txt": "a"})
	if _, err := ResolvePackagePaths(root, []string{"a.txt", "absent.txt"}); !errors.Is(err, ErrPackagePath) {
		t.Fatalf("err = %v", err)
	}
}
