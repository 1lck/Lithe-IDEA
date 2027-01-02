# Markdown Studio Module (`module/markdown`)

Markdown Studio (`dev.lithe.markdown`) is a removable editor for `*.md`, `*.markdown` and `*.mdown` files. Use **Open with** on the file tab to select Markdown Studio. Select **Always open** for the matching pattern to use it on future opens. The same menu switches back to the text editor.

The file tab has three modes. **Plain text** shows the Markdown source. **Preview** opens by default and lets you edit in place. **Split** pairs an editable source pane with a synchronized preview, including code folding, copy and full-screen reading. Use the gear or **Settings → Languages & Frameworks → markdown** to choose a default, remember the mode per file, or independently toggle slash suggestions, the persistent formatting toolbar and the floating selection bar.

## Writing in a file tab

Click **…** in the upper right to switch modes, open the outline, refresh or change settings. Click it again to put the controls away. Text and code follow the editor font size of Lithe.

**Preview** follows Typora's editing rules. Headings, paragraphs, nested quotes, lists, tasks, code, tables and formulas keep their rendered form and spacing while you type. Only short marks at the caret (emphasis, code, highlight) show their Markdown. Links, images and inline formulas stay rendered, and a small bar under the caret edits their text, address, width or LaTeX without moving the page. It keeps titles and reference links. Block prefixes such as `## `, `> ` and `- ` stay hidden and are changed with the keyboard. A plain click places the caret in a link and `Cmd/Ctrl+Click` opens it (read-only files open on a plain click). Copy, paste and undo share one source buffer in all three modes. Documents over 2 MiB or 50,000 lines open in editable source with a notice. Blocks over 32 KiB stay in source.

**Keys in text.** `Enter` starts a paragraph, list item or quoted paragraph, and on an empty one leaves the list or one quote level. `Shift+Enter` breaks the line. `Backspace` at the start of a block first removes an empty paragraph above it, then turns a heading, quote or list item into a paragraph, then joins it to the block before. `Tab` and `Shift+Tab` nest and outdent list items, and `Tab` in a paragraph types a tab. Ordered lists renumber themselves. ```` ``` ````, `$$` and `|a|b|` followed by `Enter` start a code block, a formula and a table. `---` followed by `Enter` on the first line inserts front matter from the slash menu's template. `Tab` and `Shift+Tab` move all selected list items. A marker such as `#`, `-` or `1.` takes effect with the space after it, and unfinished links or tags stay text inside their formatted block. Deleting the last formatted character removes its markers, and the format shortcut at the end of formatted text steps out of it or back in.

**Pairs.** `(`, `[`, `{`, `"` and `'` are typed in pairs by Typora's rules, and typing the closing half steps over it. Markdown marks and full-width brackets are only paired around a selection.

**Tables.** Click a cell to edit it. `Tab` and `Shift+Tab` go through the cells, and `Tab` in the last one adds a row. `Enter` goes to the cell below and leaves the table from the last row. `Shift+Enter` inserts `<br />`, and `Cmd/Ctrl+Enter` adds a row. `Backspace` at the start of a cell goes back a cell and removes an empty table. A typed `|` is escaped. The bar above the table resizes it, aligns columns and deletes rows, columns or the table, each in one undoable edit.

**Shortcuts** (Cmd on macOS, Ctrl elsewhere)

| Keys | Action |
| --- | --- |
| `B` / `I` / `U` / `K` / backtick | Bold, italic, underline, link, inline code |
| `1`–`6`, `0`, `=` / `-` | Heading level, paragraph, raise or lower the heading |
| `[` / `]`, `\` | Outdent or indent an item, clear the format |
| `D` / `L` / `E` | Select the word, the line or table row, the formatted text or cell |
| `J` | Scroll to the caret |
| `Shift+C` / `Shift+V` / `Shift+D` | Copy as Markdown, paste as plain text, delete the word |
| `Shift+X` / `H` / `K` / `Q` / `M` / `T` | Strikethrough, highlight, code block, quote, formula, table |
| `Shift+7` / `8` / `9` | Ordered, bullet or task list |
| `F`, and `Alt+F` or (Windows, Linux) `H` | Find, find and replace |
| `Alt+↑` / `Alt+↓` | Move the table row, list item or block |
| `/` | Command menu |

macOS also has Typora's own keys: `Cmd+Alt` with `T`, `C`, `B`, `Q`, `O`, `U`, `X`, `-`, `R`, `L` or `P`, `Cmd+Alt+Shift` with `L`, `P` or `E` to delete a line, a paragraph or the formatted text, `Ctrl+X` to check a task, and `Cmd+Ctrl` with arrows to move table rows and columns. Windows and Linux use Typora's `Ctrl+T`, `Ctrl+Shift+[`, `Ctrl+Shift+]` and `Alt+Shift+5`.

- Type `/` or `／` in prose, then filter by English or Chinese name. Choose with ↑ or ↓ and press Enter, click a choice, or use Tab to complete the first match. Enter alone preserves a path such as `/table`. Escape dismisses the suggestions and keeps the query. For a table, use ← and → for columns and Shift + ↑ or ↓ for rows.
- Type `:` and part of a name to pick an emoji. `:smile:` is shown as the emoji until the caret enters it.
- Footnotes show their text on hover. Cmd/Ctrl+Click goes to the definition and its `↩` goes back. `[toc]` shows a linked table of contents.
- Pasting web content or rich text converts it to Markdown, and copying also puts HTML on the clipboard. An HTTP(S) URL pasted over a selection makes a link.
- Files dropped on the page are inserted where they land: images as images, other files as links. Images from outside the workspace are copied to the folder set for pasted images. A Markdown or text file of the workspace opens instead.
- Preview and Split render `$…$` (preserving `\$` escapes and currency like `$5`), `$$…$$`, and `mermaid`, `math`, `tex` and `latex` fences locally. Display formulas are numbered, which **Number formulas** in settings turns off. Entering a display formula or a diagram shows its source with the rendering below and the error, if any. Invalid, incomplete or oversized expressions keep their source (8 KiB and 128 lines per expression). Code blocks are highlighted in the background with TextMate grammars (`desktop/internal/markdowncode`).
- Images, including WebP, show in place and keep their space while loading. A missing image shows its source with a mark. Disabling remote images immediately cancels downloads, evicts cached remote bitmaps while retaining local images, and makes no external requests.
- Task checkboxes toggle only the target line's `[ ]`/`[x]` marker in one undoable edit and stay disabled in read-only files.
- Hover or focus a block in **Preview** to use the left block gutter (`+` insert below, `⋮⋮` click for Turn-into / Move / Duplicate / Delete or drag vertically to reorder, a list item with the items under it). Task checkboxes, code block language pickers and copy/fullscreen bars, GitHub Alert callout badges and kind switchers, floating table controls, and YAML Front Matter properties are interactive in place.
- A pinnable Outline sidebar and optional marks at the right edge keep navigation close, front matter scrolls with the text, while the quiet bottom status strip shows body word/line/read-time counts and a quick text-width picker.

- Drag a heading in the pinned Outline or the toolbar contents popup to move its entire section, including nested headings. Drop above or below a heading at the same level. The line below a section follows its last child. A heading dragged by its **body** handle still moves just that heading. Hide the body handle in the writing settings.
- Escape, an invalid target or a document change cancels the drag. A move is one host edit. Undo restores the original selection, including its direction. Section dragging requires a host that supports edit selections. Read-only documents, input method composition and multiple carets disable moves. A move that would join separate blocks or exceed the host request limit is refused.
- Clipboard image paste (`Cmd/Ctrl+V`, toggleable in settings) defaults to Obsidian-style saving next to the note and also supports custom workspace/document relative directories (including `${filename}`) and `![](...)` vs `![[...]]` syntax.
- Remote HTTP(S) images and README SVG badges (toggleable in settings, with size/timeout/cache bounds), basic HTML blocks with `<img width>` and safe relative/anchor `<a>` links, Obsidian `![[...]]` embeds, and inline mini video players (`<video>`, `.mp4`/`.mov`/`.webm`, and GitHub `user-attachments` videos with play/pause, seek scrubber, mute, playback speed, loop, and browser fallback) render directly inside Preview and Split modes.

## Architecture Decisions (`module/CREATING.md`)

- **Why same-repo module**: Co-evolves with Viva's `components.MarkdownView` and Lithe's editor workbench and ships with the desktop client as an official plugin. Zero host special-casing.
- A `ui.customEditors` process view occupies the file's editing area. The host provides its document ID, saves the file and owns undo and redo. The module subscribes with `documents/watch`, reads the live buffer in versioned parts and sends edits through `editor/applyEdits`. An edit that raced a change elsewhere is merged when the two do not overlap. Otherwise the user picks a version, and the draft stays available for copying.
- **Backend & language**: The Go backend uses the official Go Plugin SDK and shares the desktop Viva, editor, and `themeslot` packages through `go.work` without linking Rust Core.
- Preferences persist to `${stateDir}/settings.json`. Per-file mode memory uses the host's stable workspace root ID and the relative path.
- The host authorizes local image reads. When the host returns a truncated file, the module reads the complete image within the workspace root. Remote images respect the network switch, redirect, timeout and cache limits. SVG rendering uses okage with embedded Go fonts and accepts only self-contained image resources. [Renderer and font licenses](LICENSE.okage)
- Live editing adapts the source locator, incremental block parsing, slash queries, commands and templates from [MarkStack](https://github.com/caichangqing1120/markstack/tree/b44d0b8c29b571ebcc4aed24609b1c34ea3a1e1c) for Viva, Lithe's text rope and the host edit queue. Copyright 2026 MarkStack Contributors. The [Apache 2.0 license](LICENSE.markstack) ships with the module.

- Third-party content: formulas use Untie with New Computer Modern Math ([GUST Font License](assets/NewCMMath-LICENSE.txt)), diagrams use go-mermaid, source ranges come from Goldmark, pasted HTML is parsed with `golang.org/x/net/html`, and `assets/emoji.tsv` lists the names from GitHub's [emoji API](https://api.github.com/emojis).
- Typora's behavior was checked against the installed app's own shortcuts, rules and page metrics. None of its code or artwork is included.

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
