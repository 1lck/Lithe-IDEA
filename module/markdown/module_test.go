package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestMarkdownStudioOffersAFileEditorAndSettings(t *testing.T) {
	raw, err := os.ReadFile("plugin.json.in")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		UI struct {
			CustomEditors []struct {
				ID          string
				Files       []string
				ProcessView struct{ Function string }
			}
			ToolWindows, Commands []json.RawMessage
		}
		SettingRegions []struct {
			Page struct{ LanguageID string }
			View struct{ Function string }
		}
		ActivationEvents, Permissions []string
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.UI.CustomEditors) != 1 || len(manifest.UI.ToolWindows)+len(manifest.UI.Commands) != 0 {
		t.Errorf("want a single in-place Markdown editor, got %+v", manifest.UI)
	} else {
		editor := manifest.UI.CustomEditors[0]
		if editor.ID != markdownEditorID || editor.ProcessView.Function != previewOpenFunction ||
			!slices.Contains(manifest.ActivationEvents, "onView:"+editor.ID) ||
			!slices.Equal(editor.Files, []string{"*.md", "*.markdown", "*.mdown"}) {
			t.Errorf("unexpected editor registration: %+v", editor)
		}
	}
	for _, permission := range []string{"documents.read", "editor.edit", "editor.open", "window.openSettings", "workspace.files.read"} {
		if !slices.Contains(manifest.Permissions, permission) {
			t.Errorf("missing %s", permission)
		}
	}
	pages := map[string]string{}
	for _, region := range manifest.SettingRegions {
		pages[region.Page.LanguageID] = region.View.Function
	}
	if pages["markdown"] != settingsViewFunction || pages[""] != settingsViewFunction {
		t.Errorf("want Markdown and plugin settings to share the same preferences, got %v", pages)
	}
}

func TestMarkdownOpeningIsBoundToTheHostDocument(t *testing.T) {
	raw := json.RawMessage(`{"event":"open","endpoint":"local","surface":{"customEditorID":"dev.lithe.markdown.editor","document":{"documentID":"root2:1","path":"笔记/我的 记录.md"}}}`)
	opened, err := readOpening(raw)
	if err != nil || opened == nil || opened.docID != "root2:1" {
		t.Fatalf("opening: %+v, %v", opened, err)
	}
	for _, bad := range []string{`{"event":"open","surface":{"editorTab":{"key":"other.md"}}}`, `{"event":"open","surface":{"customEditorID":"dev.lithe.markdown.editor","document":{"path":"other.md"}}}`} {
		if opened, err := readOpening(json.RawMessage(bad)); err == nil || opened != nil {
			t.Fatal("accepted an unbound editor", opened)
		}
	}
}
