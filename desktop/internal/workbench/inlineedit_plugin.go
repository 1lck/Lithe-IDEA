package workbench

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func generateInlineEdit(ctx context.Context, plugins *pluginservice.Service, root, id string, edit ai.InlineEdit) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ai.RequestTimeout)
	defer cancel()
	// Keep the instruction and selection intact even when the surrounding lines
	// exceed the v1 prompt budget. The plugin needs no absolute file path.
	edit.FilePath = ""
	prompt, err := json.Marshal(edit)
	if err != nil {
		return "", err
	}
	if len(prompt) > 32_000 {
		edit.BeforeSelection, edit.AfterSelection = "", ""
		prompt, err = json.Marshal(edit)
		if err != nil {
			return "", err
		}
		if len(prompt) > 32_000 {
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
	raw, err := plugins.CallWorkspaceExport(ctx, root, id, "ai.generate", 1, params, ai.RequestTimeout)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", ai.ErrTimeout
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		// Never log arbitrary backend messages containing editor content.
		return "", ai.ErrNoProvider
	}
	var result struct {
		Text *string `json:"text"`
	}
	if len(raw) > 256<<10 {
		return "", ai.ErrResponseTooLarge
	}
	if json.Unmarshal(raw, &result) != nil || result.Text == nil {
		return "", errors.New("AI_INLINE_EDIT_INVALID_RESPONSE")
	}
	return *result.Text, nil
}
