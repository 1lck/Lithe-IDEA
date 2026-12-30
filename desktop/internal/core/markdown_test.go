package core

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestMarkdownEditPlanSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("editor/markdown-edit-plan-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string
			Request  MarkdownEditRequest
			Expected []MarkdownEdit
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil || len(fixture.Cases) == 0 {
		t.Fatalf("invalid fixture: %v", err)
	}
	client := NewClient()
	for _, c := range fixture.Cases {
		got, err := client.MarkdownEditPlan(t.Context(), c.Request)
		if err != nil || !reflect.DeepEqual(got, c.Expected) {
			t.Errorf("%s: got %+v, %v, want %+v", c.Name, got, err, c.Expected)
		}
	}
}

func TestMarkdownOutlineSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("editor/markdown-outline-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string
			Source   string
			Expected struct {
				Symbols []DocumentSymbol
			}
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("the outline fixture has no cases")
	}
	client := NewClient()
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			symbols, err := client.MarkdownOutline(testContext(t), c.Source)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(symbols)
			want, _ := json.Marshal(c.Expected.Symbols)
			if string(got) != string(want) {
				t.Errorf("symbols\n got %s\nwant %s", got, want)
			}
		})
	}
}

func TestMarkdownTocSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("editor/markdown-toc-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string
			Request  MarkdownTocRequest
			Expected MarkdownTocResponse
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("the TOC fixture has no cases")
	}
	client := NewClient()
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			resp, err := client.MarkdownToc(testContext(t), c.Request)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(resp)
			want, _ := json.Marshal(c.Expected)
			if string(got) != string(want) {
				t.Errorf("toc\n got %s\nwant %s", got, want)
			}
		})
	}
}

func TestRenderMarkdownSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("editor/markdown-render-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name             string
			Source           string
			Contains, Absent []string
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			html, err := client.RenderMarkdown(testContext(t), c.Source)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range c.Contains {
				if !strings.Contains(html, want) {
					t.Errorf("html lacks %q:\n%s", want, html)
				}
			}
			for _, bad := range c.Absent {
				if strings.Contains(html, bad) {
					t.Errorf("html has %q:\n%s", bad, html)
				}
			}
		})
	}
}
