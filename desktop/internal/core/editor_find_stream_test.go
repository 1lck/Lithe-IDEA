package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

type findTextSource []byte

func (s findTextSource) Len() int { return len(s) }
func (s findTextSource) ReadAt(at int, buffer []byte) int {
	return copy(buffer, s[at:])
}

func TestEditorFindChunksMatchesSharedContract(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("editor/find-chunks-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name, Document, ErrorDetails string
			Payload                      EditorFindRequest
			Expected                     EditorFindResult
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	for _, test := range fixture.Cases {
		t.Run(test.Name, func(t *testing.T) {
			got, err := client.FindEditorTextChunks(context.Background(), findTextSource(test.Document), test.Payload)
			if test.ErrorDetails != "" {
				var failure *Error
				if !errors.As(err, &failure) || failure.Details != test.ErrorDetails {
					t.Fatalf("failure: %v, want %s", err, test.ErrorDetails)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, test.Expected) {
				t.Fatalf("result %+v, want %+v", got, test.Expected)
			}
		})
	}
}

func TestEditorFindChunksRejectsCancelledCall(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewClient().FindEditorTextChunks(ctx, findTextSource("x"), EditorFindRequest{Query: "x"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled streamed find: %v", err)
	}
}
