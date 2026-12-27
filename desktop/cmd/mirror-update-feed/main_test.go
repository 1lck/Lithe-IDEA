package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/update"
)

const (
	github = "https://github.com/example/lithe/releases/download/desktop-v0.9.0"
	cnb    = "https://cnb.cool/example/lithe/-/releases/download/desktop-v0.9.0"
	notes  = "https://cnb.cool/example/lithe/-/releases/tag/desktop-v0.9.0"
)

// feedAt is a feed as viva feed writes it, served from base.
func feedAt(t *testing.T, base, notes string) []byte {
	t.Helper()
	digest := strings.Repeat("ab", 32)
	data, err := json.MarshalIndent(update.Feed{
		Schema: update.SchemaVersion, App: "app.lithe.viva", Channel: "stable",
		Latest: update.Release{
			Version: "0.9.0", Date: time.Date(2026, 12, 27, 4, 0, 0, 0, time.UTC), NotesURL: notes,
			Assets: []update.Asset{
				{OS: "darwin", Arch: "arm64", Format: update.FormatZIP, URL: base + "/lithe-0.9.0-darwin-arm64.zip", Size: 9, SHA256: digest,
					Patches: []update.Patch{{FromVersion: "0.8.39", URL: base + "/lithe-0.9.0-darwin-arm64.zip.0.8.39.patch", Size: 3, SHA256: digest}}},
				{OS: "linux", Arch: "amd64", Format: update.FormatTarGz, URL: base + "/lithe-0.9.0-linux-amd64.tar.gz", Size: 8, SHA256: digest},
			},
		},
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMirrorFeedDiffersOnlyInItsAddressesAndIsSigned(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	in, out := filepath.Join(t.TempDir(), "stable.json"), filepath.Join(t.TempDir(), "stable.json")
	if err := os.WriteFile(in, feedAt(t, github, "https://github.com/example/lithe/releases/tag/desktop-v0.9.0"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(in, out, github, cnb, notes, base64.StdEncoding.EncodeToString(private)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if want := feedAt(t, cnb, notes); string(got) != string(want) {
		t.Errorf("mirror feed:\n%s\nwant what viva feed writes for the mirror:\n%s", got, want)
	}
	text, err := os.ReadFile(out + ".sig")
	if err != nil {
		t.Fatal(err)
	}
	signature, err := base64.StdEncoding.DecodeString(string(text))
	if err != nil || !ed25519.Verify(public, got, signature) {
		t.Errorf("the signature %q does not cover the feed (%v)", text, err)
	}
}

func TestMirrorFeedRefusesWhatItCannotMove(t *testing.T) {
	_, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString(private)
	elsewhere := strings.Replace(string(feedAt(t, github, notes)), github+"/lithe-0.9.0-darwin-arm64.zip.0.8.39.patch", "https://example.invalid/p", 1)
	for name, test := range map[string]struct{ feed, to, key string }{
		"a patch served elsewhere": {elsewhere, cnb, key},
		"no archives":              {`{"schema":1}`, cnb, key},
		"a plain HTTP mirror":      {string(feedAt(t, github, notes)), "http://cnb.cool/example", key},
		"no signing key":           {string(feedAt(t, github, notes)), cnb, ""},
	} {
		dir := t.TempDir()
		in, out := filepath.Join(dir, "in.json"), filepath.Join(dir, "out.json")
		if err := os.WriteFile(in, []byte(test.feed), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := run(in, out, github, test.to, notes, test.key); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("%s: wrote a feed", name)
		}
	}
}
