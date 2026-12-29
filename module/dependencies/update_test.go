package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestOptionalRelease(t *testing.T) {
	base := result{Latest: "3", Suggested: "2", Status: "minor", Strategy: "manifest", Advice: "请检查兼容性"}
	n := release{Version: "2", URL: "https://example.org/releases/v2.0+1", Summary: "解决兼容性问题"}
	check := func(notes any, want bool) {
		t.Helper()
		var wire map[string]any
		json.Unmarshal(encoded(base), &wire)
		wire["release"] = notes
		v := decodeUpdate(encoded(wire))
		out := encoded(v)
		if (v.Release != nil) != want || strings.Contains(string(out), `"release":`) != want || len(out) > maxUpdate {
			t.Fatalf("release: %s", out)
		}
		v.Release = nil
		if !reflect.DeepEqual(v, base) {
			t.Fatalf("lost update: %v", v)
		}
	}
	check(n, true)
	n.Version, n.Summary, n.Recommendation = "3", "", "建议升级"
	check(n, true)
	for _, bad := range []string{
		"", "javascript:alert(1)", "http://example.org", "//example.org", "https://user@example.org", "https://a:b@example.org",
		"https://example.org?", "https://example.org/#", "https://example.org?q=1", "https://example.org/#test", "https://example.org/%0d",
		"https://example.org/../a", "https://example.org/\n", "https://example.org\\@evil.com", "https://example.org/\u202e",
		"https://localhost", "https://a.localhost", "https://server.local", "https://internal", "https://192.168.1.1", "https://[::1]",
		"https://127.1", "https://2130706433", "https://0x7f.0.0.1", "https://xn--example.com", "https://ｅxample.org", "https://bad..com",
	} {
		badNote := n
		badNote.URL = bad
		check(badNote, false)
	}
	for _, bad := range []any{nil, "text", true, []string{"wrong"}, release{URL: n.URL, Summary: "ok"}, release{URL: n.URL, Version: " 3", Summary: "ok"}, release{URL: n.URL, Version: "3", Title: "title", Summary: " \u200b "}} {
		check(bad, false)
	}
	n.Summary = strings.Repeat("<", 4096)
	check(n, false)
	n.Summary = "bad\x00text"
	check(n, false)
}

func TestUpdateValidation(t *testing.T) {
	for _, v := range []result{
		outcome("unavailable"), outcome("denied"), outcome("unknown"), outcome("notFound"), outcome("offline"), outcome("stale"), outcome("unsupported"),
		{Latest: "1", Status: "current", Strategy: "none"}, {Latest: "2", Status: "changeRange", Strategy: "review"},
		{Latest: "2", Status: "major", Strategy: "parent"}, {Latest: "2", Suggested: "2", Status: "patch", Strategy: "lock"},
	} {
		if got := decodeUpdate(encoded(v)); !reflect.DeepEqual(got, v) {
			t.Fatal(got, v)
		}
	}
	for _, bad := range []result{
		outcome("bogus"), {Status: "major", Strategy: "execute", Latest: "x"}, {Status: "patch", Strategy: "manifest", Latest: "1"},
		{Status: "current", Strategy: "none", Latest: "1\x00"}, {Status: "offline", Strategy: "none", Advice: strings.Repeat("<", 4096)},
	} {
		if got := decodeUpdate(encoded(bad)); !reflect.DeepEqual(got, outcome("failed")) {
			t.Fatal(got)
		}
	}
}
