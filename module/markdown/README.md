# Markdown Studio Module (`module/markdown`)

Markdown Studio (`dev.lithe.markdown`) is a removable editor for `*.md`, `*.markdown` and `*.mdown` files. Use **Open with** on the file tab to select Markdown Studio. Select **Always open** for the matching pattern to use it on future opens. The same menu switches back to the text editor.

The toolbar offers Source, Split and Preview. The gear opens the plugin's preferences. The same controls appear under **Settings → Languages & Frameworks → markdown**.

## Architecture Decisions (`module/CREATING.md`)

- **Why same-repo module**: Co-evolves with Viva's `components.MarkdownView` and Lithe's editor workbench while staying isolated from the host release branch (`defaultBundled: false`). Zero host special-casing.
- A `ui.customEditors` process view occupies the file's editing area. The host provides its document ID, saves the file and owns undo and redo. The module subscribes with `documents/watch`, reads the live buffer in versioned parts and sends edits through `editor/applyEdits`. A rejected edit keeps the draft available for copying before reload.
- **Backend & language**: The Go backend uses the official Go Plugin SDK and shares the desktop Viva, editor, and `themeslot` packages through `go.work` without linking Rust Core.
- Preferences persist to `${stateDir}/settings.json`. Per-file mode memory uses the host's stable workspace root ID and the relative path.
- Relative file links and local images use the host's workspace APIs. The preview displays alternate text for remote images, unsupported formats and images exceeding the workspace read limit.

## Local Development

From `desktop/`:

```bash
make run plugin=markdown
```

From the repository root, build the module and run both the regular and headless tests.

```bash
cd module/markdown
make test
bash scripts/go.sh test -race -tags dev,vivahead -count=1 -timeout=60s .
make package
```

## Platform Status

Registered for `darwin-arm64`, `darwin-amd64`, `linux-amd64`, `linux-arm64`, and `windows-amd64` with `defaultBundled: false`.
