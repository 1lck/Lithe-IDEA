package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
)

func TestBundlePluginsStage(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	root := t.TempDir()
	manifest := filepath.Join(root, "official-distribution", "official-plugins.json")
	pkg := filepath.Join(root, "example", "dist", "package")
	for _, dir := range []string{filepath.Dir(manifest), pkg} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	public := contractfixture.SignedPlugin(t, pkg, "dev.lithe.test.shipping", "1.0.0")
	const selected = `{"id":"dev.lithe.test.shipping","version":"1.0.0","defaultBundled":true,"target":"darwin-arm64","localArchive":"example/dist/package"}`
	write := func(entries string) {
		t.Helper()
		if err := os.WriteFile(manifest, []byte(`{"schemaVersion":1,"plugins":[`+entries+`]}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(selected + `,{"id":"dev.lithe.test.optional","defaultBundled":false},{"id":"dev.lithe.test.other","target":"windows-amd64","defaultBundled":true}`)
	for _, keys := range []string{"", `{"test-v1":"` + strings.Repeat("00", 32) + `"}`} {
		t.Setenv("LITHE_PLUGIN_PUBLISHER_KEYS", keys)
		if err := stage(ctx, manifest, "darwin-arm64", filepath.Join(t.TempDir(), "bad")); err == nil {
			t.Fatal("accepted untrusted signer")
		}
	}
	t.Setenv("LITHE_PLUGIN_PUBLISHER_KEYS", `{"test-v1":"`+hex.EncodeToString(public)+`"}`)
	out := filepath.Join(root, "output")
	if err := stage(ctx, manifest, "darwin-arm64", out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index []plugininstall.Bundle
	if err := json.Unmarshal(data, &index); err != nil || len(index) != 1 || index[0].ID != "dev.lithe.test.shipping" || index[0].Version != "1.0.0" || len(index[0].SHA256) != 64 || strings.Contains(string(data), "example/") {
		t.Fatalf("unexpected distribution index %s, %v", data, err)
	}
	if index[0].PublicKey != hex.EncodeToString(public) || index[0].KeyID != "test-v1" || len(index[0].TreeSHA256) != 64 {
		t.Fatalf("missing host pin: %s", data)
	}
	if _, err := pluginpkg.Extract(filepath.Join(out, index[0].Archive), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	write(strings.Replace(selected, "example/dist/package", "output/0.zip", 1))
	if err := stage(ctx, manifest, "darwin-arm64", filepath.Join(root, "from-zip")); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		selected + "," + selected,
		strings.Replace(selected, "shipping", "mismatch", 1),
		strings.Replace(selected, "1.0.0", "2.0.0", 1),
		strings.Replace(selected, "example/", "../", 1),
		strings.Replace(selected, "example/", "missing/", 1),
		strings.Replace(selected, "target", "unknown", 1),
	} {
		write(invalid)
		if err := stage(ctx, manifest, "darwin-arm64", filepath.Join(t.TempDir(), "bad")); err == nil {
			t.Fatalf("staged invalid entry: %s", invalid)
		}
	}
}
