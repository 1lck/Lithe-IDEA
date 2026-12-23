package core

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestKeymapContextMatchesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("keymap/context-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		BundledPlans map[string]KeymapParsedContext `json:"bundledPlans"`
		Cases        []struct {
			Name       string          `json:"name"`
			Expression string          `json:"expression"`
			Context    map[string]bool `json:"context"`
			Matches    *bool           `json:"matches"`
			Error      string          `json:"error"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.BundledPlans) == 0 || len(fixture.Cases) == 0 {
		t.Fatalf("context-v1.json incomplete: bundled=%d cases=%d", len(fixture.BundledPlans), len(fixture.Cases))
	}
	client := NewClient()
	ctx := testContext(t)
	for expr, want := range fixture.BundledPlans {
		t.Run("bundled/"+expr, func(t *testing.T) {
			got, err := client.ParseKeymapContext(ctx, expr)
			if err != nil {
				t.Fatalf("ParseKeymapContext(%q) error = %v", expr, err)
			}
			if got.Error != nil || got.Parsed == nil {
				t.Fatalf("ParseKeymapContext(%q) = %#v, want parsed table", expr, got)
			}
			if !reflect.DeepEqual(*got.Parsed, want) {
				t.Fatalf("ParseKeymapContext(%q) = %#v, want %#v", expr, *got.Parsed, want)
			}
		})
	}
	matchCases, rejectedCases := 0, 0
	for _, tc := range fixture.Cases {
		if tc.Error != "" {
			rejectedCases++
			t.Run("rejected/"+tc.Name, func(t *testing.T) {
				got, err := client.ParseKeymapContext(ctx, tc.Expression)
				if err != nil {
					t.Fatalf("ParseKeymapContext(%q) error = %v", tc.Expression, err)
				}
				if got.Parsed != nil || got.Error == nil {
					t.Fatalf("ParseKeymapContext(%q) = %#v, want diagnostic %q", tc.Expression, got, tc.Error)
				}
				if got.Error.Code != tc.Error {
					t.Fatalf("ParseKeymapContext(%q) diagnostic code = %q, want %q", tc.Expression, got.Error.Code, tc.Error)
				}
			})
			continue
		}
		if tc.Matches == nil {
			t.Fatalf("context-v1.json case %q has neither error nor matches", tc.Name)
		}
		matchCases++
		wantMatch := *tc.Matches
		t.Run("case/"+tc.Name, func(t *testing.T) {
			parsed, err := client.ParseKeymapContext(ctx, tc.Expression)
			if err != nil {
				t.Fatalf("ParseKeymapContext(%q) error = %v", tc.Expression, err)
			}
			if parsed.Error != nil || parsed.Parsed == nil {
				t.Fatalf("ParseKeymapContext(%q) = %#v, want parsed table", tc.Expression, parsed)
			}
			evaluated, err := client.EvaluateKeymapContext(ctx, *parsed.Parsed, tc.Context)
			if err != nil {
				t.Fatalf("EvaluateKeymapContext(%q) error = %v", tc.Expression, err)
			}
			if evaluated != wantMatch {
				t.Fatalf("EvaluateKeymapContext(%q, %v) = %v, want %v", tc.Expression, tc.Context, evaluated, wantMatch)
			}
			matched, ok := parsed.Parsed.Match(func(key string) bool { return tc.Context[key] })
			if !ok || matched != wantMatch {
				t.Fatalf("Match(%q, %v) = (%v, %v), want (%v, true)", tc.Expression, tc.Context, matched, ok, wantMatch)
			}
		})
	}
	if matchCases == 0 || rejectedCases == 0 {
		t.Fatalf("context-v1.json missing case kinds: match=%d rejected=%d", matchCases, rejectedCases)
	}
}

func TestEvaluateKeymapContextRejectsMalformedTablesAndNilContext(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)

	unicodeDiag, err := client.ParseKeymapContext(ctx, "'😀' && @")
	if err != nil {
		t.Fatalf("ParseKeymapContext(unicode) error = %v", err)
	}
	if unicodeDiag.Parsed != nil || unicodeDiag.Error == nil || unicodeDiag.Error.Code != "invalid_character" || unicodeDiag.Error.ByteOffset != 10 {
		t.Fatalf("unicode diagnostic = %#v, want invalid_character at byteOffset 10", unicodeDiag)
	}

	parsed, err := client.ParseKeymapContext(ctx, "editorFocus")
	if err != nil || parsed.Parsed == nil {
		t.Fatalf("ParseKeymapContext(editorFocus) = %#v, %v", parsed, err)
	}
	got, err := client.EvaluateKeymapContext(ctx, *parsed.Parsed, nil)
	if err != nil || got {
		t.Fatalf("EvaluateKeymapContext(nil context) = (%v, %v), want (false, nil)", got, err)
	}

	if matched, ok := (KeymapParsedContext{}).Match(nil); matched || ok {
		t.Fatalf("empty Match = (%v, %v), want (false, false)", matched, ok)
	}

	for _, tc := range []struct {
		expr string
		want bool
	}{
		{"", true},
		{"true", true},
		{"(true)", true},
		{"!false", true},
		{"true || editorFocus", true},
		{"false", false},
		{"editorFocus", false},
	} {
		resp, err := client.ParseKeymapContext(ctx, tc.expr)
		if err != nil || resp.Parsed == nil {
			t.Fatalf("ParseKeymapContext(%q) = %#v, %v", tc.expr, resp, err)
		}
		if got := resp.Parsed.IsConstantTrue(); got != tc.want {
			t.Fatalf("IsConstantTrue(%q) = %v, want %v", tc.expr, got, tc.want)
		}
	}

	thirteenKeys := make([]string, 13)
	for i := range thirteenKeys {
		thirteenKeys[i] = string(rune('a' + i))
	}
	malformed := []struct {
		name  string
		table KeymapParsedContext
	}{
		{"empty_values", KeymapParsedContext{Keys: nil, Values: []bool{}}},
		{"mismatched_values", KeymapParsedContext{Keys: []string{"a"}, Values: []bool{true}}},
		{"unsorted_keys", KeymapParsedContext{Keys: []string{"b", "a"}, Values: []bool{false, false, false, false}}},
		{"duplicate_keys", KeymapParsedContext{Keys: []string{"a", "a"}, Values: []bool{false, false, false, false}}},
		{"invalid_key_char", KeymapParsedContext{Keys: []string{"a-b"}, Values: []bool{false, true}}},
		{"empty_key", KeymapParsedContext{Keys: []string{""}, Values: []bool{false, true}}},
		{"too_many_keys", KeymapParsedContext{Keys: thirteenKeys, Values: make([]bool, 1<<13)}},
	}
	for _, tc := range malformed {
		t.Run(tc.name, func(t *testing.T) {
			if tc.table.Valid() {
				t.Fatalf("Valid() = true for malformed table %s", tc.name)
			}
			_, err := client.EvaluateKeymapContext(ctx, tc.table, nil)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("EvaluateKeymapContext(%s) err = %v, want %s", tc.name, err, CodeInvalidRequest)
			}
		})
	}
}
