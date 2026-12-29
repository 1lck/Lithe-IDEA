package core

import "context"

// ContributedCustomEditor is one ui.customEditors entry (plan API-28): an editor the plugin draws
// for the files its patterns name, in the order Core sorted them. Exactly one of NativeView and
// ProcessView is set.
type ContributedCustomEditor struct {
	NativeView  *PluginNativeView  `json:"nativeView"`
	ProcessView *PluginProcessView `json:"processView"`
	Icon        *ContributedIcon   `json:"icon"`
	PluginIndex int                `json:"pluginIndex"`
	PluginID    string             `json:"pluginID"`
	PluginName  string             `json:"pluginName"`
	ID          string             `json:"id"`
	Title       string             `json:"title"`
	// Files are file names or workspace-relative paths with wildcards; only Core matches them.
	Files []string `json:"files"`
	Order int      `json:"order"`
}

// ContributedFileMenu is one ui.fileMenus entry (plan API-03): entries for the context menu of the
// files its patterns name, in the order Core sorted them.
type ContributedFileMenu struct {
	PluginIndex int      `json:"pluginIndex"`
	PluginID    string   `json:"pluginID"`
	PluginName  string   `json:"pluginName"`
	ID          string   `json:"id"`
	Files       []string `json:"files"`
	// Places are the menus the entries are for: "editor", "editorTab" and "projectTree".
	Places []string `json:"places"`
	// Mode is "replace" for a menu that takes the place of the host's entries, else empty.
	Mode  string                    `json:"mode"`
	Order int                       `json:"order"`
	Items []ContributedFileMenuItem `json:"items"`
}

// ContributedFileMenuItem calls Function, or opens a submenu of Items, which have none of their own.
type ContributedFileMenuItem struct {
	ID              string                    `json:"id"`
	Title           string                    `json:"title"`
	Function        string                    `json:"function"`
	Items           []ContributedFileMenuItem `json:"items"`
	Icon            *ContributedIcon          `json:"icon"`
	SeparatorBefore bool                      `json:"separatorBefore"`
}

// CustomEditorOffer is a custom editor as Core matches it with a file.
type CustomEditorOffer struct {
	ID    string   `json:"id"`
	Files []string `json:"files"`
}

// CustomEditorChoice is the user's choice of an editor for the files of one pattern. Core makes
// and reads them; the host only keeps the list.
type CustomEditorChoice struct {
	Pattern  string `json:"pattern"`
	EditorID string `json:"editorID"`
}

// CustomEditorMatch is an editor a file can open in, and the pattern a choice of it is kept for.
type CustomEditorMatch struct {
	ID      string `json:"id"`
	Pattern string `json:"pattern"`
}

// CustomEditorResolution is what a file can open in. EditorID is empty for the text editor.
type CustomEditorResolution struct {
	Editors  []CustomEditorMatch `json:"editors"`
	EditorID string              `json:"editorID"`
}

// customEditorFile is the file both commands are about: its path in the workspace, or the name of
// one outside it.
type customEditorFile struct {
	Path    string               `json:"path"`
	Editors []CustomEditorOffer  `json:"editors"`
	Choices []CustomEditorChoice `json:"choices,omitempty"`
}

// ResolveCustomEditors asks which of editors the file at path can open in, and which of them the
// user chose for it (plugins.customEditors.resolve). It reads nothing.
func (c *Client) ResolveCustomEditors(ctx context.Context, path string, editors []CustomEditorOffer, choices []CustomEditorChoice) (CustomEditorResolution, error) {
	var result CustomEditorResolution
	err := c.Execute(ctx, "plugins.customEditors.resolve", customEditorFile{path, editors, choices}, &result)
	return result, err
}

// ChooseCustomEditor returns the choices after the user picked the editor for files like path; an
// empty editorID picks the text editor (plugins.customEditors.choose).
func (c *Client) ChooseCustomEditor(ctx context.Context, path string, editors []CustomEditorOffer, choices []CustomEditorChoice, editorID string) ([]CustomEditorChoice, error) {
	request := struct {
		customEditorFile
		EditorID *string `json:"editorID"`
	}{customEditorFile: customEditorFile{path, editors, choices}}
	if editorID != "" {
		request.EditorID = &editorID
	}
	var result struct {
		Choices []CustomEditorChoice `json:"choices"`
	}
	err := c.Execute(ctx, "plugins.customEditors.choose", request, &result)
	return result.Choices, err
}

// FileMenuOffer is a file menu as Core matches it with a file.
type FileMenuOffer struct {
	ID     string   `json:"id"`
	Files  []string `json:"files"`
	Places []string `json:"places"`
	Mode   string   `json:"mode,omitempty"`
}

// FileMenuResolution lists the menus of a file in the order they are shown. Replaces says that the
// first one takes the place of the host's entries.
type FileMenuResolution struct {
	MenuIDs  []string `json:"menuIDs"`
	Replaces bool     `json:"replaces"`
}

// ResolveFileMenus asks which of menus the file at path has where its context menu opened
// (plugins.fileMenus.resolve). It reads nothing.
func (c *Client) ResolveFileMenus(ctx context.Context, path, place string, menus []FileMenuOffer) (FileMenuResolution, error) {
	var result FileMenuResolution
	err := c.Execute(ctx, "plugins.fileMenus.resolve", struct {
		Path  string          `json:"path"`
		Place string          `json:"place"`
		Menus []FileMenuOffer `json:"menus"`
	}{path, place, menus}, &result)
	return result, err
}
