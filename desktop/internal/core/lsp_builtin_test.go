package core

import (
	"context"
	"errors"
	"slices"
	"strings"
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
	// "// " is 3 UTF-16 units, "🚀" is 2 units, and " = Ro" is 5 units (end column 10).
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

func TestBuiltinHoverReturnsIdentifierMarkdownAndRange(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	source := "struct RocketShip {}\nfunc launch(ship: RocketShip) {}\n"
	wantRange := PluginDocumentRange{
		Start: PluginDocumentPosition{Line: 1, UTF16Column: 18},
		End:   PluginDocumentPosition{Line: 1, UTF16Column: 28},
	}
	for _, tc := range []struct {
		name string
		col  int
	}{
		{"start edge", 18},
		{"middle", 22},
		{"end edge", 28},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hover, err := client.BuiltinHover(ctx, LspBuiltinHoverRequest{
				FilePath: "/workspace/main.swift",
				Text:     source,
				Position: PluginDocumentPosition{Line: 1, UTF16Column: tc.col},
			})
			if err != nil {
				t.Fatalf("BuiltinHover() error = %v", err)
			}
			if hover == nil {
				t.Fatal("BuiltinHover() = nil, want RocketShip hover")
			}
			if hover.Contents != "`RocketShip`" || !hover.IsMarkdown {
				t.Fatalf("hover = %+v, want markdown `RocketShip`", hover)
			}
			if hover.Range == nil || *hover.Range != wantRange {
				t.Fatalf("hover range = %+v, want %+v", hover.Range, wantRange)
			}
		})
	}
}

func TestBuiltinHoverReturnsNilForWhitespacePunctuationAndKeywords(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	source := "struct RocketShip {  }\nfunc launch() {\n\tlet x = 1\n\treturn\n}\n"
	for _, tc := range []struct {
		name string
		pos  PluginDocumentPosition
	}{
		{"whitespace", PluginDocumentPosition{Line: 0, UTF16Column: 20}},
		{"open brace", PluginDocumentPosition{Line: 0, UTF16Column: 18}},
		{"close paren", PluginDocumentPosition{Line: 1, UTF16Column: 12}},
		{"keyword struct", PluginDocumentPosition{Line: 0, UTF16Column: 2}},
		{"keyword func", PluginDocumentPosition{Line: 1, UTF16Column: 1}},
		{"keyword let", PluginDocumentPosition{Line: 2, UTF16Column: 2}},
		{"keyword return", PluginDocumentPosition{Line: 3, UTF16Column: 3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hover, err := client.BuiltinHover(ctx, LspBuiltinHoverRequest{
				FilePath: "/workspace/main.swift",
				Text:     source,
				Position: tc.pos,
			})
			if err != nil {
				t.Fatalf("BuiltinHover() error = %v", err)
			}
			if hover != nil {
				t.Fatalf("BuiltinHover() = %+v, want nil", hover)
			}
		})
	}
}

func TestBuiltinHoverHandlesUTF16SurrogatesAndCRLF(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	// "// " is 3 UTF-16 units, "🚀" is 2 units, and " " is 1 unit (identifier at 6..16).
	source := "struct RocketShip {}\r\n// 🚀 RocketShip\r\n"
	hover, err := client.BuiltinHover(ctx, LspBuiltinHoverRequest{
		FilePath: "emoji.swift",
		Text:     source,
		Position: PluginDocumentPosition{Line: 1, UTF16Column: 10},
	})
	if err != nil {
		t.Fatalf("BuiltinHover() error = %v", err)
	}
	wantRange := PluginDocumentRange{
		Start: PluginDocumentPosition{Line: 1, UTF16Column: 6},
		End:   PluginDocumentPosition{Line: 1, UTF16Column: 16},
	}
	if hover == nil || hover.Contents != "`RocketShip`" || !hover.IsMarkdown || hover.Range == nil || *hover.Range != wantRange {
		t.Fatalf("hover = %+v, want markdown `RocketShip` at %+v", hover, wantRange)
	}
}

func TestBuiltinHoverRejectsInvalidRequests(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	for _, tc := range []struct {
		name string
		req  LspBuiltinHoverRequest
	}{
		{"empty path", LspBuiltinHoverRequest{FilePath: "", Text: "a", Position: PluginDocumentPosition{}}},
		{"whitespace path", LspBuiltinHoverRequest{FilePath: "   ", Text: "a", Position: PluginDocumentPosition{}}},
		{"negative line", LspBuiltinHoverRequest{FilePath: "a.txt", Text: "a", Position: PluginDocumentPosition{Line: -1, UTF16Column: 0}}},
		{"negative column", LspBuiltinHoverRequest{FilePath: "a.txt", Text: "a", Position: PluginDocumentPosition{Line: 0, UTF16Column: -1}}},
		{"out of range line", LspBuiltinHoverRequest{FilePath: "a.txt", Text: "a", Position: PluginDocumentPosition{Line: 5, UTF16Column: 0}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := client.BuiltinHover(ctx, tc.req)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("BuiltinHover() = %+v, %v; want %s", got, err, CodeInvalidRequest)
			}
		})
	}
	// LSP lenient position policy clamps columns past the line end to the end of the line.
	clamped, err := client.BuiltinHover(ctx, LspBuiltinHoverRequest{
		FilePath: "a.txt",
		Text:     "struct Alpha",
		Position: PluginDocumentPosition{Line: 0, UTF16Column: 50},
	})
	if err != nil {
		t.Fatalf("clamped column BuiltinHover() error = %v", err)
	}
	wantClamped := PluginDocumentRange{
		Start: PluginDocumentPosition{Line: 0, UTF16Column: 7},
		End:   PluginDocumentPosition{Line: 0, UTF16Column: 12},
	}
	if clamped == nil || clamped.Contents != "`Alpha`" || !clamped.IsMarkdown || clamped.Range == nil || *clamped.Range != wantClamped {
		t.Fatalf("clamped hover = %+v, want markdown `Alpha` at %+v", clamped, wantClamped)
	}
}

func TestBuiltinHoverIsPayloadOnlyOverRemoteWorkspace(t *testing.T) {
	if !payloadOnlyCommands["lsp.builtinHover"] {
		t.Fatal("lsp.builtinHover must be in payloadOnlyCommands")
	}
	client := NewClient()
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	request := LspBuiltinHoverRequest{
		FilePath: "/srv/repo/main.swift",
		Text:     "struct RocketShip {}\n",
		Position: PluginDocumentPosition{Line: 0, UTF16Column: 10},
	}
	for _, attached := range []bool{false, true} {
		if attached {
			binding.Attach("session-7")
		}
		ctx := WithRemoteWorkspace(context.Background(), binding)
		if wire, _, _, err := remoteWorkspaceRequest(ctx, "lsp.builtinHover"); wire != nil || err != nil {
			t.Fatalf("attached=%v remoteWorkspaceRequest = %+v, %v; want nil, nil", attached, wire, err)
		}
		hover, err := client.BuiltinHover(ctx, request)
		if err != nil {
			t.Fatalf("attached=%v BuiltinHover() error = %v", attached, err)
		}
		if hover == nil || hover.Contents != "`RocketShip`" {
			t.Fatalf("attached=%v hover = %+v, want `RocketShip`", attached, hover)
		}
	}
}

func TestBuiltinNavigationPrefersDeclarationsAndFindsReferences(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	source := "let service = 1\nprint(service)\nreturn service\n"
	declPos := PluginDocumentPosition{Line: 0, UTF16Column: 4}
	usePos := PluginDocumentPosition{Line: 1, UTF16Column: 8}

	for _, method := range []string{
		"textDocument/definition",
		"textDocument/declaration",
		"textDocument/typeDefinition",
	} {
		t.Run(method, func(t *testing.T) {
			locations, err := client.BuiltinNavigation(ctx, LspBuiltinNavigationRequest{
				FilePath: "/workspace/main.swift",
				Text:     source,
				Position: usePos,
				Method:   method,
			})
			if err != nil {
				t.Fatalf("BuiltinNavigation(%s) error = %v", method, err)
			}
			wantRange := PluginDocumentRange{
				Start: PluginDocumentPosition{Line: 0, UTF16Column: 4},
				End:   PluginDocumentPosition{Line: 0, UTF16Column: 11},
			}
			if len(locations) != 1 || locations[0].FilePath != "/workspace/main.swift" ||
				locations[0].Range != wantRange || locations[0].IsReadOnly || locations[0].DisplayPath != nil {
				t.Fatalf("locations = %+v, want single declaration at %+v", locations, wantRange)
			}
		})
	}

	t.Run("definition without declaration returns all occurrences in order", func(t *testing.T) {
		plain := "print(service)\nreturn service\n"
		locations, err := client.BuiltinNavigation(ctx, LspBuiltinNavigationRequest{
			FilePath: "/workspace/use.swift",
			Text:     plain,
			Position: PluginDocumentPosition{Line: 0, UTF16Column: 7},
			Method:   "textDocument/definition",
		})
		if err != nil {
			t.Fatalf("BuiltinNavigation() error = %v", err)
		}
		if len(locations) != 2 ||
			locations[0].Range.Start != (PluginDocumentPosition{Line: 0, UTF16Column: 6}) ||
			locations[1].Range.Start != (PluginDocumentPosition{Line: 1, UTF16Column: 7}) {
			t.Fatalf("locations = %+v, want both occurrences in order", locations)
		}
	})

	t.Run("references returns all occurrences in document order", func(t *testing.T) {
		locations, err := client.BuiltinNavigation(ctx, LspBuiltinNavigationRequest{
			FilePath: "/workspace/main.swift",
			Text:     source,
			Position: usePos,
			Method:   "textDocument/references",
		})
		if err != nil {
			t.Fatalf("BuiltinNavigation() error = %v", err)
		}
		if len(locations) != 3 ||
			locations[0].Range.Start != declPos ||
			locations[1].Range.Start != (PluginDocumentPosition{Line: 1, UTF16Column: 6}) ||
			locations[2].Range.Start != (PluginDocumentPosition{Line: 2, UTF16Column: 7}) {
			t.Fatalf("locations = %+v, want 3 occurrences in order", locations)
		}
	})

	t.Run("implementation excludes cursor occurrence", func(t *testing.T) {
		locations, err := client.BuiltinNavigation(ctx, LspBuiltinNavigationRequest{
			FilePath: "/workspace/main.swift",
			Text:     source,
			Position: usePos,
			Method:   "textDocument/implementation",
		})
		if err != nil {
			t.Fatalf("BuiltinNavigation() error = %v", err)
		}
		if len(locations) != 2 ||
			locations[0].Range.Start != declPos ||
			locations[1].Range.Start != (PluginDocumentPosition{Line: 2, UTF16Column: 7}) {
			t.Fatalf("locations = %+v, want declaration and third occurrence only", locations)
		}
	})
}

func TestBuiltinNavigationReturnsEmptyForKeywordsNonIdentifiersAndEmpty(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	source := "let service = 1\nfunc run() { return }\n"
	for _, tc := range []struct {
		name string
		text string
		pos  PluginDocumentPosition
	}{
		{"keyword let", source, PluginDocumentPosition{Line: 0, UTF16Column: 1}},
		{"keyword func", source, PluginDocumentPosition{Line: 1, UTF16Column: 2}},
		{"whitespace", source, PluginDocumentPosition{Line: 0, UTF16Column: 3}},
		{"punctuation", source, PluginDocumentPosition{Line: 1, UTF16Column: 11}},
		{"empty text", "", PluginDocumentPosition{Line: 0, UTF16Column: 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			locations, err := client.BuiltinNavigation(ctx, LspBuiltinNavigationRequest{
				FilePath: "/workspace/main.swift",
				Text:     tc.text,
				Position: tc.pos,
				Method:   "textDocument/definition",
			})
			if err != nil {
				t.Fatalf("BuiltinNavigation() error = %v", err)
			}
			if locations == nil || len(locations) != 0 {
				t.Fatalf("locations = %#v, want non-nil empty slice", locations)
			}
		})
	}
}

func TestBuiltinNavigationHandlesUTF16SurrogatesCRLFAndCap(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	// "// " is 3 UTF-16 units, "🚀" is 2 units, and " " is 1 unit (identifier at 6..16).
	source := "struct RocketShip {}\r\n// 🚀 RocketShip\r\n"
	locations, err := client.BuiltinNavigation(ctx, LspBuiltinNavigationRequest{
		FilePath: "emoji.swift",
		Text:     source,
		Position: PluginDocumentPosition{Line: 1, UTF16Column: 10},
		Method:   "textDocument/references",
	})
	if err != nil {
		t.Fatalf("BuiltinNavigation() error = %v", err)
	}
	wantUse := PluginDocumentRange{
		Start: PluginDocumentPosition{Line: 1, UTF16Column: 6},
		End:   PluginDocumentPosition{Line: 1, UTF16Column: 16},
	}
	if len(locations) != 2 || locations[1].Range != wantUse {
		t.Fatalf("locations = %+v, want second occurrence at %+v", locations, wantUse)
	}

	var many strings.Builder
	for range 220 {
		many.WriteString("targetItem\n")
	}
	capped, err := client.BuiltinNavigation(ctx, LspBuiltinNavigationRequest{
		FilePath: "/workspace/many.txt",
		Text:     many.String(),
		Position: PluginDocumentPosition{Line: 0, UTF16Column: 2},
		Method:   "textDocument/references",
	})
	if err != nil {
		t.Fatalf("capped BuiltinNavigation() error = %v", err)
	}
	if len(capped) != 200 {
		t.Fatalf("len(capped) = %d, want 200", len(capped))
	}
}

func TestBuiltinNavigationRejectsInvalidRequests(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)
	for _, tc := range []struct {
		name string
		req  LspBuiltinNavigationRequest
	}{
		{"empty path", LspBuiltinNavigationRequest{FilePath: "", Text: "a", Method: "textDocument/definition"}},
		{"whitespace path", LspBuiltinNavigationRequest{FilePath: "   ", Text: "a", Method: "textDocument/definition"}},
		{"negative line", LspBuiltinNavigationRequest{FilePath: "a.txt", Text: "a", Position: PluginDocumentPosition{Line: -1, UTF16Column: 0}, Method: "textDocument/definition"}},
		{"negative column", LspBuiltinNavigationRequest{FilePath: "a.txt", Text: "a", Position: PluginDocumentPosition{Line: 0, UTF16Column: -1}, Method: "textDocument/definition"}},
		{"out of range line", LspBuiltinNavigationRequest{FilePath: "a.txt", Text: "a", Position: PluginDocumentPosition{Line: 5, UTF16Column: 0}, Method: "textDocument/definition"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := client.BuiltinNavigation(ctx, tc.req)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("BuiltinNavigation() = %+v, %v; want %s", got, err, CodeInvalidRequest)
			}
		})
	}
	// LSP lenient position policy clamps columns past the line end to the end of the line.
	clamped, err := client.BuiltinNavigation(ctx, LspBuiltinNavigationRequest{
		FilePath: "a.txt",
		Text:     "struct Alpha",
		Position: PluginDocumentPosition{Line: 0, UTF16Column: 50},
		Method:   "textDocument/definition",
	})
	if err != nil {
		t.Fatalf("clamped column BuiltinNavigation() error = %v", err)
	}
	wantClamped := PluginDocumentRange{
		Start: PluginDocumentPosition{Line: 0, UTF16Column: 7},
		End:   PluginDocumentPosition{Line: 0, UTF16Column: 12},
	}
	if len(clamped) != 1 || clamped[0].Range != wantClamped {
		t.Fatalf("clamped locations = %+v, want [%+v]", clamped, wantClamped)
	}
}

func TestBuiltinNavigationIsPayloadOnlyOverRemoteWorkspace(t *testing.T) {
	if !payloadOnlyCommands["lsp.builtinNavigation"] {
		t.Fatal("lsp.builtinNavigation must be in payloadOnlyCommands")
	}
	client := NewClient()
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	request := LspBuiltinNavigationRequest{
		FilePath: "/srv/repo/main.swift",
		Text:     "let service = 1\nprint(service)\n",
		Position: PluginDocumentPosition{Line: 1, UTF16Column: 8},
		Method:   "textDocument/definition",
	}
	for _, attached := range []bool{false, true} {
		if attached {
			binding.Attach("session-7")
		}
		ctx := WithRemoteWorkspace(context.Background(), binding)
		if wire, _, _, err := remoteWorkspaceRequest(ctx, "lsp.builtinNavigation"); wire != nil || err != nil {
			t.Fatalf("attached=%v remoteWorkspaceRequest = %+v, %v; want nil, nil", attached, wire, err)
		}
		locations, err := client.BuiltinNavigation(ctx, request)
		if err != nil {
			t.Fatalf("attached=%v BuiltinNavigation() error = %v", attached, err)
		}
		if len(locations) != 1 || locations[0].Range.Start != (PluginDocumentPosition{Line: 0, UTF16Column: 4}) {
			t.Fatalf("attached=%v locations = %+v, want declaration at 0:4", attached, locations)
		}
	}
}
