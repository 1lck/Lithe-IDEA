# Markdown Studio Module (`module/markdown`)

Markdown Studio (`dev.lithe.markdown`) is a removable editor for `*.md`, `*.markdown` and `*.mdown` files. Use **Open with** on the file tab to select Markdown Studio. Select **Always open** for the matching pattern to use it on future opens. The same menu switches back to the text editor.

The file tab has three modes. **Plain text** shows the Markdown source. **Preview** opens by default and lets you edit in place. **Split** pairs an editable source pane with a synchronized preview, including code folding, copy and full-screen reading. Use the gear or **Settings → Languages & Frameworks → markdown** to choose a default, remember the mode per file, or independently toggle slash suggestions, the persistent formatting toolbar and the floating selection bar.

## Writing in a file tab

Hover over or click **…** in the upper right to switch modes, open the outline, refresh or change settings. The controls float over the editor and collapse when the pointer leaves.

In **Preview**, headings (including closing ATX hashes), paragraphs, multi-line and nested quotes, tasks, simple list items and fenced code stay formatted while you type and select text. Move inside nested emphasis, strikethrough, inline code, highlights (`==text==`), backslash escapes (`\*`) or links (including document reference links) to edit their delimiters and destinations; revealed syntax uses a subtle tint. Plain click places the caret inside editable links and `Cmd/Ctrl+Click` opens them (read-only mode opens on plain click). Move into a heading, quote or list prefix to edit it. Intra-block selections keep revealed formatting stable without jumping, keyboard navigation steps smoothly across hidden delimiters and visual wrapped lines, reverse drags stay balanced across marker pairs, and deleting a hidden link's full label removes its brackets and URL cleanly in one undoable edit. Media and markup without an exact source mapping reveal their source when edited. Copy, paste and undo use the same source buffer in all three modes. Documents over 2 MiB or 50,000 lines open in editable source with a notice. Blocks over 32 KiB stay in source.

Click a cell in a regular pipe table (including cells with escaped pipes `\|`, inline formatting, inline math, or images) to edit its contents in place; typing or pasting bare `|` or newlines inside a live cell escapes them to keep the column structure intact, and cell-scoped `Backspace`/`Delete` and word/line navigation stay safely inside the cell while exiting smoothly from the table edges. Tab and Shift+Tab select the next and previous cells. Enter moves down in the same column; Enter on the last row or Tab in the final cell adds a row (disabled in read-only files). A floating table toolbar above the active table adjusts column alignment (left/center/right), adds or deletes rows and columns, and removes the table in one undoable edit.

- Type `/` or `／` in prose, then filter by English or Chinese name. Choose with ↑ or ↓ and press Enter, click a choice, or use Tab to complete the first match. Enter alone preserves a path such as `/table`. Escape dismisses the suggestions and keeps the query. Use `Cmd/Ctrl + /` for the manual menu.
- For a table, use ← and → for columns and Shift + ↑ or ↓ for rows. Typing replaces the selected first header. The math, Mermaid, footnote, image and table of contents commands insert Markdown templates.
- Preview and Split render `$…$` (preserving `\$` escapes and currency like `$5`), `$$…$$`, and `mermaid`, `math`, `tex` and `latex` fences locally. Entering inline or display math in Preview reveals the editable LaTeX source in place and restores rendering when leaving; invalid, incomplete or oversized expressions keep their source safely (8 KiB and 128 lines per expression). Fenced code blocks use background TextMate syntax highlighting (`desktop/internal/markdowncode`) in both Preview and Split modes while keeping empty and indented fences editable and isolating code contents from live formatting. Rendering uses Untie with Noto Sans Math ([OFL](assets/NotoSansMath-OFL.txt)) and go-mermaid. Goldmark supplies source ranges for nested emphasis, images and links.
- Inline and standalone Markdown images render in place in Preview, reveal editable `![alt](dest)` source when the caret enters, and preserve source when broken, missing, or blocked. Disabling remote images immediately cancels in-flight remote downloads, evicts cached remote bitmaps while retaining local images, and makes zero external requests.
- Task checkboxes toggle only the target line's `[ ]`/`[x]` marker in one undoable edit while preserving indentation, quote prefixes, other text, and LF/CRLF line endings (including identical duplicate task items), and stay disabled in read-only files.
- Select text (or place the caret inside a word) to format it, or paste an HTTP(S) URL over a selection to make a link. Use Cmd on macOS or Ctrl elsewhere with `B` (bold), `I` (italic), `K` (link), `E` or backtick (inline code), `Shift+X` (strikethrough), `Shift+H` (highlight), `1`–`6` (toggle heading levels), `0` (paragraph), `Shift+K` (code fence), `Shift+Q` (quote), `Shift+M` (math block), `Shift+T` (table), and `Shift+7`/`8`/`9` (ordered, bullet, or task list). In **Preview**, `Enter` starts a new Markdown paragraph (`\n\n`), `Shift+Enter` inserts a soft single-line break (`\n`), and `Cmd/Ctrl+Enter` exits the current block. Enter also continues lists (auto-renumbering ordered siblings), tasks, quotes, code indentation, and auto-closes opening code fences and `$$` math blocks. Smart `Backspace` unwraps heading/list/quote prefixes, collapses blank paragraph breaks, and removes empty delimiter pairs. `Tab` / `Shift+Tab` indents or outdents list items, typing `[] ` or `[x] ` converts to a task item, and `(` / `[` / `"` / Chinese paired punctuation wraps selected text.
- Hover or focus a block in **Preview** to use the left block gutter (`+` insert below, `⋮⋮` click for Turn-into / Move / Duplicate / Delete or drag vertically to reorder). Task checkboxes, code block language pickers and copy/fullscreen bars, GitHub Alert callout badges and kind switchers, floating table controls, and YAML Front Matter properties are interactive in place.
- Right-edge Mini-TOC ticks and a pinnable Outline sidebar keep navigation close, while the quiet bottom status strip shows body word/line/read-time counts and a quick text-width picker.
- Clipboard image paste (`Cmd/Ctrl+V`, toggleable in settings) defaults to Obsidian-style saving next to the note and also supports custom workspace/document relative directories (including `${filename}`) and `![](...)` vs `![[...]]` syntax.
- Remote HTTP(S) images and README SVG badges (toggleable in settings, with size/timeout/cache bounds), basic HTML blocks with `<img width>` and safe relative/anchor `<a>` links, Obsidian `![[...]]` embeds, and inline mini video players (`<video>`, `.mp4`/`.mov`/`.webm`, and GitHub `user-attachments` videos with play/pause, seek scrubber, mute, playback speed, loop, and browser fallback) render directly inside Preview and Split modes.

## Architecture Decisions (`module/CREATING.md`)

- **Why same-repo module**: Co-evolves with Viva's `components.MarkdownView` and Lithe's editor workbench and ships with the desktop client as an official plugin. Zero host special-casing.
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

Registered for `darwin-arm64`, `darwin-amd64`, `linux-amd64`, `linux-arm64`, and `windows-amd64`, and preinstalled with the desktop client. Markdown files keep opening in the text editor until the user chooses Markdown Studio in **Open with**. `assets/listing.json` marks the plugin experimental.
