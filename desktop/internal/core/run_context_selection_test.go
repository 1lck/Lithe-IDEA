package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestSelectRunContextConfigurationFollowsSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("run-configuration/context-selection.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string                     `json:"name"`
			Request  RunContextSelectionRequest `json:"request"`
			Expected *string                    `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("fixture has no cases")
	}
	client := NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			id, matched, err := client.SelectRunContextConfiguration(ctx, tc.Request)
			if err != nil {
				t.Fatalf("SelectRunContextConfiguration() error = %v", err)
			}
			wantMatched := tc.Expected != nil
			wantID := ""
			if wantMatched {
				wantID = *tc.Expected
			}
			if matched != wantMatched || id != wantID {
				t.Fatalf("SelectRunContextConfiguration() = (%q, %v), want (%q, %v)", id, matched, wantID, wantMatched)
			}
		})
	}
}

func TestSelectRunContextConfigurationEdgeCases(t *testing.T) {
	client := NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	strPtr := func(s string) *string { return &s }

	t.Run("nil candidates returns unmatched", func(t *testing.T) {
		id, matched, err := client.SelectRunContextConfiguration(ctx, RunContextSelectionRequest{
			SourcePath: "src/Main.java",
			Symbol:     "example.Main",
			Candidates: nil,
		})
		if err != nil || matched || id != "" {
			t.Fatalf("got (%q, %v, %v), want (\"\", false, nil)", id, matched, err)
		}
	})

	t.Run("missing sourcePath or symbol never matches", func(t *testing.T) {
		id, matched, err := client.SelectRunContextConfiguration(ctx, RunContextSelectionRequest{
			SourcePath: "src/Main.java",
			Symbol:     "example.Main",
			Candidates: []RunContextCandidate{
				{ID: "no-path", Symbol: strPtr("example.Main")},
				{ID: "no-symbol", SourcePath: strPtr("src/Main.java")},
			},
		})
		if err != nil || matched || id != "" {
			t.Fatalf("got (%q, %v, %v), want (\"\", false, nil)", id, matched, err)
		}
	})

	t.Run("preferred disabled candidate falls back to enabled match", func(t *testing.T) {
		id, matched, err := client.SelectRunContextConfiguration(ctx, RunContextSelectionRequest{
			SourcePath:  "src/Main.java",
			Symbol:      "example.Main",
			PreferredID: strPtr("disabled-preferred"),
			Candidates: []RunContextCandidate{
				{ID: "disabled-preferred", SourcePath: strPtr("src/Main.java"), Symbol: strPtr("example.Main"), Disabled: true},
				{ID: "enabled-generated", SourcePath: strPtr("src/Main.java"), Symbol: strPtr("example.Main"), Generated: true},
			},
		})
		if err != nil || !matched || id != "enabled-generated" {
			t.Fatalf("got (%q, %v, %v), want (\"enabled-generated\", true, nil)", id, matched, err)
		}
	})

	t.Run("preferred with mismatched symbol is ignored", func(t *testing.T) {
		id, matched, err := client.SelectRunContextConfiguration(ctx, RunContextSelectionRequest{
			SourcePath:  "src/Main.java",
			Symbol:      "example.Main",
			PreferredID: strPtr("wrong-symbol"),
			Candidates: []RunContextCandidate{
				{ID: "wrong-symbol", SourcePath: strPtr("src/Main.java"), Symbol: strPtr("example.Other")},
				{ID: "match", SourcePath: strPtr("src/Main.java"), Symbol: strPtr("example.Main")},
			},
		})
		if err != nil || !matched || id != "match" {
			t.Fatalf("got (%q, %v, %v), want (\"match\", true, nil)", id, matched, err)
		}
	})

	t.Run("empty selected configurationId returns parse error", func(t *testing.T) {
		_, _, err := client.SelectRunContextConfiguration(ctx, RunContextSelectionRequest{
			SourcePath: "src/Main.java",
			Symbol:     "example.Main",
			Candidates: []RunContextCandidate{
				{ID: "", SourcePath: strPtr("src/Main.java"), Symbol: strPtr("example.Main")},
			},
		})
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeParseFailed {
			t.Fatalf("got error %v, want CodeParseFailed", err)
		}
	})
}
