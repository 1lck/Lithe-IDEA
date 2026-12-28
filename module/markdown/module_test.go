package main

import (
	"encoding/json"
	"testing"
)

func TestPinnedMarkdownSnapshotUsesLiveDocumentMetadata(t *testing.T) {
	raw := json.RawMessage(`{"document":{"documentID":"one","path":"notes/当前.md","languageID":"markdown","version":9,"isReadOnly":true,"lineEnding":"crlf"},"text":"# live"}`)
	snap, err := decodeSnapshot(raw, "one", "notes/当前.md")
	if err != nil || snap == nil || snap.Version != 9 || !snap.ReadOnly || snap.LineEnding != "crlf" || snap.Text != "# live" {
		t.Fatalf("snapshot = %+v, %v", snap, err)
	}
	for _, tc := range []struct{ id, path string }{{"one", "notes/renamed.md"}, {"reopened", "notes/当前.md"}} {
		if snap, err := decodeSnapshot(raw, tc.id, tc.path); err != nil || snap != nil {
			t.Fatalf("stale document accepted for %+v: %+v, %v", tc, snap, err)
		}
	}
}

func TestHeadingTargetsHostResourceAndOneBasedCaret(t *testing.T) {
	roots := json.RawMessage(`{"folders":[{"rootID":"issued-by-host"}]}`)
	target, err := headingTarget(roots, "nested/file.md", 7)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(target)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"range":{"end":{"column":1,"line":7},"start":{"column":1,"line":7}},"resource":{"path":"nested/file.md","rootID":"issued-by-host"}}`
	if string(raw) != want {
		t.Fatalf("editor/reveal = %s", raw)
	}
	for _, folders := range []string{`{"folders":[]}`, `{"folders":[{"rootID":"a"},{"rootID":"b"}]}`} {
		if got, err := headingTarget(json.RawMessage(folders), "nested/file.md", 1); err != nil || got != nil {
			t.Fatalf("guessed a root for %s: %+v, %v", folders, got, err)
		}
	}
}
