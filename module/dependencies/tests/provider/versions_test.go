package main

import "testing"

func TestRecommendations(t *testing.T) {
	for _, tc := range []struct{ declared, locked, latest, status, strategy string }{
		{"^1.1.0", "1.2.3", "1.2.3", "current", "none"},
		{"^1.1.0", "1.2.3", "1.10.0", "minor", "lock"},
		{"~1.1.0", "1.1.3", "1.1.4", "patch", "lock"},
		{"~1.1.0", "1.1.3", "1.2.0", "minor", "manifest"},
		{"1.2.0", "", "1.2.1", "patch", "manifest"},
		{"1.2.0", "", "1.1.9", "ahead", "none"},
		{"1.2.0", "", "2.0.0", "major", "review"},
		{"^1.2.0", "", "1.2.0", "withinRange", "none"},
		{"~1.2.0", "", "1.3.0", "changeRange", "review"},
		{"^0.2.0", "0.2.2", "0.2.4", "patch", "lock"},
		{"^0.2.0", "0.2.2", "0.3.0", "minor", "review"},
		{"^0.0.1", "0.0.1", "0.0.2", "patch", "review"},
		{"^1.2.0", "2.0.0", "2.0.0", "review", "review"},
		{"^1.2.0", "1.3.0-rc.1", "1.3.0", "review", "review"},
		{"1.2.3-rc.1", "", "1.2.3", "review", "review"},
		{">=1 <3", "", "2.0.0", "review", "review"},
		{"latest", "", "2.0.0", "review", "review"},
	} {
		d := declaration{Source: "package.json", Version: tc.declared, Locked: tc.locked}
		want := result{Latest: tc.latest, Status: tc.status, Strategy: tc.strategy}
		if tc.strategy == "manifest" || tc.strategy == "lock" {
			want.Suggested = tc.latest
		}
		if got := recommend(d, tc.latest); got != want {
			t.Errorf("%+v: got %+v", tc, got)
		}
	}
	d := declaration{Source: "go.mod", Version: "v1.2.3", Locked: "v1.3.0", Kind: "direct"}
	if got := recommend(d, "v1.3.0"); got != (result{"v1.3.0", "v1.3.0", "minor", "manifest"}) {
		t.Fatal(got)
	}
}
