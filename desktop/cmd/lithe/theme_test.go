package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestThemeCLIHeadlessRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	prefs := store.At(t.TempDir())
	client := core.NewClient()
	run := func(args ...string) core.ThemeEdit {
		t.Helper()
		launch, err := client.PlanCLILaunch(ctx, append([]string{"--cli", "theme"}, args...))
		if err != nil || launch.Theme == nil || launch.Action != "theme" || launch.Detach {
			t.Fatalf("%v -> %+v, %v", args, launch, err)
		}
		result, err := planThemeFiles(ctx, client, prefs, *launch.Theme, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := writeThemeResult(&buf, *launch.Theme, result); err != nil {
			t.Fatal(err)
		}
		if launch.Theme.JSON && !json.Valid(buf.Bytes()) {
			t.Fatalf("%s emitted invalid JSON: %q", args[0], buf.String())
		}
		return result
	}
	if result := run("create", "sun", "--light"); !result.OK {
		t.Fatal(result.Diagnostics)
	}
	if result := run("generate", "sea", "#6258EF", "--dark"); !result.OK {
		t.Fatal(result.Diagnostics)
	}
	path := filepath.Join(prefs.Dir(), "themes", "sea.json")
	validated := run("validate", path, "--json")
	if !validated.OK || validated.Theme.Colors["ui.primary"] != "#6258EF" {
		t.Fatalf("validation: %+v", validated)
	}
	if err := os.WriteFile(filepath.Join(prefs.Dir(), "themes", "wrong.json"), []byte(`{"version":1,"type":"dark","id":"other","name":"Other"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if wrong := run("validate", filepath.Join(prefs.Dir(), "themes", "wrong.json"), "--json"); wrong.OK || wrong.Diagnostics[0].Code != "invalid_id" {
		t.Fatal("local file stem was not checked")
	}
	if !run("update", "sea", path).OK {
		t.Fatal("round trip update")
	}
	if result := run("show", "custom:sea", "--resolved", "--json"); !result.OK || !result.Theme.Dark {
		t.Fatal("resolved output")
	}
	if result := run("export", "custom:sea"); !result.OK || !json.Valid(result.Document) {
		t.Fatal("export")
	}
	if result := run("list", "--json"); !result.OK || len(result.Choices) < 8 {
		t.Fatal("catalog")
	}
	if result := run("current", "--json"); result.Theme == nil || result.Theme.ID != "default-light" {
		t.Fatal("current theme")
	}
	candidate := filepath.Join(prefs.Dir(), "source.icls")
	if err := os.WriteFile(candidate, []byte(`<scheme><attributes><option name="DEFAULT_STRING"><value><option name="FOREGROUND" value="ABCDEF"/></value></option></attributes></scheme>`), 0600); err != nil {
		t.Fatal(err)
	}
	if result := run("import", candidate, "imported", "--dark"); !result.OK || result.Theme.Colors["syntax.string"] != "#ABCDEF" {
		t.Fatal(result.Diagnostics)
	}
	if result := run("delete", "custom:sea"); !result.OK {
		t.Fatal(result.Diagnostics)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("theme not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(prefs.Dir(), "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("headless file commands altered settings: %v", err)
	}
	if err := os.WriteFile(candidate, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if result := run("validate", candidate, "--json"); result.OK || !strings.Contains(result.Diagnostics[0].Code, "json") {
		t.Fatal("missing diagnostic")
	}
}

func TestThemeSetWithoutOwnerDoesNotWritePreferences(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	prefs := store.At(t.TempDir())
	_, err := executeTheme(ctx, core.NewClient(), prefs, core.ThemeCommand{Operation: "set", ID: "mist", Slot: "light"})
	if err == nil {
		t.Fatal("an unclaimed instance reported success")
	}
	entries, err := os.ReadDir(prefs.Dir())
	if err != nil || len(entries) != 0 {
		t.Fatalf("unexpected data: %v %v", entries, err)
	}
}
