# Markdown Studio Module (`module/markdown`)

Removable same-repo module (`dev.lithe.markdown`) providing native Viva-based Markdown preview and reading capabilities without WebView. Registered in `module/official-plugins.json` with `"defaultBundled": false` while incubating after 0.9.0; once stable, it can be promoted to replace the built-in WebView preview.

## Architecture Decisions (`module/CREATING.md`)

- **Why same-repo module**: Co-evolves with Viva's `components.MarkdownView` and Lithe's editor workbench while staying isolated from the host release branch (`defaultBundled: false`). Zero host special-casing.
- **UI form (`processView`)**: Uses Go + Viva `remote.NewGuest()` (same pattern as `module/agent-manager/`). Complex Markdown layout, per-block overlays, horizontal code scrollbars, and full-screen `editorview` reading exceed `view` and `nativeView` C ABI limits, and `processView` isolates crashes/render load from the host UI thread.
- **Backend & language**: The Go backend uses the official Go Plugin SDK and shares the desktop Viva and editor packages through `go.work`. The appearance package links Rust Core through cgo. The module wrapper runs `scripts/desktop/desktop-go.sh` to stage the pinned headers and library.
- **State & workspaces**: Module preferences persist to `${stateDir}/settings.json`; per-document state is keyed per workspace context ID and document path.
- **Permissions**: Only requests `backend.launch`, `documents.read`, `editor.open`, `ui.contribute`, `window.messages`, `window.show`, and `workspace.metadata`.

## Local Development

From `desktop/`:

```bash
make run plugin=markdown
```

From the repository root, build the module and run both the regular and headless tests.

```bash
cd module/markdown
make test
bash scripts/go.sh test -tags vivahead -count=1 ./...
make package
```

## Platform Status

Registered for `darwin-arm64`, `darwin-amd64`, `linux-amd64`, `linux-arm64`, and `windows-amd64` with `defaultBundled: false`. The headless tests cover the SDK request sequence, document snapshots, heading positions and code block controls. A native preview in a running desktop still needs separate verification.
