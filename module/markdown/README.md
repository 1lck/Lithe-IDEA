# Markdown Studio Module (`module/markdown`)

Removable same-repo module (`dev.lithe.markdown`) providing native Viva-based Markdown preview and reading capabilities without WebView. Registered in `module/official-plugins.json` with `"defaultBundled": false` while incubating after 0.9.0; once stable, it can be promoted to replace the built-in WebView preview.

## Architecture Decisions (`module/CREATING.md`)

- **Why same-repo module**: Co-evolves with Viva's `components.MarkdownView` and Lithe's editor workbench while staying isolated from the host release branch (`defaultBundled: false`). Zero host special-casing.
- **UI form (`processView`)**: Uses Go + Viva `remote.NewGuest()` (same pattern as `module/agent-manager/`). Complex Markdown layout, per-block overlays, horizontal code scrollbars, and full-screen `editorview` reading exceed `view` and `nativeView` C ABI limits, and `processView` isolates crashes/render load from the host UI thread.
- **Backend & language**: Pure Go using `go.work` to share `desktop`'s pinned Viva and editor packages alongside the official Go Plugin SDK (`lithe`).
- **State & workspaces**: Module preferences persist to `${stateDir}/settings.json`; per-document state is keyed per workspace context ID and document path.
- **Permissions**: Only requests `backend.launch`, `documents.read`, `editor.open`, `ui.contribute`, `window.messages`, `window.show`, and `workspace.metadata`.

## Local Development

From `desktop/`:

```bash
make run plugin=markdown
```

Build or test the module directly:

```bash
cd module/markdown
make test
make package
```

## Platform Status

Registered for `darwin-arm64`, `darwin-amd64`, `linux-amd64`, `linux-arm64`, and `windows-amd64` with `defaultBundled: false`. Native runtime verification on all platforms is pending Devin integration.
