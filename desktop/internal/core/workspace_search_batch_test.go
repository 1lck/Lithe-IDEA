package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestSearchTextBatchMatchesContractFixture(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.CoreFixture("search/text-snapshot-v1.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fixture struct {
		Cases []struct {
			Name     string                 `json:"name"`
			Command  string                 `json:"command"`
			Payload  SearchTextBatchRequest `json:"payload"`
			Expected struct {
				Files []SearchTextBatchFile `json:"files"`
			} `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	client := NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	matchedCases := 0
	for _, tc := range fixture.Cases {
		if tc.Command != "workspace.searchTextBatch" {
			continue
		}
		matchedCases++
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.SearchTextBatch(ctx, tc.Payload)
			if err != nil {
				t.Fatalf("SearchTextBatch() error: %v", err)
			}
			want := nonNil(tc.Expected.Files)
			for i := range want {
				want[i].Matches = nonNil(want[i].Matches)
				for j := range want[i].Matches {
					want[i].Matches[j].Ranges = nonNil(want[i].Matches[j].Ranges)
					want[i].Matches[j].ContextBefore = nonNil(want[i].Matches[j].ContextBefore)
					want[i].Matches[j].ContextAfter = nonNil(want[i].Matches[j].ContextAfter)
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("SearchTextBatch() = %+v, want %+v", got, want)
			}
		})
	}
	if matchedCases == 0 {
		t.Fatal("fixture contained no workspace.searchTextBatch cases")
	}
}

func TestSearchTextBatchHandlesBoundariesAndRemoteContexts(t *testing.T) {
	client := NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	t.Run("nil files and blank query return empty non-nil slice", func(t *testing.T) {
		got, err := client.SearchTextBatch(ctx, SearchTextBatchRequest{Query: "needle", Files: nil})
		if err != nil {
			t.Fatalf("nil files error: %v", err)
		}
		if got == nil || len(got) != 0 {
			t.Fatalf("nil files = %#v, want empty non-nil slice", got)
		}
		got, err = client.SearchTextBatch(ctx, SearchTextBatchRequest{
			Query: "   ",
			Files: []SearchTextSnapshot{{Path: "a.txt", Text: "needle"}},
		})
		if err != nil {
			t.Fatalf("blank query error: %v", err)
		}
		if got == nil || len(got) != 0 {
			t.Fatalf("blank query = %#v, want empty non-nil slice", got)
		}
	})

	t.Run("case sensitivity whole words emoji UTF-16 CRLF and NUL skip", func(t *testing.T) {
		got, err := client.SearchTextBatch(ctx, SearchTextBatchRequest{
			Query:         "Alpha",
			CaseSensitive: true,
			WholeWords:    true,
			Files: []SearchTextSnapshot{
				{Path: "skip-nul.txt", Text: "Alpha\x00Alpha"},
				{Path: "match.txt", Text: "alpha\n😀 $Alpha Alpha\n"},
			},
		})
		if err != nil {
			t.Fatalf("SearchTextBatch() error: %v", err)
		}
		if len(got) != 1 || got[0].Path != "match.txt" || len(got[0].Matches) != 1 {
			t.Fatalf("got = %+v, want single match in match.txt", got)
		}
		match := got[0].Matches[0]
		if match.Line != 2 {
			t.Fatalf("match.Line = %d, want 2", match.Line)
		}
		wantRanges := []SearchNameRange{{Start: 10, Length: 5}}
		if !reflect.DeepEqual(match.Ranges, wantRanges) {
			t.Fatalf("match.Ranges = %+v, want %+v", match.Ranges, wantRanges)
		}

		crlf, err := client.SearchTextBatch(ctx, SearchTextBatchRequest{
			Query:             "token$",
			RegularExpression: true,
			Files:             []SearchTextSnapshot{{Path: "win.txt", Text: "first token\r\nsecond\r\n"}},
		})
		if err != nil {
			t.Fatalf("CRLF regex error: %v", err)
		}
		if len(crlf) != 1 || len(crlf[0].Matches) != 1 || crlf[0].Matches[0].Line != 1 {
			t.Fatalf("CRLF regex = %+v, want line 1 match", crlf)
		}
	})

	t.Run("context lines clamp to 20", func(t *testing.T) {
		lines := make([]string, 50)
		for i := range lines {
			lines[i] = "line"
		}
		lines[25] = "target"
		got, err := client.SearchTextBatch(ctx, SearchTextBatchRequest{
			Query:        "target",
			ContextLines: 99,
			Files:        []SearchTextSnapshot{{Path: "many.txt", Text: strings.Join(lines, "\n")}},
		})
		if err != nil {
			t.Fatalf("SearchTextBatch() error: %v", err)
		}
		if len(got) != 1 || len(got[0].Matches) != 1 {
			t.Fatalf("got = %+v, want 1 match", got)
		}
		if len(got[0].Matches[0].ContextBefore) != SearchTextBatchMaxContextLines || len(got[0].Matches[0].ContextAfter) != SearchTextBatchMaxContextLines {
			t.Fatalf("context lens = %d/%d, want %d/%d",
				len(got[0].Matches[0].ContextBefore), len(got[0].Matches[0].ContextAfter),
				SearchTextBatchMaxContextLines, SearchTextBatchMaxContextLines)
		}
	})

	t.Run("invalid regex and limits fail cleanly", func(t *testing.T) {
		if _, err := client.SearchTextBatch(ctx, SearchTextBatchRequest{
			Query:             "[unterminated",
			RegularExpression: true,
			Files:             []SearchTextSnapshot{{Path: "a.txt", Text: "abc"}},
		}); err == nil {
			t.Fatal("invalid regex succeeded, want error")
		}

		tooMany := make([]SearchTextSnapshot, SearchTextBatchMaxFiles+1)
		for i := range tooMany {
			tooMany[i] = SearchTextSnapshot{Path: "f.txt"}
		}
		_, err := client.SearchTextBatch(ctx, SearchTextBatchRequest{Query: "x", Files: tooMany})
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("too many files err = %v, want CodeInvalidRequest", err)
		}

		oversized := strings.Repeat("a", SearchTextBatchMaxFileBytes+1)
		_, err = client.SearchTextBatch(ctx, SearchTextBatchRequest{
			Query: "x",
			Files: []SearchTextSnapshot{{Path: "big.txt", Text: oversized}},
		})
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("oversized file err = %v, want CodeInvalidRequest", err)
		}

		chunk := strings.Repeat("a", SearchTextBatchMaxFileBytes)
		tooLargeTotal := make([]SearchTextSnapshot, 9)
		for i := range tooLargeTotal {
			tooLargeTotal[i] = SearchTextSnapshot{Path: "c.txt", Text: chunk}
		}
		_, err = client.SearchTextBatch(ctx, SearchTextBatchRequest{Query: "x", Files: tooLargeTotal})
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("oversized total err = %v, want CodeInvalidRequest", err)
		}
	})

	t.Run("runs locally under connected and disconnected remote workspace contexts", func(t *testing.T) {
		binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
		for _, attach := range []bool{false, true} {
			if attach {
				binding.Attach("session-42")
			}
			remoteCtx := WithRemoteWorkspace(ctx, binding)
			got, err := client.SearchTextBatch(remoteCtx, SearchTextBatchRequest{
				Query: "needle",
				Files: []SearchTextSnapshot{{Path: "src/main.go", Text: "var needle = 1"}},
			})
			if err != nil {
				t.Fatalf("remote attach=%v error: %v", attach, err)
			}
			if len(got) != 1 || got[0].Path != "src/main.go" || len(got[0].Matches) != 1 {
				t.Fatalf("remote attach=%v got = %+v, want match", attach, got)
			}
		}
	})
}
