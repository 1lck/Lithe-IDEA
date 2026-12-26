package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

const (
	inlineEditTimeout     = 45 * time.Second
	inlineEditPromptLimit = 32_000
)

var errInlineResponseTooLarge = errors.New("AI_INLINE_EDIT_RESPONSE_TOO_LARGE")

// inlineEditPrompt is the JSON text sent inside the workspace export's prompt.
// FilePath stays empty; the plugin needs no absolute path.
type inlineEditPrompt struct {
	BeforeSelection string `json:"beforeSelection"`
	SelectedText    string `json:"selectedText"`
	AfterSelection  string `json:"afterSelection"`
	Instruction     string `json:"instruction"`
	FilePath        string `json:"filePath"`
	LanguageID      string `json:"languageId"`
}

func generateInlineEdit(ctx context.Context, plugins *pluginservice.Service, root, id string, edit inlineEditPrompt) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, inlineEditTimeout)
	defer cancel()
	// Keep the instruction and selection intact even when the surrounding lines
	// exceed the v1 prompt budget. The plugin needs no absolute file path.
	edit.FilePath = ""
	prompt, err := json.Marshal(edit)
	if err != nil {
		return "", err
	}
	if len(prompt) > inlineEditPromptLimit {
		edit.BeforeSelection, edit.AfterSelection = "", ""
		prompt, err = json.Marshal(edit)
		if err != nil {
			return "", err
		}
		if len(prompt) > inlineEditPromptLimit {
			return "", errors.New("AI_INLINE_EDIT_INPUT_TOO_LARGE")
		}
	}
	params, err := json.Marshal(map[string]string{
		"system": "Apply instruction to selectedText. Return only the replacement text, preserving indentation. Do not include surrounding context, explanations or Markdown fences.",
		"prompt": string(prompt),
	})
	if err != nil {
		return "", err
	}
	raw, err := plugins.CallWorkspaceExport(ctx, root, id, "ai.generate", 1, params, inlineEditTimeout)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		// Never log arbitrary backend messages containing editor content.
		return "", pluginservice.ErrBackendUnavailable
	}
	var result struct {
		Text *string `json:"text"`
	}
	if len(raw) > 256<<10 {
		return "", errInlineResponseTooLarge
	}
	if json.Unmarshal(raw, &result) != nil || result.Text == nil {
		return "", errors.New("AI_INLINE_EDIT_INVALID_RESPONSE")
	}
	return *result.Text, nil
}
