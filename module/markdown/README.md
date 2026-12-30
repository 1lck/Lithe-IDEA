# Markdown Studio Module (`module/markdown`)

Markdown Studio (`dev.lithe.markdown`) is a removable editor for `*.md`, `*.markdown` and `*.mdown` files. Use **Open with** on the file tab to select Markdown Studio. Select **Always open** for the matching pattern to use it on future opens. The same menu switches back to the text editor.

The file tab has three modes. **Plain text** shows the Markdown source. **Preview** opens by default and lets you edit in place. **Split** pairs an editable source pane with a synchronized preview, including code folding, copy and full-screen reading. Use the gear or **Settings → Languages & Frameworks → markdown** to choose a default, remember the mode per file, or independently toggle slash suggestions, the persistent formatting toolbar and the floating selection bar.

## Writing in a file tab

Hover over or click **…** in the upper right to switch modes, open the outline, refresh or change settings. The controls float over the editor and collapse when the pointer leaves.

In **Preview**, headings, paragraphs, quotes, tasks, simple list items and fenced code stay formatted while you type and select text. Move inside nested emphasis, strikethrough, inline code, a highlight (`==text==`) or a link to edit its delimiters. Move left into a heading or list prefix to edit it. Media and markup without an exact source mapping reveal their source when edited. Copy, paste and undo use the same source buffer in all three modes. Documents over 2 MiB or 50,000 lines open in editable source with a notice. Blocks over 32 KiB stay in source.

Click a cell in a regular pipe table to edit its contents. Tab and Shift+Tab select the next and previous cells. Enter moves down in the same column; Enter on the last row or Tab in the final cell adds a row. Use Plain text to change separators and alignment.

- Type `/` or `／` in prose, then filter by English or Chinese name. Choose with ↑ or ↓ and press Enter, click a choice, or use Tab to complete the first match. Enter alone preserves a path such as `/table`. Escape dismisses the suggestions and keeps the query. Use `Cmd/Ctrl + /` for the manual menu.
- For a table, use ← and → for columns and Shift + ↑ or ↓ for rows. Typing replaces the selected first header. The math, Mermaid, footnote, image and table of contents commands insert Markdown templates.
- Preview and Split render `$…$`, `$$…$$`, and `mermaid`, `math`, `tex` and `latex` fences locally. Move out of the block to see the result. Incomplete or oversized diagrams and equations can stay as text (8 KiB and 128 lines per expression). Rendering uses Untie with Noto Sans Math ([OFL](assets/NotoSansMath-OFL.txt)) and go-mermaid. Goldmark supplies source ranges for nested emphasis and links.
- Select text to format it or paste an HTTP(S) URL over it to make a link. Use Cmd on macOS or Ctrl elsewhere with B (bold), I (italic), K (link), Shift + X (strikethrough) or backtick (inline code). Enter continues a list, task or quote, and closes an opening code fence automatically. `Tab` / `Shift+Tab` indents or outdents list items, typing `[] ` converts to a task item, and `(` / `[` / `"` wraps selected text.
- Hover or focus a block in **Preview** to use the left block gutter (`+` insert below, `⋮⋮` click for Turn-into / Move / Duplicate / Delete or drag vertically to reorder). Task checkboxes, code block language/copy/fullscreen bars, GitHub Alert callout kind switchers, and YAML Front Matter properties are interactive in place.
- Drag a heading in the pinned Outline or the toolbar contents popup to move its entire section, including nested headings. Drop above or below a heading at the same level. The line below a section follows its last child. A heading dragged by its **body** handle still moves just that heading. Hide the body handle in the writing settings.
- Escape, an invalid target or a document change cancels the drag. A move is one host edit. Undo restores the original selection, including its direction. Section dragging requires a host that supports edit selections. Read-only documents, input method composition and multiple carets disable moves. A move that would join separate blocks or exceed the host request limit is refused.
- Right-edge Mini-TOC ticks and a pinnable Outline sidebar keep navigation close, while the quiet bottom status strip shows body word/line/read-time counts and a quick text-width picker.
- Clipboard image paste (`Cmd/Ctrl+V`, toggleable in settings) defaults to Obsidian-style saving next to the note and also supports custom workspace/document relative directories (including `${filename}`) and `![](...)` vs `![[...]]` syntax.
- Remote HTTP(S) images and README SVG badges (toggleable in settings, with size/timeout/cache bounds), basic HTML blocks with `<img width>` and safe relative/anchor `<a>` links, Obsidian `![[...]]` embeds, and inline mini video players (`<video>`, `.mp4`/`.mov`/`.webm`, and GitHub `user-attachments` videos with play/pause, seek scrubber, mute, playback speed, loop, and browser fallback) render directly inside Preview and Split modes.

## Architecture Decisions (`module/CREATING.md`)

- **Why same-repo module**: Co-evolves with Viva's `components.MarkdownView` and Lithe's editor workbench while staying isolated from the host release branch (`defaultBundled: false`). Zero host special-casing.
- A `ui.customEditors` process view occupies the file's editing area. The host provides its document ID, saves the file and owns undo and redo. The module subscribes with `documents/watch`, reads the live buffer in versioned parts and sends edits through `editor/applyEdits`. A rejected edit keeps the draft available for copying before reload.
- **Backend & language**: The Go backend uses the official Go Plugin SDK and shares the desktop Viva, editor, and `themeslot` packages through `go.work` without linking Rust Core.
- Preferences persist to `${stateDir}/settings.json`. Per-file mode memory uses the host's stable workspace root ID and the relative path.
- Relative file links and local images use the host's workspace APIs. Remote HTTP(S) images and SVG badges can be toggled in settings (bounded by size, redirect, timeout and cache limits); unsupported or blocked images fall back to alternate text.
- Live editing adapts the source locator, incremental block parsing, slash queries, commands and templates from [MarkStack](https://github.com/caichangqing1120/markstack/tree/b44d0b8c29b571ebcc4aed24609b1c34ea3a1e1c) for Viva, Lithe's text rope and the host edit queue. Copyright 2026 MarkStack Contributors. The [Apache 2.0 license](LICENSE.markstack) ships with the module.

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
