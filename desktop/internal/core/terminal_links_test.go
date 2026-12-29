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

func TestParseTerminalLinkTargetsFollowsSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("terminal/link-target-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string                    `json:"name"`
			Request  TerminalLinkTargetRequest `json:"request"`
			Expected []*TerminalLinkTarget     `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("the fixture has no cases")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := NewClient()
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.ParseTerminalLinkTargets(ctx, tc.Request)
			if err != nil {
				t.Fatalf("ParseTerminalLinkTargets() error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.Expected) {
				gotJSON, _ := json.Marshal(got)
				wantJSON, _ := json.Marshal(tc.Expected)
				t.Fatalf("targets = %s, want %s", gotJSON, wantJSON)
			}
		})
	}
}

func TestParseTerminalLinkTargetsBoundaries(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := NewClient()

	t.Run("nil and empty texts", func(t *testing.T) {
		for _, texts := range [][]string{nil, {}} {
			got, err := client.ParseTerminalLinkTargets(ctx, TerminalLinkTargetRequest{Texts: texts})
			if err != nil {
				t.Fatalf("texts=%#v error: %v", texts, err)
			}
			if len(got) != 0 {
				t.Fatalf("texts=%#v got %d targets, want 0", texts, len(got))
			}
		}
	})

	t.Run("too many texts rejected", func(t *testing.T) {
		texts := make([]string, 257)
		for i := range texts {
			texts[i] = "a.txt"
		}
		_, err := client.ParseTerminalLinkTargets(ctx, TerminalLinkTargetRequest{
			Texts:         texts,
			BaseDirectory: "/work",
		})
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("err = %v, want CodeInvalidRequest", err)
		}
	})

	t.Run("oversized single text yields nil", func(t *testing.T) {
		got, err := client.ParseTerminalLinkTargets(ctx, TerminalLinkTargetRequest{
			Texts:         []string{strings.Repeat("a", 4097)},
			BaseDirectory: "/work",
		})
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		if len(got) != 1 || got[0] != nil {
			t.Fatalf("got %#v, want [nil]", got)
		}
	})

	t.Run("unknown JSON field rejected", func(t *testing.T) {
		var out json.RawMessage
		err := client.Execute(ctx, "terminal.parseLinkTarget", map[string]any{
			"texts": []string{"a.txt"},
			"extra": true,
		}, &out)
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("err = %v, want CodeInvalidRequest", err)
		}
	})
}
