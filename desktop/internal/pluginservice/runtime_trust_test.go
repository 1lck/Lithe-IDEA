package pluginservice

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

const runtimeFixtureTool = "dev.lithe.test.managed-environment:worker"

func runtimeFixtureCommand() string {
	if runtime.GOOS == "windows" {
		return "managed-fixture-tool.exe"
	}
	return "managed-fixture-tool"
}

var (
	runtimeProbeGoPath  string
	runtimeProbeInitEnv []string
	runtimeProbeOnce    sync.Once
	runtimeProbeBytes   []byte
	runtimeProbeErr     error
)

func init() {
	runtimeProbeGoPath, _ = exec.LookPath("go")
	runtimeProbeInitEnv = os.Environ()
}

const runtimeProbeHelperSource = `package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "--version" && os.Args[1] != "--version-readonly") {
		os.Exit(1)
	}
	if os.Args[1] == "--version" {
		executable, err := os.Executable()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(executable), "probe-ran"), []byte("ran"), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	fmt.Println("ManagedFixture 1.0")
}
`

// runtimeFixtureBinary builds a small standalone native helper matching TestMain's probe protocol.
// Copying the ~200 MB cgo test binary into every fixture archive caused Windows CI probes to exceed
// probeTimeout under disk/AV pressure. When go is unavailable (e.g. a standalone precompiled test
// binary), fall back to os.Executable(), which TestMain handles identically.
func runtimeFixtureBinary(t testing.TB) []byte {
	t.Helper()
	runtimeProbeOnce.Do(func() {
		// An installed copy has a fresh home. Reuse its native image instead of
		// compiling the Go standard library inside the workflow's deadline.
		if runtimeProbeGoPath == "" || installedpackagetest.InCopy() {
			executable, err := os.Executable()
			if err != nil {
				runtimeProbeErr = err
				return
			}
			runtimeProbeBytes, runtimeProbeErr = os.ReadFile(executable)
			return
		}
		dir, err := os.MkdirTemp("", "lithe-runtime-probe-*")
		if err != nil {
			runtimeProbeErr = err
			return
		}
		defer func() {
			_ = os.RemoveAll(dir)
		}()
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module lithe.test/runtimeprobe\n\ngo 1.21\n"), 0o600); err != nil {
			runtimeProbeErr = err
			return
		}
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(runtimeProbeHelperSource), 0o600); err != nil {
			runtimeProbeErr = err
			return
		}
		output := filepath.Join(dir, runtimeFixtureCommand())
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, runtimeProbeGoPath, "build", "-ldflags=-s -w", "-o", output, ".")
		cmd.Dir = dir
		cmd.WaitDelay = 5 * time.Second
		env := make([]string, 0, len(runtimeProbeInitEnv)+6)
		for _, entry := range runtimeProbeInitEnv {
			key, _, ok := strings.Cut(entry, "=")
			if !ok {
				continue
			}
			switch strings.ToUpper(key) {
			case "CGO_ENABLED", "GOFLAGS", "GOWORK", "GO111MODULE", "GOOS", "GOARCH", "CGO_CFLAGS", "CGO_LDFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_FFLAGS":
				continue
			}
			env = append(env, entry)
		}
		cmd.Env = append(env, "CGO_ENABLED=0", "GOFLAGS=", "GOWORK=off", "GO111MODULE=on", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
		if out, err := cmd.CombinedOutput(); err != nil {
			runtimeProbeErr = fmt.Errorf("build runtime probe helper: %w\n%s", err, out)
			return
		}
		runtimeProbeBytes, runtimeProbeErr = os.ReadFile(output)
	})
	if runtimeProbeErr != nil {
		t.Fatal(runtimeProbeErr)
	}
	return runtimeProbeBytes
}

// The fallback TestMain probe handles the test binary itself when go is not on PATH.
func TestMain(m *testing.M) {
	runServerScriptFixture()
	executable, err := os.Executable()
	if err == nil && filepath.Base(executable) == runtimeFixtureCommand() && len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "--version-readonly") {
		if os.Args[1] == "--version" {
			if err := os.WriteFile(filepath.Join(filepath.Dir(executable), "probe-ran"), []byte("ran"), 0o600); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
		fmt.Println("ManagedFixture 1.0")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runtimeToolFixture(t *testing.T) (json.RawMessage, string) {
	t.Helper()
	manifest, _, packageRoot := runtimeFixture(t)
	var value map[string]any
	if err := json.Unmarshal(manifest, &value); err != nil {
		t.Fatal(err)
	}
	value["requires"].(map[string]any)["toolDefinitions"] = 0
	value["requiresTools"] = []string{runtimeFixtureTool}
	value["toolDefinitions"] = []any{map[string]any{
		"id": runtimeFixtureTool, "displayName": "Managed fixture tool",
		"executableLayouts": []any{map[string]any{"path": "bin/" + runtimeFixtureCommand()}},
		"executables": []any{
			map[string]any{"id": "global", "kind": "setting", "settingID": "executable", "layer": "global"},
			map[string]any{"id": "shell", "kind": "command", "command": runtimeFixtureCommand()},
			map[string]any{"id": "installed", "kind": "toolchain", "scope": "installed"},
		},
		"version":  map[string]any{"arguments": []string{"--version"}, "pattern": `ManagedFixture (\d+(?:\.\d+)*)`},
		"commands": []string{runtimeFixtureCommand()},
		"exports":  []any{}, "pathPrepend": []string{},
		"launch": []string{"${executable}", "${arguments}"},
	}}
	managed := value["managedRuntimes"].(map[string]any)
	dependencies := managed["dependencies"].([]any)[:1]
	dependency := dependencies[0].(map[string]any)
	dependency["tool"] = runtimeFixtureTool
	dependency["artifacts"].([]any)[0].(map[string]any)["executable"] = "bin/" + runtimeFixtureCommand()
	managed["dependencies"] = dependencies
	manifest, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packageRoot, "plugin.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	return manifest, packageRoot
}

func runtimeToolHome(t *testing.T, home, packageRoot string) string {
	t.Helper()
	executable := filepath.Join(home, "bin", runtimeFixtureCommand())
	if err := os.MkdirAll(filepath.Dir(executable), 0o700); err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(filepath.Join(packageRoot, "bin", "resolver"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, image, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "payload"), []byte("usable"), 0o600); err != nil {
		t.Fatal(err)
	}
	return executable
}

func runtimeTrustService(t *testing.T, external string) (*Service, *runtimeResolverKernel, *store.Store) {
	t.Helper()
	kernel := &runtimeResolverKernel{Client: core.NewClient(), queues: make(map[string]chan core.BackendEvent), external: map[string]string{"alpha": external}}
	preferences := store.At(t.TempDir())
	service, err := Open(kernel, preferences, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Contexts.CloseAll)
	return service, kernel, preferences
}

func TestManagedRuntimeToolsDoNotProbeOpenWorkspaces(t *testing.T) {
	for _, source := range []string{"path", "global-symlink"} {
		for _, owner := range []string{"current", "other-workbench"} {
			t.Run(source+"/"+owner, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				manifest, packageRoot := runtimeToolFixture(t)
				project := t.TempDir()
				home := filepath.Join(project, "local-tool")
				executable := runtimeToolHome(t, home, packageRoot)
				service, kernel, preferences := runtimeTrustService(t, "")
				contexts := service.Contexts
				if owner == "other-workbench" {
					other, err := OpenAnother(kernel, preferences, service.Root)
					if err != nil {
						t.Fatal(err)
					}
					contexts = other.Contexts
					t.Cleanup(contexts.CloseAll)
				}
				contexts.Open(project)
				t.Setenv("PATH", t.TempDir())
				if source == "path" {
					t.Setenv("PATH", filepath.Dir(executable))
				} else {
					alias := filepath.Join(t.TempDir(), "registered-tool")
					if err := os.Symlink(home, alias); err != nil {
						if runtime.GOOS == "windows" {
							t.Skipf("symlinks unavailable: %v", err)
						}
						t.Fatal(err)
					}
					change, err := kernel.EditToolchainCatalog(ctx, nil, toolchain.PlatformName(runtime.GOOS), []core.ToolchainCatalogEdit{{Tool: runtimeFixtureTool, Homes: []string{alias}, DefaultHome: &alias}})
					if err != nil || change.Document == nil {
						t.Fatalf("catalog fixture: %+v, %v", change, err)
					}
					catalog := filepath.Join(preferences.Dir(), "toolchains", "global.json")
					if err := os.MkdirAll(filepath.Dir(catalog), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(catalog, []byte(*change.Document), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				plan, err := kernel.PlanManagedRuntimes(ctx, manifest, core.ManagedRuntimePlatform{OS: toolchain.PlatformName(runtime.GOOS), Arch: core.PluginArchitecture()})
				if err != nil {
					t.Fatal(err)
				}
				tools, err := service.runtimeTools(ctx, manifest, plan, service.Contexts.workspaceRoots())
				if _, probeErr := os.Stat(filepath.Join(filepath.Dir(executable), "probe-ran")); !errors.Is(probeErr, os.ErrNotExist) {
					t.Errorf("workspace tool ran a version probe: %v", probeErr)
				}
				if tools[runtimeFixtureTool].Executable != "" {
					t.Errorf("workspace executable escaped into runtime facts: %+v", tools)
				}
				if source == "global-symlink" {
					var unavailable *toolchain.UnavailableError
					if !errors.As(err, &unavailable) || !unavailable.Terminal {
						t.Errorf("explicit workspace selection must fail without fallback: %v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestManagedRuntimeHookCannotReturnOpenWorkspaceTool(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	manifest, packageRoot := runtimeToolFixture(t)
	project := t.TempDir()
	home := filepath.Join(project, "hook-tool")
	executable := runtimeToolHome(t, home, packageRoot)
	service, kernel, preferences := runtimeTrustService(t, home)
	other, err := OpenAnother(kernel, preferences, service.Root)
	if err != nil {
		t.Fatal(err)
	}
	other.Contexts.Open(project)
	t.Cleanup(other.Contexts.CloseAll)
	t.Setenv("PATH", t.TempDir())
	environment, err := service.EnsureRuntimes(ctx, manifest, packageRoot, "dev.lithe.test.managed-environment", "1.0.0", true, nil)
	var unavailable *toolchain.UnavailableError
	if !errors.As(err, &unavailable) || !unavailable.Terminal {
		t.Errorf("hook returned a project executable without terminal rejection: environment=%+v error=%v", environment, err)
	}
	if _, probeErr := os.Stat(filepath.Join(filepath.Dir(executable), "probe-ran")); !errors.Is(probeErr, os.ErrNotExist) {
		t.Errorf("hook's workspace executable ran before rejection: %v", probeErr)
	}
}

func TestManagedRuntimeBoundToolValidationIsReadOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	manifest, packageRoot := runtimeToolFixture(t)
	home := t.TempDir()
	executable := runtimeToolHome(t, home, packageRoot)
	service, _, preferences := runtimeTrustService(t, home)
	project := t.TempDir()
	service.Contexts.Open(project)
	t.Setenv("PATH", t.TempDir())
	projectPins := filepath.Join(project, ".lithe", "toolchains.json")
	catalog := filepath.Join(preferences.Dir(), "toolchains", "global.json")
	sources := map[string][]byte{
		projectPins: []byte(`{"version":1,"toolchains":{"dev.lithe.test.project:compiler":{"home":"project-choice"}}}`),
		catalog:     []byte(`{"version":1,"tools":{}}`),
	}
	for path, body := range sources {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	environment, err := service.EnsureRuntimes(ctx, manifest, packageRoot, "dev.lithe.test.managed-environment", "1.0.0", true, nil)
	want, canonicalErr := filepath.EvalSymlinks(executable)
	if err != nil || canonicalErr != nil || filepath.Clean(environment.Tools[runtimeFixtureTool].Path) != filepath.Clean(want) {
		t.Fatalf("external runtime = %+v, error=%v, canonical=%v", environment, err, canonicalErr)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(executable), "probe-ran")); err != nil {
		t.Fatalf("external bound tool was never version-checked: %v", err)
	}
	for path, before := range sources {
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("runtime validation changed toolchain choices at %s: %v", path, err)
		}
	}
}

func TestManagedRuntimeBoundExecutableMustMatchToolSelection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	manifest, packageRoot := runtimeToolFixture(t)
	home := t.TempDir()
	executable := runtimeToolHome(t, home, packageRoot)
	other := filepath.Join(home, "bin", "other-tool")
	image, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, image, 0o755); err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(manifest, &value); err != nil {
		t.Fatal(err)
	}
	dependency := value["managedRuntimes"].(map[string]any)["dependencies"].([]any)[0].(map[string]any)
	dependency["artifacts"].([]any)[0].(map[string]any)["executable"] = "bin/other-tool"
	manifest, err = json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	service, _, _ := runtimeTrustService(t, home)
	t.Setenv("PATH", t.TempDir())
	_, err = service.EnsureRuntimes(ctx, manifest, packageRoot, "dev.lithe.test.managed-environment", "1.0.0", true, nil)
	if !errors.Is(err, ErrRuntimeIncomplete) {
		t.Fatalf("bound executable differed from the Core-selected file: %v", err)
	}
}

func TestManagedRuntimeBoundToolDoesNotRetainWorkspaceSymlink(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	manifest, packageRoot := runtimeToolFixture(t)
	project, home := t.TempDir(), t.TempDir()
	executable := runtimeToolHome(t, home, packageRoot)
	alias := filepath.Join(t.TempDir(), "workspace")
	if err := os.Symlink(project, alias); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
	link := filepath.Join(alias, "tool")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	service, _, _ := runtimeTrustService(t, link)
	service.Contexts.Open(alias)
	t.Setenv("PATH", t.TempDir())
	environment, err := service.EnsureRuntimes(ctx, manifest, packageRoot, "dev.lithe.test.managed-environment", "1.0.0", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(executable)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(environment.Tools[runtimeFixtureTool].Path) != filepath.Clean(want) || filepath.Clean(environment.Facts[runtimeFixtureTool].Executable) != filepath.Clean(want) {
		t.Errorf("bound runtime retained a mutable workspace alias: %+v", environment)
	}
	wantHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(environment.Runtimes["alpha"].Home) != filepath.Clean(wantHome) || filepath.Clean(environment.Facts[runtimeFixtureTool].Home) != filepath.Clean(wantHome) {
		t.Errorf("runtime launch facts retained a mutable workspace home: %+v", environment)
	}
	otherHome := t.TempDir()
	runtimeToolHome(t, otherHome, packageRoot)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(otherHome, link); err != nil {
		t.Fatal(err)
	}
	approved, err := os.Stat(want)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := os.Stat(environment.Tools[runtimeFixtureTool].Path)
	if err != nil || !os.SameFile(approved, bound) {
		t.Fatalf("changing a workspace symlink redirected the approved tool: %v", err)
	}
	fromHome, err := os.Stat(filepath.Join(environment.Runtimes["alpha"].Home, "bin", runtimeFixtureCommand()))
	if err != nil || !os.SameFile(approved, fromHome) {
		t.Fatalf("changing a workspace symlink redirected the approved runtime home: %v", err)
	}
}

func runtimeProbeArchive(t *testing.T, packageRoot string) []byte {
	t.Helper()
	resolverBytes, err := os.ReadFile(filepath.Join(packageRoot, "bin", "resolver"))
	if err != nil {
		t.Fatal(err)
	}
	var archiveBuf bytes.Buffer
	zw := zip.NewWriter(&archiveBuf)
	// Stored rather than deflated so extraction stays fast on every runner, including under -race
	// and when falling back to the full test binary.
	header := &zip.FileHeader{Name: "bin/" + runtimeFixtureCommand(), Method: zip.Store}
	header.SetMode(0o755)
	fw, err := zw.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(resolverBytes); err != nil {
		t.Fatal(err)
	}
	pw, err := zw.Create("payload")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pw.Write([]byte("usable")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return archiveBuf.Bytes()
}

func TestToolDownloadOfflineRetryAndReuse(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	raw, root := runtimeToolFixture(t)
	archive := runtimeProbeArchive(t, root)
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	value["toolDefinitions"].([]any)[0].(map[string]any)["version"].(map[string]any)["arguments"] = []string{"--version-readonly"}
	managed := value["managedRuntimes"].(map[string]any)
	server := managed["dependencies"].([]any)[0].(map[string]any)
	delete(server, "tool")
	delete(server["artifacts"].([]any)[0].(map[string]any), "executable")
	artifact := map[string]any{"os": toolchain.PlatformName(runtime.GOOS), "arch": core.PluginArchitecture(), "archive": "zip", "url": "https://runtimes.example.test/optional.zip", "sha256": fmt.Sprintf("%x", sha256.Sum256(archive)), "executable": "bin/" + runtimeFixtureCommand()}
	managed["toolDownloads"] = []any{map[string]any{"id": "optional", "version": "1.0", "tool": runtimeFixtureTool, "artifacts": []any{artifact}}}
	manifest, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	service, kernel, _ := runtimeTrustService(t, "")
	if _, err := kernel.PlanManagedRuntimes(ctx, manifest, ArchivePlatform()); err != nil {
		t.Fatal(err)
	}
	calls := 0
	service.RuntimeDownloader = marketplace.NewArchiveDownloader(&http.Client{Transport: runtimeTransport(func(request *http.Request) (*http.Response, error) {
		calls++
		if calls != 2 || request.URL.Path != "/optional.zip" {
			return nil, errors.New("offline")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(archive)), ContentLength: int64(len(archive)), Request: request}, nil
	})})
	inspect := func() toolchain.Download {
		t.Helper()
		offers := make(map[string][]toolchain.Download)
		homes, _, _ := service.ManagedToolchainFacts(ctx, []json.RawMessage{manifest}, managedIdentities(t, manifest), offers)
		if len(homes) != 0 || len(offers[runtimeFixtureTool]) != 1 {
			t.Fatalf("unexpected automatic homes or offers: %v, %v", homes, offers)
		}
		return offers[runtimeFixtureTool][0]
	}
	choice := inspect()
	choice.URL = "https://example.invalid/unreviewed.zip"
	changed := bytes.Replace(manifest, []byte("optional.zip"), []byte("changed.zip"), 1)
	if err := service.installToolDownload(ctx, changed, choice, nil); err == nil || calls != 0 {
		t.Fatalf("stale review: calls=%d err=%v", calls, err)
	}
	if err := service.installToolDownload(ctx, manifest, choice, nil); err == nil || inspect().InstalledHome != "" {
		t.Fatalf("offline preparation: %v", err)
	}
	if err := service.installToolDownload(ctx, manifest, choice, nil); err != nil {
		t.Fatal(err)
	}
	ready := inspect()
	if ready.InstalledHome == "" {
		t.Fatal("missing manual candidate")
	}
	if err := service.installToolDownload(ctx, manifest, ready, nil); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || inspect().InstalledHome != ready.InstalledHome || kernel.starts.Load() != 0 {
		t.Fatalf("cache reuse: calls=%d starts=%d", calls, kernel.starts.Load())
	}
}

func TestManagedToolchainFactsFeedToolchainResolutionWithoutStartingBackend(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	manifest, packageRoot := runtimeToolFixture(t)
	archiveBytes := runtimeProbeArchive(t, packageRoot)
	digest := sha256.Sum256(archiveBytes)

	var betaBuf bytes.Buffer
	bzw := zip.NewWriter(&betaBuf)
	bpw, err := bzw.Create("payload")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bpw.Write([]byte("usable")); err != nil {
		t.Fatal(err)
	}
	if err := bzw.Close(); err != nil {
		t.Fatal(err)
	}
	betaArchiveBytes := betaBuf.Bytes()
	betaDigest := sha256.Sum256(betaArchiveBytes)

	var value map[string]any
	if err := json.Unmarshal(manifest, &value); err != nil {
		t.Fatal(err)
	}
	managed := value["managedRuntimes"].(map[string]any)
	depsList := managed["dependencies"].([]any)
	artifact := depsList[0].(map[string]any)["artifacts"].([]any)[0].(map[string]any)
	artifact["sha256"] = hex.EncodeToString(digest[:])
	artifact["executable"] = "bin/" + runtimeFixtureCommand()
	betaDep := map[string]any{
		"id":      "beta",
		"version": "1.0",
		"artifacts": []any{map[string]any{
			"os":      toolchain.PlatformName(runtime.GOOS),
			"arch":    core.PluginArchitecture(),
			"url":     "https://runtimes.example.test/beta.zip",
			"sha256":  hex.EncodeToString(betaDigest[:]),
			"archive": "zip",
		}},
	}
	managed["dependencies"] = append(depsList, betaDep)
	value["toolDefinitions"].([]any)[0].(map[string]any)["version"].(map[string]any)["arguments"] = []string{"--version-readonly"}
	manifest, err = json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}

	service, kernel, preferences := runtimeTrustService(t, "")
	service.RuntimeDownloader = marketplace.NewArchiveDownloader(&http.Client{Transport: runtimeTransport(func(request *http.Request) (*http.Response, error) {
		body := archiveBytes
		if request.URL.Path == "/beta.zip" {
			body = betaArchiveBytes
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Request: request}, nil
	})})
	t.Setenv("PATH", t.TempDir())

	// Before preparation: unbound dependency beta is already surfaced read-only as notFound,
	// without starting any backend process.
	beforeStarts := kernel.starts.Load()
	beforeHomes, beforeDeclarers, beforeDeps := service.ManagedToolchainFacts(ctx, []json.RawMessage{manifest}, managedIdentities(t, manifest), nil)
	if kernel.starts.Load() != beforeStarts {
		t.Fatalf("ManagedToolchainFacts started backend before preparation (%d -> %d)", beforeStarts, kernel.starts.Load())
	}
	if len(beforeHomes) != 0 || beforeDeclarers[runtimeFixtureTool] != "dev.lithe.test.managed-environment" {
		t.Fatalf("before facts homes=%+v declarers=%+v", beforeHomes, beforeDeclarers)
	}
	if len(beforeDeps) != 1 || beforeDeps[0].ID != "beta" || beforeDeps[0].Ready || beforeDeps[0].Home != "" {
		t.Fatalf("beforeDeps=%+v, want 1 unready beta dependency", beforeDeps)
	}
	beforeSnapshot, err := toolchain.Load(ctx, kernel, "", ".", []json.RawMessage{manifest}, toolchain.Options{
		Global:              true,
		GlobalRoot:          preferences.Dir(),
		Platform:            toolchain.PlatformName(runtime.GOOS),
		ManagedHomes:        beforeHomes,
		ManagedTools:        beforeDeclarers,
		ManagedDependencies: beforeDeps,
	})
	if err != nil {
		t.Fatalf("toolchain.Load before prepare: %v", err)
	}
	if len(beforeSnapshot.Tools) != 2 || !beforeSnapshot.Tools[1].ManagedOnly || beforeSnapshot.Tools[1].Reason != "notFound" || beforeSnapshot.Tools[1].Audience != "plugin" {
		t.Fatalf("beforeSnapshot.Tools=%+v, want unready ManagedOnly entry for beta", beforeSnapshot.Tools)
	}

	environment, err := service.EnsureRuntimes(ctx, manifest, packageRoot, "dev.lithe.test.managed-environment", "1.0.0", true, nil)
	if err != nil {
		t.Fatalf("EnsureRuntimes: %v", err)
	}

	starts := kernel.starts.Load()
	homes, declarers, deps := service.ManagedToolchainFacts(ctx, []json.RawMessage{manifest}, managedIdentities(t, manifest), nil)
	if kernel.starts.Load() != starts {
		t.Fatalf("ManagedToolchainFacts started backend unexpectedly (%d -> %d)", starts, kernel.starts.Load())
	}
	if declarers[runtimeFixtureTool] != "dev.lithe.test.managed-environment" {
		t.Fatalf("declarers=%+v, want dev.lithe.test.managed-environment", declarers)
	}
	if len(homes[runtimeFixtureTool]) != 1 {
		t.Fatalf("homes=%+v, want 1 prepared home", homes)
	}
	if len(deps) != 1 || !deps[0].Ready || deps[0].Version != "1.0" || filepath.Clean(deps[0].Home) != filepath.Clean(environment.Runtimes["beta"].Home) {
		t.Fatalf("deps=%+v, want ready beta home %q", deps, environment.Runtimes["beta"].Home)
	}

	snapshot, err := toolchain.Load(ctx, kernel, "", ".", []json.RawMessage{manifest}, toolchain.Options{
		Global:              true,
		GlobalRoot:          preferences.Dir(),
		Platform:            toolchain.PlatformName(runtime.GOOS),
		ManagedHomes:        homes,
		ManagedTools:        declarers,
		ManagedDependencies: deps,
	})
	if err != nil {
		t.Fatalf("toolchain.Load: %v", err)
	}
	if len(snapshot.Tools) != 2 {
		t.Fatalf("snapshot.Tools=%+v, want 2 tools", snapshot.Tools)
	}
	tool := snapshot.Tools[0]
	if !tool.ManagedRuntime || len(tool.ManagedRuntimeHomes) == 0 {
		t.Fatalf("expected tool.ManagedRuntime=true and ManagedRuntimeHomes non-empty, got %+v", tool)
	}
	if tool.Effective == nil || tool.Reason != "" || tool.Effective.Home == nil {
		t.Fatalf("expected managed tool to resolve without errors, got reason=%q effective=%+v", tool.Reason, tool.Effective)
	}
	if filepath.Clean(*tool.Effective.Home) != filepath.Clean(environment.Runtimes["alpha"].Home) {
		t.Fatalf("resolved home=%q, want %q", *tool.Effective.Home, environment.Runtimes["alpha"].Home)
	}
	depTool := snapshot.Tools[1]
	if !depTool.ManagedOnly || !depTool.ManagedRuntime || depTool.DisplayName != "beta" || depTool.Audience != "plugin" || depTool.Category != "runtime" {
		t.Fatalf("unexpected ManagedOnly tool: %+v", depTool)
	}
	if depTool.Effective == nil || depTool.Reason != "" || depTool.Effective.Version != "1.0" || depTool.Effective.Provider != "host:managed" || depTool.Effective.Home == nil {
		t.Fatalf("expected ManagedOnly dependency to resolve cleanly, got %+v", depTool)
	}
	wantBetaHome, err := filepath.EvalSymlinks(environment.Runtimes["beta"].Home)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(*depTool.Effective.Home) != filepath.Clean(wantBetaHome) {
		t.Fatalf("beta home=%q, want %q", *depTool.Effective.Home, wantBetaHome)
	}
}

// A destination inside an open project is refused before the archive is downloaded: Core never
// selects an installation that is workspace code, so the download could only fail its version
// check once the archive was extracted (Devin review on #3089). A link into the project must not
// get past the refusal either, and the same download into a folder outside it still installs.
func TestToolDownloadRefusesDestinationInsideOpenProject(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	raw, root := runtimeToolFixture(t)
	archive := runtimeProbeArchive(t, root)
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	value["toolDefinitions"].([]any)[0].(map[string]any)["version"].(map[string]any)["arguments"] = []string{"--version-readonly"}
	managed := value["managedRuntimes"].(map[string]any)
	server := managed["dependencies"].([]any)[0].(map[string]any)
	delete(server, "tool")
	delete(server["artifacts"].([]any)[0].(map[string]any), "executable")
	artifact := map[string]any{"os": toolchain.PlatformName(runtime.GOOS), "arch": core.PluginArchitecture(), "archive": "zip", "url": "https://runtimes.example.test/optional.zip", "sha256": fmt.Sprintf("%x", sha256.Sum256(archive)), "executable": "bin/" + runtimeFixtureCommand()}
	managed["toolDownloads"] = []any{map[string]any{"id": "optional", "version": "1.0", "tool": runtimeFixtureTool, "artifacts": []any{artifact}}}
	manifest, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	service, kernel, _ := runtimeTrustService(t, "")
	calls := 0
	service.RuntimeDownloader = marketplace.NewArchiveDownloader(&http.Client{Transport: runtimeTransport(func(request *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(archive)), ContentLength: int64(len(archive)), Request: request}, nil
	})})
	offers := make(map[string][]toolchain.Download)
	if homes, _, _ := service.ManagedToolchainFacts(ctx, []json.RawMessage{manifest}, managedIdentities(t, manifest), offers); len(homes) != 0 || len(offers[runtimeFixtureTool]) != 1 {
		t.Fatalf("unexpected automatic homes or offers: %v, %v", homes, offers)
	}
	choice := offers[runtimeFixtureTool][0]
	project := t.TempDir()
	service.Contexts.Open(project)
	alias := filepath.Join(t.TempDir(), "project-alias")
	if err := os.Symlink(project, alias); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
	for _, target := range []string{filepath.Join(project, ".jdk"), filepath.Join(alias, ".jdk")} {
		refused := choice
		refused.Target = target
		if err := service.installToolDownload(ctx, manifest, refused, nil); !errors.Is(err, ErrTargetInWorkspace) {
			t.Fatalf("download into the open project at %s = %v, want ErrTargetInWorkspace", target, err)
		}
	}
	if calls != 0 {
		t.Fatalf("a refused destination downloaded the archive %d times", calls)
	}
	if entries, err := os.ReadDir(project); err != nil || len(entries) != 0 {
		t.Fatalf("a refused destination wrote into the project: %v, %v", entries, err)
	}
	// A folder outside every open project is still installed, and only there.
	chosen := filepath.Join(t.TempDir(), "jdk")
	installed := choice
	installed.Target = chosen
	if err := service.installToolDownload(ctx, manifest, installed, nil); err != nil {
		t.Fatalf("download outside the project = %v", err)
	}
	if calls != 1 || kernel.starts.Load() != 0 {
		t.Fatalf("download outside the project: calls=%d starts=%d", calls, kernel.starts.Load())
	}
	if _, err := os.Stat(filepath.Join(chosen, "bin", runtimeFixtureCommand())); err != nil {
		t.Fatalf("published installation: %v", err)
	}
}

func managedIdentities(t *testing.T, manifest json.RawMessage) []core.ToolchainIdentity {
	t.Helper()
	registry, err := core.NewClient().ToolchainRegistryOf(t.Context(), []json.RawMessage{manifest})
	if err != nil {
		t.Fatal(err)
	}
	return registry.Identities
}

func TestRuntimeProbeArchiveIsLightweight(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, root := runtimeToolFixture(t)
	archive := runtimeProbeArchive(t, root)
	const maxArchiveBytes = 16 << 20
	if runtimeProbeGoPath != "" && len(archive) >= maxArchiveBytes {
		t.Fatalf("runtimeProbeArchive size = %d bytes (%.1f MiB), want < %d bytes (%.1f MiB)",
			len(archive), float64(len(archive))/(1<<20), maxArchiveBytes, float64(maxArchiveBytes)/(1<<20))
	}
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(binDir, runtimeFixtureCommand())
	found := false
	for _, file := range reader.File {
		if file.Name != "bin/"+runtimeFixtureCommand() {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exePath, data, 0o755); err != nil {
			t.Fatal(err)
		}
		found = true
		break
	}
	if !found {
		t.Fatalf("archive missing bin/%s", runtimeFixtureCommand())
	}
	out, err := exec.CommandContext(ctx, exePath, "--version-readonly").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ManagedFixture 1.0" {
		t.Fatalf("--version-readonly: out=%q err=%v", out, err)
	}
	marker := filepath.Join(binDir, "probe-ran")
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("--version-readonly created probe-ran marker: %v", err)
	}
	out, err = exec.CommandContext(ctx, exePath, "--version").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ManagedFixture 1.0" {
		t.Fatalf("--version: out=%q err=%v", out, err)
	}
	if body, err := os.ReadFile(marker); err != nil || string(body) != "ran" {
		t.Fatalf("--version probe-ran marker = %q, err=%v", body, err)
	}
	if err := exec.CommandContext(ctx, exePath, "--unexpected").Run(); err == nil {
		t.Fatal("unexpected argument exited 0")
	}
}
