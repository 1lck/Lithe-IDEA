package core

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestParseNavigationInputSharedFixtures(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("editor/navigation-input-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name, Input string
			Target      *NavigationTarget
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			got, err := client.ParseNavigationInput(testContext(t), c.Input)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.Target) {
				t.Fatalf("target = %+v, want %+v", got, c.Target)
			}
		})
	}
}

func TestClassifyNavigationTargetSharedFixtures(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("lsp/navigation-target-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Command string `json:"command"`
		Cases   []struct {
			Name          string                                `json:"name"`
			Request       NavigationTargetClassificationRequest `json:"request"`
			Expected      *NavigationTargetClassificationResult `json:"expected"`
			ExpectedError string                                `json:"expectedError"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Command != "lsp.classifyNavigationTarget" {
		t.Fatalf("fixture command = %q, want lsp.classifyNavigationTarget", fixture.Command)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("navigation-target fixture has no cases")
	}
	client := NewClient()
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			got, err := client.ClassifyNavigationTarget(testContext(t), c.Request)
			if c.ExpectedError != "" {
				var coreErr *Error
				if !errors.As(err, &coreErr) || coreErr.Code != ErrorCode(c.ExpectedError) {
					t.Fatalf("err = %v, want Core error code %q", err, c.ExpectedError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.Expected == nil {
				t.Fatal("fixture case missing expected result and expectedError")
			}
			if got != *c.Expected {
				t.Fatalf("result = %+v, want %+v", got, *c.Expected)
			}
		})
	}

	t.Run("empty platform defaults to auto", func(t *testing.T) {
		got, err := client.ClassifyNavigationTarget(testContext(t), NavigationTargetClassificationRequest{
			WorkspaceRoot:    "/work/project",
			Path:             "/work/project/main.go",
			SourceLanguageID: "go",
			LanguageID:       "go",
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Classification != NavigationTargetWorkspace || got.IsReadOnly {
			t.Fatalf("result = %+v, want workspace/false", got)
		}
	})

	t.Run("invalid platform returns invalid_request", func(t *testing.T) {
		_, err := client.ClassifyNavigationTarget(testContext(t), NavigationTargetClassificationRequest{
			Platform: "invalid-platform",
			Path:     "/work/project/main.go",
		})
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("err = %v, want Core error code %q", err, CodeInvalidRequest)
		}
	})

	t.Run("empty path with workspace root returns invalid_request", func(t *testing.T) {
		_, err := client.ClassifyNavigationTarget(testContext(t), NavigationTargetClassificationRequest{
			Platform:      "posix",
			WorkspaceRoot: "/work/project",
		})
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("err = %v, want Core error code %q", err, CodeInvalidRequest)
		}
	})
}
