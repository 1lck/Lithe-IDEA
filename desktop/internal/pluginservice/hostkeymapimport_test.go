package pluginservice

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

const keymapImportFixturePlugin = "dev.lithe.test.keymap-import"

const keymapImportFixtureManifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.keymap-import",
  "displayName": "Keymap import fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"keymapImportProviders": 0, "backend": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["backend.launch", "keymaps.provide", "keymaps.readSelectedSources"],
  "keymapImportProviders": [
    {
      "id": "fixture",
      "displayName": "Fixture Keymap",
      "recognition": [
        {"kind": "file", "path": "bindings.json"},
        {"kind": "directory", "path": "keymaps"},
        {"kind": "root", "base": "userConfig", "components": ["FixtureEditor", "User", "*"]}
      ],
      "inputs": [
        {"kind": "file", "path": "bindings.json"},
        {"kind": "directory", "path": "keymaps", "extension": "xml"}
      ]
    }
  ],
  "backend": {
    "launch": {"kind": "packaged", "path": "provider.exe"},
    "arguments": ["-test.run=^TestKeymapImportProviderFixtureProcess$"]
  }
}`

type keymapImportFixtureConfig struct {
	SkipNegotiation bool
	ChunkSize       int
	HangOnImport    bool
	ModifyFilePath  string
}

func TestKeymapImportProviderFixtureProcess(t *testing.T) {
	data, err := os.ReadFile("keymap-import-fixture.json")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("only the configured backend process serves the fixture")
	}
	var config keymapImportFixtureConfig
	if err != nil || json.Unmarshal(data, &config) != nil {
		os.Exit(2)
	}
	if config.ChunkSize <= 0 {
		config.ChunkSize = 16
	}
	reader := bufio.NewReader(os.Stdin)
	var writeMu sync.Mutex
	send := func(msg map[string]any) {
		body, err := json.Marshal(msg)
		if err != nil {
			os.Exit(8)
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if _, err := fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			os.Exit(9)
		}
	}
	nextID := 100
	pending := make(map[string]chan json.RawMessage)
	var pendingMu sync.Mutex
	callHost := func(method string, params any) (json.RawMessage, error) {
		id := nextID
		nextID++
		key := strconv.Itoa(id)
		ch := make(chan json.RawMessage, 1)
		pendingMu.Lock()
		pending[key] = ch
		pendingMu.Unlock()
		send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		raw := <-ch
		var reply struct {
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(raw, &reply); err != nil {
			return nil, err
		}
		if len(reply.Error) != 0 && string(reply.Error) != "null" {
			return nil, errors.New(string(reply.Error))
		}
		return reply.Result, nil
	}
	handleImport := func(reqID json.RawMessage, params json.RawMessage) {
		var req struct {
			ProviderID string `json:"providerID"`
			SnapshotID string `json:"snapshotID"`
		}
		if json.Unmarshal(params, &req) != nil || req.ProviderID != "fixture" {
			send(map[string]any{"jsonrpc": "2.0", "id": reqID, "error": map[string]any{"code": -32602, "message": "bad params"}})
			return
		}
		if config.HangOnImport {
			_ = os.WriteFile("import-started", []byte("1"), 0o600)
			return
		}
		listedRaw, err := callHost("lithe/host/keymapImport/listInputs", map[string]any{
			"snapshotID": req.SnapshotID,
			"providerID": req.ProviderID,
		})
		if err != nil {
			send(map[string]any{"jsonrpc": "2.0", "id": reqID, "error": map[string]any{"code": -32000, "message": err.Error()}})
			return
		}
		var listed struct {
			Files []struct {
				ID        string `json:"id"`
				Path      string `json:"path"`
				ByteCount int64  `json:"byteCount"`
			} `json:"files"`
		}
		if err := json.Unmarshal(listedRaw, &listed); err != nil {
			send(map[string]any{"jsonrpc": "2.0", "id": reqID, "error": map[string]any{"code": -32000, "message": err.Error()}})
			return
		}
		if config.ModifyFilePath != "" {
			if err := os.WriteFile(config.ModifyFilePath, []byte(`{"command":"mutated"}`), 0o600); err != nil {
				send(map[string]any{"jsonrpc": "2.0", "id": reqID, "error": map[string]any{"code": -32000, "message": err.Error()}})
				return
			}
		}
		var bindings []map[string]any
		for _, f := range listed.Files {
			var assembled []byte
			for offset := int64(0); offset < f.ByteCount; {
				chunkRaw, err := callHost("lithe/host/keymapImport/readChunk", map[string]any{
					"snapshotID":   req.SnapshotID,
					"providerID":   req.ProviderID,
					"fileID":       f.ID,
					"offset":       offset,
					"maximumBytes": config.ChunkSize,
				})
				if err != nil {
					send(map[string]any{"jsonrpc": "2.0", "id": reqID, "error": map[string]any{"code": -32000, "message": err.Error()}})
					return
				}
				var chunk struct {
					Data string `json:"data"`
				}
				if err := json.Unmarshal(chunkRaw, &chunk); err != nil {
					send(map[string]any{"jsonrpc": "2.0", "id": reqID, "error": map[string]any{"code": -32000, "message": err.Error()}})
					return
				}
				decoded, err := base64.StdEncoding.DecodeString(chunk.Data)
				if err != nil || len(decoded) == 0 {
					send(map[string]any{"jsonrpc": "2.0", "id": reqID, "error": map[string]any{"code": -32000, "message": "bad chunk"}})
					return
				}
				assembled = append(assembled, decoded...)
				offset += int64(len(decoded))
			}
			var doc struct {
				Bindings []map[string]any `json:"bindings"`
			}
			if strings.HasSuffix(f.Path, ".json") && json.Unmarshal(assembled, &doc) == nil {
				bindings = append(bindings, doc.Bindings...)
			}
		}
		if bindings == nil {
			bindings = []map[string]any{}
		}
		send(map[string]any{"jsonrpc": "2.0", "id": reqID, "result": map[string]any{"bindings": bindings}})
	}
	for {
		var raw json.RawMessage
		if err := readToolchainFixtureFrame(reader, &raw); err != nil {
			os.Exit(3)
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &msg); err != nil {
			os.Exit(4)
		}
		if msg.Method == "" && len(msg.ID) > 0 {
			key := strings.Trim(string(msg.ID), `"`)
			pendingMu.Lock()
			ch := pending[key]
			delete(pending, key)
			pendingMu.Unlock()
			if ch != nil {
				ch <- raw
			}
			continue
		}
		if len(msg.ID) == 0 {
			if msg.Method == "exit" {
				os.Exit(0)
			}
			continue
		}
		switch msg.Method {
		case "initialize":
			var params struct {
				Capabilities struct {
					Experimental struct {
						Functions struct {
							Versions []int `json:"versions"`
						} `json:"litheFunctions"`
						Keymap struct {
							Versions  []int    `json:"versions"`
							Providers []string `json:"providers"`
						} `json:"litheKeymapImport"`
					} `json:"experimental"`
				} `json:"capabilities"`
			}
			if json.Unmarshal(msg.Params, &params) != nil ||
				!slices.Contains(params.Capabilities.Experimental.Functions.Versions, 0) ||
				!slices.Contains(params.Capabilities.Experimental.Keymap.Versions, 0) ||
				!slices.Equal(params.Capabilities.Experimental.Keymap.Providers, []string{"fixture"}) {
				os.Exit(5)
			}
			experimental := map[string]any{
				"litheFunctions": map[string]any{"version": 0},
			}
			if !config.SkipNegotiation {
				experimental["litheKeymapImport"] = map[string]any{"version": 0, "providers": []string{"fixture"}}
			}
			send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{
				"capabilities": map[string]any{"experimental": experimental},
			}})
		case "lithe/keymap/import":
			go handleImport(msg.ID, msg.Params)
		case "shutdown":
			send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": nil})
		default:
			send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
		}
	}
}

func installKeymapImportFixture(t *testing.T, cfg keymapImportFixtureConfig) (*Service, string) {
	t.Helper()
	client, preferences, plugins := core.NewClient(), store.At(t.TempDir()), t.TempDir()
	service, err := Open(client, preferences, plugins)
	if err != nil {
		t.Fatal(err)
	}
	service.Contexts.SetObserver(nil)
	t.Cleanup(func() { service.DetachWorkspaces()() })

	installed := filepath.Join(plugins, keymapImportFixturePlugin, "1.0.0")
	state := pluginpkg.VersionStateRoot(plugins, keymapImportFixturePlugin, "1.0.0")
	for _, dir := range []string{installed, state} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, pluginpkg.ManifestFile), []byte(keymapImportFixtureManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(installed, "provider.exe")
	if err := os.Link(binary, program); err != nil {
		image, readErr := os.ReadFile(binary)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err := os.WriteFile(program, image, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	rawCfg, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "keymap-import-fixture.json"), rawCfg, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pluginstate.New(preferences).SetEnabled(keymapImportFixturePlugin, true); err != nil {
		t.Fatal(err)
	}
	return service, state
}

func TestKeymapImportProviderEndToEndAndSnapshotRevocation(t *testing.T) {
	service, _ := installKeymapImportFixture(t, keymapImportFixtureConfig{ChunkSize: 12})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	providers, err := service.KeymapImportProviders(ctx)
	if err != nil {
		t.Fatalf("KeymapImportProviders error = %v", err)
	}
	wantProviders := []KeymapImportProvider{{
		PluginID: keymapImportFixturePlugin, Version: "1.0.0", ProviderID: "fixture", DisplayName: "Fixture Keymap",
	}}
	if !reflect.DeepEqual(providers, wantProviders) {
		t.Fatalf("providers = %+v, want %+v", providers, wantProviders)
	}

	unrecognized := t.TempDir()
	if _, err := service.ImportKeymapFromProvider(ctx, keymapImportFixturePlugin, "fixture", unrecognized, []string{"navigate.gotoLine"}); !errors.Is(err, ErrKeymapImportUnrecognized) {
		t.Fatalf("unrecognized err = %v, want ErrKeymapImportUnrecognized", err)
	}
	if running := service.Host.Running(keymapImportFixturePlugin); running != nil {
		t.Fatal("backend started for an unrecognized folder")
	}

	sourceDir := t.TempDir()
	bindingsPath := filepath.Join(sourceDir, "bindings.json")
	if err := os.WriteFile(bindingsPath, []byte(`{"bindings":[{"commandID":"navigate.gotoLine","keys":[{"key":"g","modifiers":["meta","alt"]}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sourceDir, "keymaps"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "keymaps", "extra.xml"), []byte("<keymap/>"), 0o600); err != nil {
		t.Fatal(err)
	}

	outcome, err := service.ImportKeymapFromProvider(ctx, keymapImportFixturePlugin, "fixture", sourceDir, []string{"navigate.gotoLine"})
	if err != nil {
		t.Fatalf("ImportKeymapFromProvider error = %v", err)
	}
	wantIncoming := core.KeymapImportIncoming{
		Bindings: []core.KeymapImportCommandBindings{{
			CommandID: "navigate.gotoLine",
			Keys:      []core.KeymapImportShortcut{{Key: "g", Modifiers: []string{"alt", "meta"}}},
		}},
	}
	if !reflect.DeepEqual(outcome.Incoming, wantIncoming) {
		t.Fatalf("incoming = %#v, want %#v", outcome.Incoming, wantIncoming)
	}
	if service.keymapSnapshots.hasSession(service.Host.Running(keymapImportFixturePlugin).Session.ID) {
		t.Fatal("snapshot was not revoked after import completed")
	}
	if err := outcome.Revalidate(ctx); err != nil {
		t.Fatalf("unchanged source failed revalidation: %v", err)
	}
	// Editing a declared file or adding a new matching file must fail revalidation.
	if err := os.WriteFile(filepath.Join(sourceDir, "keymaps", "added.xml"), []byte("<keymap/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := outcome.Revalidate(ctx); !errors.Is(err, ErrKeymapImportSourceChanged) {
		t.Fatalf("added file revalidation err = %v, want ErrKeymapImportSourceChanged", err)
	}
	if err := os.Remove(filepath.Join(sourceDir, "keymaps", "added.xml")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bindingsPath, []byte(`{"bindings":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := outcome.Revalidate(ctx); !errors.Is(err, ErrKeymapImportSourceChanged) {
		t.Fatalf("modified file revalidation err = %v, want ErrKeymapImportSourceChanged", err)
	}
}

func TestKeymapImportProviderRejectsTamperedChunkAndUnnegotiatedProvider(t *testing.T) {
	t.Run("disk mutation after capture preserves snapshot bytes and fails revalidation", func(t *testing.T) {
		sourceDir := t.TempDir()
		bindingsPath := filepath.Join(sourceDir, "bindings.json")
		if err := os.WriteFile(bindingsPath, []byte(`{"bindings":[{"commandID":"navigate.gotoLine","keys":[{"key":"g","modifiers":["meta"]}]}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		service, _ := installKeymapImportFixture(t, keymapImportFixtureConfig{ChunkSize: 16, ModifyFilePath: bindingsPath})
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		outcome, err := service.ImportKeymapFromProvider(ctx, keymapImportFixturePlugin, "fixture", sourceDir, []string{"navigate.gotoLine"})
		if err != nil {
			t.Fatalf("expected immutable captured snapshot to succeed, got %v", err)
		}
		wantIncoming := core.KeymapImportIncoming{
			Bindings: []core.KeymapImportCommandBindings{{
				CommandID: "navigate.gotoLine",
				Keys:      []core.KeymapImportShortcut{{Key: "g", Modifiers: []string{"meta"}}},
			}},
		}
		if !reflect.DeepEqual(outcome.Incoming, wantIncoming) {
			t.Fatalf("incoming = %#v, want %#v", outcome.Incoming, wantIncoming)
		}
		if err := outcome.Revalidate(ctx); !errors.Is(err, ErrKeymapImportSourceChanged) {
			t.Fatalf("Revalidate after disk mutation = %v, want ErrKeymapImportSourceChanged", err)
		}
	})

	t.Run("provider not negotiated returns ErrKeymapImportProviderUnavailable", func(t *testing.T) {
		sourceDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(sourceDir, "bindings.json"), []byte(`{"bindings":[]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		service, _ := installKeymapImportFixture(t, keymapImportFixtureConfig{SkipNegotiation: true})
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		if _, err := service.ImportKeymapFromProvider(ctx, keymapImportFixturePlugin, "fixture", sourceDir, []string{"navigate.gotoLine"}); !errors.Is(err, ErrKeymapImportProviderUnavailable) {
			t.Fatalf("err = %v, want ErrKeymapImportProviderUnavailable", err)
		}
	})
}

func TestKeymapImportProviderCancelRevokesSnapshot(t *testing.T) {
	sourceDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(sourceDir, "bindings.json"), []byte(`{"bindings":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	service, state := installKeymapImportFixture(t, keymapImportFixtureConfig{HangOnImport: true})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, err := service.ImportKeymapFromProvider(ctx, keymapImportFixturePlugin, "fixture", sourceDir, []string{"navigate.gotoLine"})
		done <- err
	}()
	deadline := time.Now().Add(15 * time.Second)
	marker := filepath.Join(state, "import-started")
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("import ended before starting: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("fixture process never observed lithe/keymap/import")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("canceled import did not return before deadline")
	}
	if running := service.Host.Running(keymapImportFixturePlugin); running != nil && service.keymapSnapshots.hasSession(running.Session.ID) {
		t.Fatal("snapshot survived cancellation")
	}
}

func TestKeymapImportSnapshotSecurityProbesAndLimits(t *testing.T) {
	ctx := t.Context()
	plan, err := core.NewClient().PlanKeymapImportSources(ctx, json.RawMessage(keymapImportFixtureManifest), "fixture")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("userConfig root probe matches literal and wildcard", func(t *testing.T) {
		configRoot := t.TempDir()
		old := keymapUserConfigDir
		keymapUserConfigDir = func() (string, error) { return configRoot, nil }
		t.Cleanup(func() { keymapUserConfigDir = old })

		profile := filepath.Join(configRoot, "FixtureEditor", "User", "work")
		if err := os.MkdirAll(profile, 0o700); err != nil {
			t.Fatal(err)
		}
		matched, err := matchKeymapRecognition(ctx, profile, plan.Recognition, plan.Limits)
		if err != nil || !matched {
			t.Fatalf("matched=%v err=%v, want true nil", matched, err)
		}
		tooDeep := filepath.Join(profile, "extra")
		if err := os.MkdirAll(tooDeep, 0o700); err != nil {
			t.Fatal(err)
		}
		matched, err = matchKeymapRecognition(ctx, tooDeep, plan.Recognition, plan.Limits)
		if err != nil || matched {
			t.Fatalf("tooDeep matched=%v err=%v, want false nil", matched, err)
		}
	})

	t.Run("symlinks refused at root subdir and input file", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation may require elevated privileges on Windows")
		}
		target := t.TempDir()
		secret := filepath.Join(t.TempDir(), "secret.json")
		if err := os.WriteFile(secret, []byte(`{"bindings":[]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		linkRoot := filepath.Join(t.TempDir(), "link-root")
		if err := os.Symlink(target, linkRoot); err != nil {
			t.Fatal(err)
		}
		if _, err := matchKeymapRecognition(ctx, linkRoot, plan.Recognition, plan.Limits); !errors.Is(err, ErrKeymapImportUnrecognized) {
			t.Fatalf("symlink root err = %v, want ErrKeymapImportUnrecognized", err)
		}

		subRoot := t.TempDir()
		if err := os.Symlink(secret, filepath.Join(subRoot, "bindings.json")); err != nil {
			t.Fatal(err)
		}
		if _, err := matchKeymapRecognition(ctx, subRoot, plan.Recognition, plan.Limits); !errors.Is(err, ErrKeymapImportSourceChanged) {
			t.Fatalf("symlink file probe err = %v, want ErrKeymapImportSourceChanged", err)
		}

		dirRoot := t.TempDir()
		realDir := t.TempDir()
		if err := os.Symlink(realDir, filepath.Join(dirRoot, "keymaps")); err != nil {
			t.Fatal(err)
		}
		if _, err := captureKeymapSnapshot(ctx, dirRoot, plan); !errors.Is(err, ErrKeymapImportSourceChanged) {
			t.Fatalf("symlink subdir err = %v, want ErrKeymapImportSourceChanged", err)
		}

		// Symlink inside intermediate directory to an entry under keymaps must be refused.
		midRoot := t.TempDir()
		if err := os.MkdirAll(filepath.Join(midRoot, "keymaps"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(secret, filepath.Join(midRoot, "keymaps", "evil.xml")); err != nil {
			t.Fatal(err)
		}
		if _, err := captureKeymapSnapshot(ctx, midRoot, plan); !errors.Is(err, ErrKeymapImportSourceChanged) {
			t.Fatalf("symlink matched file in subdir err = %v, want ErrKeymapImportSourceChanged", err)
		}

		// Symlink as intermediate directory for a file probe must be refused by os.OpenRoot.
		interRoot := t.TempDir()
		outside := t.TempDir()
		if err := os.WriteFile(filepath.Join(outside, "f.json"), []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(interRoot, "nested")); err != nil {
			t.Fatal(err)
		}
		interPlan := plan
		interPlan.Recognition = []core.KeymapImportRecognitionProbe{{Kind: "file", Path: "nested/f.json"}}
		if _, err := matchKeymapRecognition(ctx, interRoot, interPlan.Recognition, interPlan.Limits); !errors.Is(err, ErrKeymapImportSourceChanged) {
			t.Fatalf("intermediate symlink dir probe err = %v, want ErrKeymapImportSourceChanged", err)
		}
	})

	t.Run("limits enforce fileBytes totalBytes chunkBytes directoryEntries and directoryMatches", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "bindings.json"), []byte("1234567890"), 0o600); err != nil {
			t.Fatal(err)
		}
		smallFile := plan
		smallFile.Limits.FileBytes = 5
		if _, err := captureKeymapSnapshot(ctx, root, smallFile); !errors.Is(err, ErrKeymapImportSourceChanged) {
			t.Fatalf("fileBytes limit err = %v, want ErrKeymapImportSourceChanged", err)
		}

		smallTotal := plan
		smallTotal.Limits.TotalBytes = 5
		if _, err := captureKeymapSnapshot(ctx, root, smallTotal); !errors.Is(err, ErrKeymapImportSourceChanged) {
			t.Fatalf("totalBytes limit err = %v, want ErrKeymapImportSourceChanged", err)
		}

		dirRoot := t.TempDir()
		kmDir := filepath.Join(dirRoot, "keymaps")
		if err := os.MkdirAll(kmDir, 0o700); err != nil {
			t.Fatal(err)
		}
		for i := range 3 {
			if err := os.WriteFile(filepath.Join(kmDir, fmt.Sprintf("m%d.xml", i)), []byte("<k/>"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		smallEntries := plan
		smallEntries.Limits.DirectoryEntries = 2
		if _, err := captureKeymapSnapshot(ctx, dirRoot, smallEntries); !errors.Is(err, ErrKeymapImportSourceChanged) {
			t.Fatalf("directoryEntries limit err = %v, want ErrKeymapImportSourceChanged", err)
		}
		smallMatches := plan
		smallMatches.Limits.DirectoryMatches = 2
		if _, err := captureKeymapSnapshot(ctx, dirRoot, smallMatches); !errors.Is(err, ErrKeymapImportSourceChanged) {
			t.Fatalf("directoryMatches limit err = %v, want ErrKeymapImportSourceChanged", err)
		}
	})

	t.Run("snapshot store scopes ownership, revokes prior/session/expired, and validates chunk args", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "bindings.json"), []byte(`{"bindings":[]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		files, err := captureKeymapSnapshot(ctx, root, plan)
		if err != nil {
			t.Fatal(err)
		}
		service := openHostService(t)
		now := time.Now()
		service.keymapSnapshots.now = func() time.Time { return now }
		first := &keymapSnapshot{pluginID: "dev.lithe.test.a", sessionID: "s1", providerID: "fixture", root: root, plan: plan, files: files}
		if err := service.keymapSnapshots.register(first); err != nil {
			t.Fatal(err)
		}
		second := &keymapSnapshot{pluginID: "dev.lithe.test.a", sessionID: "s1", providerID: "fixture", root: root, plan: plan, files: files}
		if err := service.keymapSnapshots.register(second); err != nil {
			t.Fatal(err)
		}
		if _, ok := service.keymapSnapshots.lookup(first.id, "dev.lithe.test.a", "s1", "fixture"); ok {
			t.Fatal("new snapshot did not revoke previous snapshot")
		}
		for _, bad := range []struct{ plugin, session, provider string }{
			{"dev.lithe.test.b", "s1", "fixture"},
			{"dev.lithe.test.a", "s2", "fixture"},
			{"dev.lithe.test.a", "s1", "other"},
		} {
			if _, ok := service.keymapSnapshots.lookup(second.id, bad.plugin, bad.session, bad.provider); ok {
				t.Fatalf("lookup succeeded for wrong scope %+v", bad)
			}
		}
		caller := pluginhost.Caller{PluginID: "dev.lithe.test.a", SessionID: "s1"}
		smallChunkPlan := plan
		smallChunkPlan.Limits.ChunkBytes = 4
		second.plan = smallChunkPlan
		for _, badReq := range []struct {
			name string
			body map[string]any
			code string
		}{
			{"oversized chunk", map[string]any{"snapshotID": second.id, "providerID": "fixture", "fileID": files[0].id, "offset": 0, "maximumBytes": 5}, CodeInvalidParams},
			{"out of bounds offset", map[string]any{"snapshotID": second.id, "providerID": "fixture", "fileID": files[0].id, "offset": files[0].byteCount + 1, "maximumBytes": 4}, CodeInvalidParams},
			{"unknown fileID", map[string]any{"snapshotID": second.id, "providerID": "fixture", "fileID": "file-999", "offset": 0, "maximumBytes": 4}, CodeNotFound},
		} {
			raw, _ := json.Marshal(badReq.body)
			if _, refusal := service.HostServices.Respond(pluginhost.WithCaller(ctx, caller), methodKeymapImportReadChunk, raw); refusal == nil || refusal.Code != badReq.code {
				t.Fatalf("%s refusal = %+v, want %s", badReq.name, refusal, badReq.code)
			}
		}
		// Revoked session refuses subsequent listInputs and clears hasSession.
		if !service.keymapSnapshots.hasSession("s1") {
			t.Fatal("expected hasSession true for active snapshot")
		}
		service.keymapSnapshots.revokeSession("s1")
		if service.keymapSnapshots.hasSession("s1") {
			t.Fatal("expected hasSession false after revokeSession")
		}
		listBody, _ := json.Marshal(map[string]any{"snapshotID": second.id, "providerID": "fixture"})
		if _, refusal := service.HostServices.Respond(pluginhost.WithCaller(ctx, caller), methodKeymapImportListInputs, listBody); refusal == nil || refusal.Code != pluginhost.CodePermissionDenied {
			t.Fatalf("listInputs after revokeSession refusal = %+v, want %s", refusal, pluginhost.CodePermissionDenied)
		}
		// Expired snapshot is purged on lookup.
		third := &keymapSnapshot{pluginID: "dev.lithe.test.a", sessionID: "s1", providerID: "fixture", root: root, plan: plan, files: files}
		if err := service.keymapSnapshots.register(third); err != nil {
			t.Fatal(err)
		}
		now = now.Add(keymapSnapshotTTL + time.Second)
		if _, ok := service.keymapSnapshots.lookup(third.id, "dev.lithe.test.a", "s1", "fixture"); ok {
			t.Fatal("expired snapshot remained readable")
		}
		// Canceled context returns CodeCancelled during readChunk.
		fourth := &keymapSnapshot{pluginID: "dev.lithe.test.a", sessionID: "s1", providerID: "fixture", root: root, plan: plan, files: files}
		if err := service.keymapSnapshots.register(fourth); err != nil {
			t.Fatal(err)
		}
		canceledCtx, cancel := context.WithCancel(ctx)
		cancel()
		chunkBody, _ := json.Marshal(map[string]any{"snapshotID": fourth.id, "providerID": "fixture", "fileID": files[0].id, "offset": 0, "maximumBytes": 4})
		if _, refusal := service.HostServices.Respond(pluginhost.WithCaller(canceledCtx, caller), methodKeymapImportReadChunk, chunkBody); refusal == nil || refusal.Code != pluginhost.CodeCancelled {
			t.Fatalf("canceled readChunk refusal = %+v, want %s", refusal, pluginhost.CodeCancelled)
		}
	})

	t.Run("revalidate preserves context cancellation and path errors strip absolute paths", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "bindings.json"), []byte(`{"bindings":[]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		files, err := captureKeymapSnapshot(ctx, root, plan)
		if err != nil {
			t.Fatal(err)
		}
		canceledCtx, cancel := context.WithCancel(ctx)
		cancel()
		if err := revalidateKeymapSnapshot(canceledCtx, root, plan, files); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled revalidate err = %v, want context.Canceled", err)
		}
		expiredCtx, expire := context.WithDeadline(ctx, time.Now().Add(-time.Second))
		defer expire()
		if err := revalidateKeymapSnapshot(expiredCtx, root, plan, files); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("deadline revalidate err = %v, want context.DeadlineExceeded", err)
		}
		pathErr := &os.PathError{Op: "open", Path: "/secret/non-home/bindings.json", Err: os.ErrPermission}
		stripped := stripKeymapPathError("open entry", pathErr)
		if !errors.Is(stripped, os.ErrPermission) || strings.Contains(stripped.Error(), "/secret/non-home") {
			t.Fatalf("stripped err = %q (IsErrPermission=%v)", stripped.Error(), errors.Is(stripped, os.ErrPermission))
		}
		meta := keymapSnapshotMetadata(files)
		if len(meta) != len(files) || meta[0].data != nil || meta[0].digest != files[0].digest || files[0].data == nil {
			t.Fatalf("metadata copy unexpected: meta=%+v origDataLen=%d", meta, len(files[0].data))
		}
	})

	t.Run("KeymapImportProviders returns planning failure without invoking RecordFailed", func(t *testing.T) {
		service, _ := installKeymapImportFixture(t, keymapImportFixtureConfig{})
		recordCalls := 0
		service.RecordFailed = func(context.Context, error) { recordCalls++ }
		service.keymapKernel = failingKeymapImportKernel{err: errors.New("plan rejected")}
		if _, err := service.KeymapImportProviders(ctx); err == nil || !strings.Contains(err.Error(), "plan rejected") {
			t.Fatalf("err = %v, want plan rejected", err)
		}
		if recordCalls != 0 {
			t.Fatalf("RecordFailed called %d times, want 0", recordCalls)
		}
	})
}

type failingKeymapImportKernel struct {
	err error
}

func (f failingKeymapImportKernel) PlanKeymapImportSources(context.Context, json.RawMessage, string) (core.KeymapImportSourcePlan, error) {
	return core.KeymapImportSourcePlan{}, f.err
}

func (f failingKeymapImportKernel) DecodeKeymapImport(context.Context, []string, json.RawMessage) (core.KeymapImportIncoming, error) {
	return core.KeymapImportIncoming{}, f.err
}

func (f failingKeymapImportKernel) RequestPluginKeymapImport(context.Context, core.PluginKeymapImportRequest) (string, error) {
	return "", f.err
}
