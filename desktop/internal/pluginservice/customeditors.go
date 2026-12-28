package pluginservice

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
)

// CustomEditor is one editor a plugin declares under ui.customEditors (plan API-28). It is offered
// beside the text editor for the files its patterns name and edits the host's own document.
type CustomEditor struct {
	core.CustomEditorOffer
	// View is what the plugin draws, in the shape every view of a plugin has.
	View ToolWindow
}

// CustomEditors lists the custom editors in the order Core's catalog sorted them.
func (snapshot InstalledSnapshot) CustomEditors() []CustomEditor {
	var editors []CustomEditor
	for _, declared := range snapshot.catalog.CustomEditors {
		installed := snapshot.manifests[declared.PluginIndex]
		editor := CustomEditor{
			CustomEditorOffer: core.CustomEditorOffer{ID: declared.ID, Files: declared.Files},
			View: ToolWindow{
				PluginID: declared.PluginID, PluginVersion: installed.entry.Installed.Version, PluginName: declared.PluginName,
				Package: installed.entry.Installed.Path, Manifest: installed.manifest, ID: declared.ID, Title: declared.Title,
				NativeView: declared.NativeView, ProcessView: declared.ProcessView, CustomEditor: true,
			},
		}
		editor.View.IconHost, editor.View.Icon = declaredIcon(declared.Icon)
		editors = append(editors, editor)
	}
	return editors
}

// NativeDocument is document as lithe_native_editor_document takes it.
func (document EditedDocument) NativeDocument() string { return string(mustMarshal(document)) }

func declaredIcon(icon *core.ContributedIcon) (host string, declaration pluginicons.Declaration) {
	if icon == nil {
		return "", pluginicons.Declaration{}
	}
	return icon.Host, pluginicons.Declaration{Path: icon.Path, DarkPath: icon.DarkPath, Mode: icon.Mode}
}
