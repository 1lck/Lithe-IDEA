package core

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestBuiltinCompletionsMatchesPrefixesKindsAndRanges(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	source := "struct RocketShip {}\nfunc RocketBoost() {}\nlet RocketFuel = 1\nlet x = Rock\n"
	items, err := client.BuiltinCompletions(ctx, LspBuiltinCompletionRequest{
		FilePath: "/workspace/main.swift",
		Text:     source,
		Position: PluginDocumentPosition{Line: 3, UTF16Column: 12},
	})
	if err != nil {
		t.Fatalf("BuiltinCompletions() error = %v", err)
	}
	wantLabels := []string{"RocketBoost", "RocketFuel", "RocketShip"}
	gotLabels := make([]string, 0, len(items))
	for _, item := range items {
		gotLabels = append(gotLabels, item.Label)
	}
	if !slices.Equal(gotLabels, wantLabels) {
		t.Fatalf("labels = %v, want %v", gotLabels, wantLabels)
	}
	wantKinds := map[string]int{
		"RocketBoost": 3,
		"RocketFuel":  6,
		"RocketShip":  7,
	}
	for _, item := range items {
		if item.InsertText != item.Label {
			t.Fatalf("%s insertText = %q, want %q", item.Label, item.InsertText, item.Label)
		}
		if item.Kind == nil || *item.Kind != wantKinds[item.Label] {
			t.Fatalf("%s kind = %v, want %d", item.Label, item.Kind, wantKinds[item.Label])
		}
		if item.Detail != BuiltinCompletionDefaultDetail {
			t.Fatalf("%s detail = %q, want %q", item.Label, item.Detail, BuiltinCompletionDefaultDetail)
		}
		if item.TextEdit == nil {
			t.Fatalf("%s missing textEdit", item.Label)
		}
		wantRange := PluginDocumentRange{
			Start: PluginDocumentPosition{Line: 3, UTF16Column: 8},
			End:   PluginDocumentPosition{Line: 3, UTF16Column: 12},
		}
		if item.TextEdit.Range != wantRange || item.TextEdit.NewText != item.Label {
			t.Fatalf("%s textEdit = %+v, want range %+v newText %q", item.Label, item.TextEdit, wantRange, item.Label)
		}
	}
}

func TestBuiltinCompletionsExcludesExactMatchAndKeywords(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	source := "struct functionHelper {}\nlet fun = 1\nfunction fun\n"
	items, err := client.BuiltinCompletions(ctx, LspBuiltinCompletionRequest{
		FilePath: "main.go",
		Text:     source,
		Position: PluginDocumentPosition{Line: 2, UTF16Column: 12},
	})
	if err != nil {
		t.Fatalf("BuiltinCompletions() error = %v", err)
	}
	if len(items) != 1 || items[0].Label != "functionHelper" {
		t.Fatalf("items = %+v, want only functionHelper", items)
	}
}

func TestBuiltinCompletionsHandlesUTF16SurrogatesAndCRLF(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	// "🚀" occupies 2 UTF-16 code units; " = Ro" is 5 units, so end column is 2 + 5 = 7.
	source := "struct RocketShip {}\r\n// 🚀 = Ro\r\n"
	items, err := client.BuiltinCompletions(ctx, LspBuiltinCompletionRequest{
		FilePath: "emoji.swift",
		Text:     source,
		Position: PluginDocumentPosition{Line: 1, UTF16Column: 10},
	})
	if err != nil {
		t.Fatalf("BuiltinCompletions() error = %v", err)
	}
	if len(items) != 1 || items[0].Label != "RocketShip" || items[0].TextEdit == nil {
		t.Fatalf("items = %+v, want RocketShip with textEdit", items)
	}
	wantRange := PluginDocumentRange{
		Start: PluginDocumentPosition{Line: 1, UTF16Column: 8},
		End:   PluginDocumentPosition{Line: 1, UTF16Column: 10},
	}
	if items[0].TextEdit.Range != wantRange {
		t.Fatalf("range = %+v, want %+v", items[0].TextEdit.Range, wantRange)
	}
}

func TestBuiltinCompletionsEmptyReturnsNonNilSlice(t *testing.T) {
	client := NewClient()
	items, err := client.BuiltinCompletions(testContext(t), LspBuiltinCompletionRequest{
		FilePath: "empty.txt",
		Text:     "let x = zzz\n",
		Position: PluginDocumentPosition{Line: 0, UTF16Column: 11},
	})
	if err != nil {
		t.Fatalf("BuiltinCompletions() error = %v", err)
	}
	if items == nil || len(items) != 0 {
		t.Fatalf("items = %#v, want non-nil empty slice", items)
	}
}

func TestBuiltinCompletionsRejectsInvalidRequests(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	for _, tc := range []struct {
		name string
		req  LspBuiltinCompletionRequest
	}{
		{"empty path", LspBuiltinCompletionRequest{FilePath: "", Text: "a", Position: PluginDocumentPosition{}}},
		{"whitespace path", LspBuiltinCompletionRequest{FilePath: "   ", Text: "a", Position: PluginDocumentPosition{}}},
		{"negative line", LspBuiltinCompletionRequest{FilePath: "a.txt", Text: "a", Position: PluginDocumentPosition{Line: -1, UTF16Column: 0}}},
		{"negative column", LspBuiltinCompletionRequest{FilePath: "a.txt", Text: "a", Position: PluginDocumentPosition{Line: 0, UTF16Column: -1}}},
		{"out of range line", LspBuiltinCompletionRequest{FilePath: "a.txt", Text: "a", Position: PluginDocumentPosition{Line: 5, UTF16Column: 0}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := client.BuiltinCompletions(ctx, tc.req)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("BuiltinCompletions() = %+v, %v; want %s", got, err, CodeInvalidRequest)
			}
		})
	}
	// LSP lenient position policy clamps columns past the line end to the end of the line.
	clamped, err := client.BuiltinCompletions(ctx, LspBuiltinCompletionRequest{
		FilePath: "a.txt",
		Text:     "struct Alpha {}\nlet x = Al",
		Position: PluginDocumentPosition{Line: 1, UTF16Column: 50},
	})
	if err != nil {
		t.Fatalf("clamped column BuiltinCompletions() error = %v", err)
	}
	if len(clamped) != 1 || clamped[0].Label != "Alpha" || clamped[0].TextEdit == nil {
		t.Fatalf("clamped items = %+v, want [Alpha]", clamped)
	}
	wantClamped := PluginDocumentRange{
		Start: PluginDocumentPosition{Line: 1, UTF16Column: 48},
		End:   PluginDocumentPosition{Line: 1, UTF16Column: 50},
	}
	if clamped[0].TextEdit.Range != wantClamped {
		t.Fatalf("clamped range = %+v, want %+v", clamped[0].TextEdit.Range, wantClamped)
	}
}

func TestBuiltinCompletionsIsPayloadOnlyOverRemoteWorkspace(t *testing.T) {
	if !payloadOnlyCommands["lsp.builtinCompletions"] {
		t.Fatal("lsp.builtinCompletions must be in payloadOnlyCommands")
	}
	client := NewClient()
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	request := LspBuiltinCompletionRequest{
		FilePath: "/srv/repo/main.swift",
		Text:     "struct RocketShip {}\nlet r = Roc\n",
		Position: PluginDocumentPosition{Line: 1, UTF16Column: 11},
	}
	for _, attached := range []bool{false, true} {
		if attached {
			binding.Attach("session-7")
		}
		ctx := WithRemoteWorkspace(context.Background(), binding)
		if wire, _, _, err := remoteWorkspaceRequest(ctx, "lsp.builtinCompletions"); wire != nil || err != nil {
			t.Fatalf("attached=%v remoteWorkspaceRequest = %+v, %v; want nil, nil", attached, wire, err)
		}
		items, err := client.BuiltinCompletions(ctx, request)
		if err != nil {
			t.Fatalf("attached=%v BuiltinCompletions() error = %v", attached, err)
		}
		if len(items) != 1 || items[0].Label != "RocketShip" {
			t.Fatalf("attached=%v items = %+v, want [RocketShip]", attached, items)
		}
	}
}
