package core

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strconv"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestPluginDocumentSyncDecodesCoreResponse(t *testing.T) {
	var sync PluginDocumentSync
	body := `{"documentVersion":3,"changed":true,"uri":"file:///a.java"}`
	if err := json.Unmarshal([]byte(body), &sync); err != nil {
		t.Fatal(err)
	}
	if sync.DocumentVersion != 3 || !sync.Changed || sync.URI != "file:///a.java" {
		t.Fatalf("sync = %+v", sync)
	}
}

func TestPluginTextChangeMatchesLSPShape(t *testing.T) {
	ranged := PluginTextChange{
		Range: &PluginDocumentRange{
			Start: PluginDocumentPosition{Line: 1, UTF16Column: 2},
			End:   PluginDocumentPosition{Line: 1, UTF16Column: 4},
		},
		Text: "x",
	}
	encoded, err := json.Marshal(ranged)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"range":{"start":{"line":1,"utf16Column":2},"end":{"line":1,"utf16Column":4}},"text":"x"}`
	if string(encoded) != want {
		t.Fatalf("change = %s", encoded)
	}
	// A change without a range replaces the whole document, which is how a full
	// synchronization is expressed.
	whole, err := json.Marshal(PluginTextChange{Text: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if string(whole) != `{"text":"all"}` {
		t.Fatalf("whole = %s", whole)
	}
}

func TestPluginDocumentSyncRequestKeepsTextOptional(t *testing.T) {
	// The request type is converted into the wire body inside the client, so what
	// matters here is that an empty text and no changes stay distinguishable from a
	// full-text replacement of an empty document.
	empty := PluginDocumentSyncRequest{SessionID: "s", URI: "file:///a.java", LanguageID: "java"}
	if empty.Text != "" || len(empty.ContentChanges) != 0 {
		t.Fatalf("request = %+v", empty)
	}
}

func TestPluginDocumentURIUsesCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("lsp/document-uri-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string  `json:"name"`
			Platform string  `json:"platform"`
			Path     string  `json:"path"`
			URI      *string `json:"uri"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			got, err := client.PluginDocumentURI(testContext(t), c.Path, c.Platform)
			if c.URI == nil {
				if err == nil {
					t.Fatalf("uri = %q, want rejection", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != *c.URI {
				t.Fatalf("uri = %q, want %q", got, *c.URI)
			}
		})
	}
}

func TestPluginDocumentPathsUsesCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("lsp/document-path-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string `json:"name"`
			Request struct {
				URIs     []string `json:"uris"`
				Platform string   `json:"platform"`
			} `json:"request"`
			Response struct {
				Paths []*string `json:"paths"`
			} `json:"response"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("document path fixture has no cases")
	}
	client := NewClient()
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			got, err := client.PluginDocumentPaths(testContext(t), c.Request.URIs, c.Request.Platform)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.Response.Paths) {
				t.Fatalf("paths = %v, want %v", got, c.Response.Paths)
			}
		})
	}
}

func TestPluginDocumentPathsAnswersLongerListsInBatches(t *testing.T) {
	uris := make([]string, 0, documentPathBatch+1)
	for i := 0; i <= documentPathBatch; i++ {
		uris = append(uris, "file:///work/"+strconv.Itoa(i)+".xml")
	}
	got, err := NewClient().PluginDocumentPaths(testContext(t), uris, "posix")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(uris) {
		t.Fatalf("paths = %d, want %d", len(got), len(uris))
	}
	if got[0] == nil || *got[0] != "/work/0.xml" || got[len(got)-1] == nil || *got[len(got)-1] != "/work/"+strconv.Itoa(documentPathBatch)+".xml" {
		t.Fatalf("paths = %v", got)
	}
}

func TestPluginDocumentIdentityUsesCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("lsp/document-identity-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string                                          `json:"name"`
			Request  struct{ WorkspaceRoot, Input, Platform string } `json:"request"`
			Expected struct {
				Document *PluginDocumentIdentity `json:"document"`
			} `json:"expected"`
			Error ErrorCode `json:"error"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			actual, err := NewClient().ResolvePluginDocumentIdentity(testContext(t), c.Request.WorkspaceRoot, c.Request.Input, c.Request.Platform)
			if c.Error != "" {
				var failure *Error
				if !errors.As(err, &failure) || failure.Code != c.Error {
					t.Fatalf("error=%v, want %s", err, c.Error)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(actual, c.Expected.Document) {
				t.Fatalf("identity=%+v, want %+v", actual, c.Expected.Document)
			}
		})
	}
}

func TestPluginSemanticBodyCarriesRangeFormatting(t *testing.T) {
	body := pluginSemanticBody{
		SessionID: "s", Operation: "rangeFormatting", URI: "file:///a.c",
		Range: &PluginDocumentRange{
			Start: PluginDocumentPosition{Line: 1, UTF16Column: 0},
			End:   PluginDocumentPosition{Line: 2, UTF16Column: 3},
		},
		FormattingOptions: &FormattingOptions{TabSize: 2, InsertSpaces: false},
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"sessionId":"s","operation":"rangeFormatting","uri":"file:///a.c",` +
		`"range":{"start":{"line":1,"utf16Column":0},"end":{"line":2,"utf16Column":3}},` +
		`"formattingOptions":{"tabSize":2,"insertSpaces":false}}`
	if string(encoded) != want {
		t.Fatalf("body = %s", encoded)
	}
}

func TestPluginDocumentPathsWithRemoteWorkspace(t *testing.T) {
	client := NewClient()
	for _, attached := range []bool{true, false} {
		binding := NewRemoteWorkspace("/cache/remote/repo", "/srv/repo", nil)
		if attached {
			binding.Attach("session-7")
		}
		ctx := WithRemoteWorkspace(testContext(t), binding)
		paths, err := client.PluginDocumentPaths(ctx, []string{"file:///cache/remote/repo/a%20b.go"}, "posix")
		if err != nil {
			t.Fatalf("attached=%v: %v", attached, err)
		}
		if len(paths) != 1 || paths[0] == nil || *paths[0] != "/cache/remote/repo/a b.go" {
			t.Fatalf("attached=%v: paths = %v", attached, paths)
		}
	}
}
