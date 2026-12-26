package settingswindow

// AIGenerationSettings pins inline edits to one workspace ai.generate v1 export.
// An empty ID disables the entry. The store preserves older, unrecognized keys.
type AIGenerationSettings struct {
	InlineEditPluginID string `json:"inlineEditPluginID,omitempty"`
}
