package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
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
	t.Setenv("LITHE_OFFICIAL_PLUGIN_ROOT", "")
	root := filepath.Join(t.TempDir(), "module")
	manifest := filepath.Join(root, "official-plugins.json")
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
	if !strings.Contains(string(data), `"displayName":"Fixture"`) || !strings.Contains(string(data), `"vendor":"Test"`) {
		t.Fatal("missing verified marketplace metadata")
	}
	if index[0].PublicKey != hex.EncodeToString(public) || index[0].KeyID != "test-v1" || len(index[0].TreeSHA256) != 64 {
		t.Fatalf("missing host pin: %s", data)
	}
	if _, err := pluginpkg.Extract(filepath.Join(out, index[0].Archive), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if len(index[0].Icon) > 0 {
		t.Fatal("an entry that names no icon got one")
	}
	const icon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><path fill="#123456" d="M0 0H8V8H0Z"/></svg>`
	var raster bytes.Buffer
	if err := png.Encode(&raster, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	icons := t.TempDir()
	for name, content := range map[string]string{"icon.svg": icon, "icon.png": raster.String(), "broken.png": raster.String()[:20], "text.svg": `<svg viewBox="0 0 8 8"><text>A</text></svg>`, "large.svg": icon + strings.Repeat(" ", maxIconBytes)} {
		if err := os.WriteFile(filepath.Join(icons, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	withIcon := func(name string) string {
		return strings.Replace(selected, `"target"`, `"icon":"`+name+`","target"`, 1)
	}
	t.Setenv("LITHE_OFFICIAL_PLUGIN_ICON_ROOT", icons)
	for name, want := range map[string]string{"icon.svg": icon, "icon.png": raster.String()} {
		write(withIcon(name))
		staged := filepath.Join(root, "with-"+name)
		if err := stage(ctx, manifest, "darwin-arm64", staged); err != nil {
			t.Fatal(err)
		}
		data, err = os.ReadFile(filepath.Join(staged, "index.json"))
		if err != nil {
			t.Fatal(err)
		}
		var listed []plugininstall.Bundle
		if err := json.Unmarshal(data, &listed); err != nil || len(listed) != 1 || string(listed[0].Icon) != want {
			t.Fatalf("the index changed the listing icon %s: %s, %v", name, data, err)
		}
	}
	for _, name := range []string{"missing.svg", "broken.png", "../icon.svg", "text.svg", "large.svg"} {
		write(withIcon(name))
		if err := stage(ctx, manifest, "darwin-arm64", filepath.Join(t.TempDir(), "bad")); err == nil {
			t.Fatalf("staged unusable icon %s", name)
		}
	}
	const described = `{"description":"Ships","localizedDescriptions":{"zh-Hans":"随包"},"overview":"overview.md","localizedOverviews":{"zh-Hans":"zh.md"},"homepage":"https://example.com/shipping","experimental":true}`
	for name, content := range map[string]string{
		"assets/listing.json": described, "assets/overview.md": "## English", "assets/zh.md": "## 中文",
		"assets/blank.md": " \n", "assets/long.md": strings.Repeat("a", maxListingBytes+1),
		"assets/silent.json": `{"overview":"overview.md"}`, "assets/unknown.json": `{"description":"Ships","rating":5}`,
		"assets/http.json":    strings.Replace(described, "https:", "http:", 1),
		"assets/missing.json": strings.Replace(described, "zh.md", "none.md", 1),
		"assets/empty.json":   strings.Replace(described, "zh.md", "blank.md", 1),
		"assets/large.json":   strings.Replace(described, "zh.md", "long.md", 1),
		"assets/outside.json": strings.Replace(described, "zh.md", "../../zh.md", 1),
	} {
		file := filepath.Join(icons, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	withListing := func(name string) string {
		return strings.Replace(selected, `"target"`, `"listing":"assets/`+name+`.json","target"`, 1)
	}
	write(withListing("listing"))
	staged := filepath.Join(root, "with-listing")
	if err := stage(ctx, manifest, "darwin-arm64", staged); err != nil {
		t.Fatal(err)
	}
	if data, err = os.ReadFile(filepath.Join(staged, "index.json")); err != nil {
		t.Fatal(err)
	}
	var introduced []plugininstall.Bundle
	if err := json.Unmarshal(data, &introduced); err != nil || len(introduced) != 1 || introduced[0].Listing == nil {
		t.Fatalf("the index lost the listing: %s, %v", data, err)
	}
	if listing := introduced[0].Listing; listing.Description != "Ships" || listing.LocalizedDescriptions["zh-Hans"] != "随包" ||
		listing.Overview != "## English" || listing.LocalizedOverviews["zh-Hans"] != "## 中文" || listing.Homepage != "https://example.com/shipping" || !listing.Experimental {
		t.Fatalf("the index changed the listing: %+v", listing)
	}
	for _, name := range []string{"none", "silent", "unknown", "http", "missing", "empty", "large", "outside"} {
		write(withListing(name))
		if err := stage(ctx, manifest, "darwin-arm64", filepath.Join(t.TempDir(), "bad")); err == nil {
			t.Fatalf("staged unusable listing %s", name)
		}
	}
	t.Setenv("LITHE_OFFICIAL_PLUGIN_ICON_ROOT", "")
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
	write(selected)
	inputs := t.TempDir()
	t.Setenv("LITHE_OFFICIAL_PLUGIN_ROOT", inputs)
	if err := stage(ctx, manifest, "darwin-arm64", filepath.Join(root, "missing")); err == nil {
		t.Fatal("fell back to local package despite explicit artifact root")
	}
	if err := os.Rename(filepath.Join(root, "example"), filepath.Join(inputs, "example")); err != nil {
		t.Fatal(err)
	}
	if err := stage(ctx, manifest, "darwin-arm64", filepath.Join(root, "separate")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(inputs, "example", "dist", "package", "lithe-plugin-signature.json")); err != nil {
		t.Fatal(err)
	}
	unsigned := filepath.Join(root, "unsigned")
	if err := stage(ctx, manifest, "darwin-arm64", unsigned); err == nil {
		t.Fatal("accepted unsigned package with trusted key configured")
	}
	if _, err := os.Stat(filepath.Join(unsigned, "index.json")); !os.IsNotExist(err) {
		t.Fatalf("unexpected unsigned index: %v", err)
	}

	// Optional official modules stage their archive and metadata with Optional=true,
	// while conflicting distribution flags are refused.
	t.Setenv("LITHE_OFFICIAL_PLUGIN_ROOT", "")
	if err := os.Rename(filepath.Join(inputs, "example"), filepath.Join(root, "example")); err != nil {
		t.Fatal(err)
	}
	optPublic := contractfixture.SignedPlugin(t, filepath.Join(root, "example", "dist", "package"), "dev.lithe.test.shipping", "1.0.0")
	t.Setenv("LITHE_PLUGIN_PUBLISHER_KEYS", `{"test-v1":"`+hex.EncodeToString(optPublic)+`"}`)
	optionalEntry := strings.Replace(selected, `"defaultBundled":true`, `"defaultBundled":false,"optional":true`, 1)
	write(optionalEntry + `,{"id":"dev.lithe.test.hidden","defaultBundled":false}`)
	optOut := filepath.Join(root, "optional-out")
	if err := stage(ctx, manifest, "darwin-arm64", optOut); err != nil {
		t.Fatalf("stage optional: %v", err)
	}
	optData, err := os.ReadFile(filepath.Join(optOut, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var optIndex []plugininstall.Bundle
	if err := json.Unmarshal(optData, &optIndex); err != nil || len(optIndex) != 1 || !optIndex[0].Optional || optIndex[0].Archive == "" {
		t.Fatalf("optional index = %s, err=%v", optData, err)
	}
	write(strings.Replace(selected, `"defaultBundled":true`, `"defaultBundled":true,"optional":true`, 1))
	if err := stage(ctx, manifest, "darwin-arm64", filepath.Join(t.TempDir(), "conflict")); err == nil {
		t.Fatal("accepted conflicting defaultBundled + optional flags")
	}
}
