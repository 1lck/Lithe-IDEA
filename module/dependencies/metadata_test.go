package main

import (
	"strings"
	"testing"
)

func TestMetadata(t *testing.T) {
	const url = "https://example.org/releases/v2"
	latest := candidate{"v2", "latest", url}
	minor := candidate{"v1.2.4", "sameMinor", url}
	compat := compatibility{"v1.2.4", "Go 1.24.0", url}
	notice := advisory{"v2", "公开公告", url}
	fix := change{"v2", "fix", "Corrected parsing", url}
	v := result{Latest: "v2", Status: "major", Strategy: "review", Candidates: []candidate{latest, minor}, Compatibility: &compat, Advisories: []advisory{notice, notice}, Changes: []change{fix, fix}}
	for _, kind := range []string{"feature", "breaking", "security"} {
		v.Changes = append(v.Changes, change{"v1.2.4", kind, "Example excerpt", url})
	}
	got := decodeUpdate(encoded(v))
	if len(got.Candidates) != 2 || got.Candidates[0] != latest || got.Candidates[1] != minor || got.Compatibility == nil || *got.Compatibility != compat || len(got.Advisories) != 1 || got.Advisories[0] != notice || len(got.Changes) != 4 || got.Changes[0] != fix || got.Suggested != "" || got.Release != nil {
		t.Fatalf("metadata: %+v", got)
	}
	v.Candidates = []candidate{latest, latest, minor}
	got = decodeUpdate(encoded(v))
	if len(got.Candidates) != 1 || got.Compatibility != nil || len(got.Changes) != 1 {
		t.Fatalf("unanchored metadata: %+v", got)
	}
}

func TestMetadataIsolation(t *testing.T) {
	const base = `{"latest":"2","status":"current","strategy":"none","release":{"version":"2","summary":"Original","url":"https://example.org"},`
	const good = `{"version":"2","kind":"fix","summary":"Good","url":"https://example.org"}`
	for _, bad := range []string{`null`, `true`, `[]`, `"text"`, strings.Replace(good, `"2"`, `2`, 1), strings.Replace(good, `"fix"`, `false`, 1), strings.Replace(good, `"Good"`, `{}`, 1), strings.Replace(good, `"https://example.org"`, `null`, 1), strings.Replace(good, "fix", "suggested", 1), strings.Replace(good, "2", "3", 1), strings.Replace(good, "https:", "http:", 1), strings.Replace(good, "Good", `A\u2028B`, 1), strings.Replace(good, "Good", `A\u202eB`, 1), strings.Replace(good, "Good", `<b>Text</b>`, 1), strings.Replace(good, "Good", strings.Repeat("x", 4097), 1)} {
		got := decodeUpdate([]byte(base + `"changes":[` + bad + `,` + good + `]}`))
		if got.Release == nil || got.Latest != "2" || len(got.Changes) != 1 || got.Changes[0].Summary != "Good" {
			t.Fatalf("bad item: %.120s, got %+v", bad, got)
		}
	}
	for _, bad := range []string{
		`"candidates":{},"compatibility":[],"changes":true,"advisories":42`,
		`"candidates":[{"version":"3","kind":"latest","url":"https://example.org"},{"version":" 1","kind":"sameMinor","url":"https://example.org"}]`,
		`"candidates":[{"version":"2","kind":"recommended","url":"https://example.org"},{"version":"1","kind":"sameMinor","url":"https://user@example.org"}]`,
		`"compatibility":{"version":"2","minimumRuntime":1,"url":"https://example.org"}`,
		`"compatibility":{"version":"2","minimumRuntime":"Go 1.24.0","url":"https://localhost"}`,
		`"advisories":[{"version":"2","title":" ","url":"https://example.org"},{"version":"2","title":false,"url":"https://example.org"},{"version":"2","title":"Notice","url":"https://example.org/?q"}]`,
	} {
		got := decodeUpdate([]byte(base + bad + `}`))
		if got.Release == nil || got.Status != "current" || len(got.Candidates)+len(got.Advisories)+len(got.Changes) != 0 || got.Compatibility != nil {
			t.Fatal(got)
		}
	}
}

func TestMetadataBudget(t *testing.T) {
	const url = "https://example.org"
	v := result{Latest: "2", Status: "current", Strategy: "none", Release: &release{Version: "2", Summary: "Original", URL: url}}
	for i := 0; i < 12; i++ {
		v.Changes = append(v.Changes, change{"2", "security", strings.Repeat("&", 600) + string(rune('a'+i)), url})
		v.Advisories = append(v.Advisories, advisory{"2", string(rune('a' + i)), url})
	}
	got := decodeUpdate(encoded(v))
	if len(encoded(got)) > maxUpdate || len(got.Advisories) != maxAdvisories || len(got.Changes) == 0 || len(got.Changes) >= maxChanges || got.Release == nil || got.Release.Summary != "Original" {
		t.Fatal("escaped size budget or priority violated")
	}
	if decodeUpdate(append(encoded(v), strings.Repeat(" ", maxIPC)...)).Status != "failed" {
		t.Fatal("oversized IPC accepted")
	}
}
