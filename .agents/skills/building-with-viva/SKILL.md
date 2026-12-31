---
name: building-with-viva
description: 在 Lithe 桌面端（desktop/）或插件的 Viva 页面中编写、修改、调试 Viva 界面，或用无头测试验证而不打开窗口。代码 import github.com/vivaui/viva/app、ui、gfx、components 或 headless，或需要新增窗口、控件、表单、列表、表格、弹窗、布局、输入处理、动画和无头测试时使用。
---

# Building with Viva

Viva is a Go-first, GPU-native desktop framework. It draws its own UI: there is no WebView, HTML, CSS or JavaScript, and nothing is redrawn while the app is idle. Most mistakes come from writing it like a web or retained-mode toolkit. Read this before writing code, then read the nearest example or `go doc` before guessing an API.

## In Lithe

This skill is synced from the Viva pinned in `desktop/go.mod`: `$(go -C desktop list -m -f '{{.Dir}}' github.com/vivaui/viva)/docs/skills/building-with-viva`. That module is the Lithe-IDEA fork (`desktop/go.mod` `replace`); its copy is authoritative for the Viva version Lithe links, and the import path stays `github.com/vivaui/viva/...`. Where this file says "your app", read Lithe or the plugin repository as appropriate.

- **Lithe rules win.** Read [develop-lithe](../develop-lithe/SKILL.md) first, then [Viva 界面基线与高频易错点](../develop-lithe/references/viva-ui.md) (Lithe-specific pitfalls: row keys, `ui.After` / `Changed()`, `LayerPaneChrome`, `WebHost`, mandatory `.Scrollbars()`, focus, `.Shrink(0)`, `Hit.Offscreen`) and [design-and-motion.md](design-and-motion.md) (Lithe's aesthetic principles: calm default look, full DIY/theme/plugin-color/wallpaper support with no hardcoded colors, alignment/contrast rules, motion tiers, and screenshot self-review).
- **Commands.** Run Go in `desktop/` through `scripts/desktop/desktop-go.sh` from the repository root; it stages the Core and cgo flags. Resolve the Viva source with `go -C desktop list -m -f '{{.Dir}}' github.com/vivaui/viva`. Never run `go run`/`go install github.com/vivaui/viva/cmd/viva@<version>`: a version suffix ignores `replace`; use `scripts/desktop/build-viva-tool.sh` or `scripts/desktop/desktop-go.sh --exec go run github.com/vivaui/viva/cmd/viva ...` without a version.
- **Local verification is targeted.** Only run affected packages and cases; Desktop CI owns the full suite, vet and format checks ([验证与交付](../develop-lithe/references/verification.md)).
- **Viva defects go to the fork.** Fix them in [Lithe-IDEA/Lithe-viva](https://github.com/Lithe-IDEA/Lithe-viva) and bump the pin ([fork maintenance](../../notes/implemented/process/2026-11-11-viva-fork-maintenance-and-commit-pin.md)); do not add bypasses in `desktop/`.
- **Text, theme and controls belong to Lithe.** User-visible text goes through `shared/i18n/` (`i18n.Shared` / `i18n.SharedFormat`), never hardcoded; reuse the shared controls, theme, `uistyle`, `toolicons` and `fileicons` before copying a generic recipe; plugin UI, translations and tests stay in the plugin repository (host has zero dependency on concrete plugins).
- **Examples and docs are in the Viva module**, not this repository: `examples/guides`, `examples/recipes`, `headless/control.go`, `docs/conformance.md`, `docs/benchmarks/`.

## 0. The loop

1. **Find the closest existing code.** `scripts/desktop/desktop-go.sh --exec go doc github.com/vivaui/viva/ui` lists every element; `scripts/desktop/desktop-go.sh --exec go doc github.com/vivaui/viva/ui.Button` shows one with its comment. The nearest examples are in the Viva module (`$(go -C desktop list -m -f '{{.Dir}}' github.com/vivaui/viva)/examples/guides`): `hello` (smallest window), `layout`, `textfield`, `input` (list, context menu, splitter), `table`, `overlay` (modal, popover, drawer), `theming`, `windows` (custom title bar, second window), `drawing`, `page` (filter, list, progress), `background` (effects), `notifications`, `webview`, and more; list the directory rather than trusting this summary. In Lithe, start from the nearest view in `desktop/internal/` or the plugin repository instead of a standalone example.
2. **Write the page** where it belongs in Lithe (a view in `desktop/internal/<package>/` or the plugin's UI package). Keep state in the model; handle a click where its control is declared.
3. **Fix it before running it.** `gofmt -w <changed files>`, `scripts/desktop/desktop-go.sh vet ./internal/<package>`, and `scripts/desktop/desktop-go.sh --exec go run github.com/vivaui/viva/cmd/viva vet ./internal/<package>` (or the tool built by `scripts/desktop/build-viva-tool.sh`). In a plugin module run the Viva tool from that module without a version suffix. `viva vet` reports page mistakes that compile: an unkeyed `Button` in a loop, a `ui.Box` kept past its paint, a `ui.Memo` whose value misses a field its function reads.
4. **Check behaviour and the picture.** Targeted package tests with `-tags dev` (Viva's identity and attribute checks only exist in dev builds), e.g. `scripts/desktop/desktop-go.sh test -tags dev ./internal/<package>`, then the headless check with `layout`, `tree` and `expect` (section 5). Do not run the full suite locally; Desktop CI owns that.
5. **Say what you did not verify.** A unit test does not prove IME, focus loss, a window-manager close or a real GPU.

A symbol that `go doc` does not show does not exist. Do not invent an API and wrap it in a workaround.

## 1. Decide whose code it is

Before building, sort each need into one of these kinds.

- **Application behavior**: your protocols, storage, workflows, product screens. In Lithe, shareable business logic belongs in Rust Core (`develop-lithe` section 3), never in a Viva view; the view only presents and forwards input.
- **A reusable desktop capability**: windows, input, text and IME, focus, layout, components, rendering, accessibility, lifecycle, headless control. If a second Viva app would copy the same helper or wiring, it belongs in Viva, not in the app. In Lithe that means fixing or extending the pinned fork ([Lithe-IDEA/Lithe-viva](https://github.com/Lithe-IDEA/Lithe-viva)) instead of working around the gap with platform calls, synthetic input or hand-written hit testing.
- **A Lithe-wide view convention** (shared controls, menu/dropdown style, icons, theme, scrolling): put it in `desktop/internal/uistyle/`, `desktop/internal/workbench/theme.go` or another shared package, following [Viva 界面基线与高频易错点](../develop-lithe/references/viva-ui.md) part 2.
- **Plugin-specific UI**: stays in the plugin repository; `desktop/` must not import or special-case a concrete plugin.

If you are changing the Viva framework itself in a checkout of Viva or the fork, its `AGENTS.md` is the authority and overrides this file.

## 2. Rules that review rejects

- No reflection, `map[string]any` or dynamic property bags in layout, input, scene or render paths.
- No goroutines, timers or polling loops that run while the app is idle. Animation is a scheduled, temporary reason to draw, never a heartbeat. An idle window draws nothing.
- UI state belongs to the window thread, including `ui.Field.Text()` and `text.Editor.String()`: getters may initialize state or populate caches. Read a string snapshot before starting a worker, never capture a field/editor pointer in it. Use `ui.NewEffectKeyed` with the snapshot as its key and consume `Take` in the page; independent workers publish under synchronization and deliver through `Invalidator` / `OnWake`.
- Declaring components and layout must not allocate per paint. State that is expensive to compute (shaped text, line breaks) is cached by whoever owns it and invalidated explicitly.
- Never number hit targets by hand. Identities are names in a `gfx.Tree`; the page makes them for its elements.
- Do not add a dependency to the code that ships in the app without measuring its stripped binary size, startup and idle memory.
- Do not claim "zero allocation", "fast" or "light" without a reproducible measurement.

## 3. How a screen is written

A page is `func (m *model) page()`, opened with `desktop.Run(config, ui.PageConfig{View: m.page})` or `ui.NewPage(ui.PageConfig{View: m.page}).Config(base)`. It runs again on every redraw, declares what is on screen with value types, and keeps no layout cache. State lives in the model; a click changes it where the control is declared.

```go
type model struct {
	name   string
	notify bool
}

func (m *model) page() {
	ui.Column().Fill().Pad(24).Gap(12).Children(func() {
		ui.Text("Settings").FontSize(20).Bold()
		ui.TextField(&m.name, "Name", "Your name")
		ui.Switch(&m.notify, "Notify me")
		if ui.Button("Save").Clicked() {
			m.save()
		}
	})
}
```

- The core page imports `github.com/vivaui/viva/ui`: colors, geometry and the theme are re-exported there (`ui.RGB`, `ui.Rect`, `ui.Theme`, `ui.LightTheme()`). Optional page packages (`ui/calendar`, `ui/message`, `ui/chart`, …) are imported only when used. `gfx` is the layer below (canvas, paths, input events, keys, identities); reach for it only to draw or handle input yourself.
- Everything is a function of `ui` taking `c` first, and the chain is the same everywhere: `.Pad`, `.Gap`, `.Grow`, `.Width`, `.Background`, `.Children(func() { ... })`. Containers: `Row`, `Column`, `Stack`, `Grid`, `Flow`, `Scroll`. Leaves: `Text`, `Paragraph`, `Wrap`, `Spacer`, `Divider`, `Icon`, `Image`, `Button`, `Checkbox`, `Switch`, `Select`, `Choice`, `Tabs`, `Slider`, `Progress`, `Spinner`, `Splitter`, `Slot`.
- Lengths are `float32`; sizes are border boxes. A child is as big as its content unless told `Width`/`Height`/`Size`, `Fill`, or `Grow(n)`. In a `Row`, a text field needs `Grow(1)` or `Width`, or it is invisible.
- A themed control is a node, not a fixed picture: its defaults come from the recipe, and the element attributes it accepts (`.FontSize`, `.Color`, `.Radius`, `Hover`/`Pressed`/`Focus`, and `.Pad`/`.Gap`/`.Children` where the control lays content out) override them. Not every control takes every attribute; a dev build panics when one would do nothing, and `VIVA_ATTR_CHECK=warn` reports instead of stopping, for cleaning up a page.
- `Children` is the content slot of a control that has one: `ui.Button("Save").Children(func() { ... })` replaces the default label with your content, laid out in the content rectangle. The `Label` argument remains the control's assistive name, and hits, focus and disabled stay on the control. Without `Children` the default label is drawn as before; the control's own parts (check mark, switch thumb, tab indicator) are not content.
- Element attributes reach the parts of composite controls: `ui.Table(...).FontSize(...).Color(...)` styles header and cells, `ui.Image(...).Radius(...).Opacity(...)` cuts and fades the picture itself, `ui.Checkbox(...).Size(...)` sizes the box and scales the mark, `ui.Switch(...).FillWidth()` / `.WidthPercent(...)` stretches the track, `ui.Tabs(...).PadSides(...)` pads all four sides, and `ui.Progress(...).Label(...)` exposes the bar as a read-only progress bar (unlabelled bars stay decorative and take no pointer).

### Lists, tables and trees

- A long list is `ui.List(&m.list, n, func(row ui.ListRow) { ... })`: only the rows on screen are declared. The row's container is `row.Element`, its content is declared with `row.C`. `Selected()`, `Changed()`, `Submitted()`, `ListState.Label` (typeahead), `Selection` (multi-select), `ScrollTo`/`ScrollIntoView`/`Visible`, `Header` (pinned sections), `Reorder` (drag rows), `RowWidth` (sideways scrolling), `ClickModifiers()`. Key rows that hold a `Button`: `ui.Row(ui.KeyInt(item.ID))`.
- A table is `ui.Table(&m.table, ui.TableSpec{Columns, Source})`, where each `ui.TableColumn` has a `Title`, `Width`, `Alignment` and `Sortable`; the data is a `ui.TableRows` (`[][]string`) or your own `Len() int` / `Cell(row, col int) string`. `RowClicked()`, `HeaderClicked()`, `SortBy` (ascending, descending, unsorted), `Select`, `Changed()`; `TableState.Selection` (multi-select, as a List's) and `TableSpec.Checkboxes` (a checkbox column showing that Selection).
- A tree is `ui.Tree(&m.tree, n, label, content)` with a `TreeState.Node` per visible row; `Toggled()` and `Chosen()` report the user's action; a branch whose children are being fetched sets `TreeNode.Loading` (a spinner in place of its chevron); `CanDrop` + `Dropped()` for drag and drop. `RowID(i)` is a row's identity; a part of a row is `ui.Text(name).LabelFor(m.tree.RowID(i))`.
- A list's rows are `ui.Each(items, key, row)`: each row is kept while its item compares equal and no tracked value it read changed; in a long scrolled list put it straight in `ui.Scroll().Lazy()`, which declares only the rows near the view. Do not make a long list a loop of `ui.Memo` rows: the loop still runs for every row. A part that rarely changes is `ui.Memo(fn)`, declared again when a tracked value (`Var`) it read changes; `ui.MemoOn(*row, fn)` also compares a plain value. Name either with a `Key` before it, or let it be named by its place.
- Scrolling: `area := ui.Scroll().Grow(1)`; `area.ScrollState()` has `Offset`, `Content`, `Viewport`, `Max()`, `AtEnd()`, `Pinned()`, `ScrollTo`, `ScrollToEnd`; `.Follow(true)` keeps a log or chat at its end; `.Sideways()` and `.Scrollbars()` add horizontal movement and bars.

### Dialogs, menus and popups

- `ui.Modal(&m.open, "Title", ui.ModalSpec{...}, body, footer)`. The title is required; Escape, the close button and a press on the scrim set `m.open` to false, so do not write an Escape handler. `ui.Dialog(ui.DialogSpec{...})` is the form whose identities you name: `Scope`, `DismissID`, `CloseID`, `InitialFocusID`, `.Header`, `.Body`, `.Footer`, `.Dismissed()`.
- `ui.Popover(anchor, &m.open, ui.PopoverSpec{...}, body)`; `ui.Menu(anchor, &m.open, func(menu *ui.MenuItems) { ... })` with `menu.Item("Rename").Clicked()`, `menu.Sub(label, body)`; `ui.ContextMenu(target, func(menu *ui.MenuItems) { ... })`; `ui.Drawer(&m.open, title, ui.DrawerSpec{...}, body, footer)`.
- An application overlay is `ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: r})` (or `ui.LayerDrag`): it takes no room, paints below Viva's menus and dialogs, and a `Canvas.Block` over its empty surface keeps presses from the page behind.
- Toasts: keep a `ui.Toaster`, `m.toaster.Show(title, text, ui.ToastSuccess)`, paint `ui.Toasts(&m.toaster)` once; `ShowAction(..., "Undo")` + `Acted()`, `ToastLoading` + `Done(id, ...)`, `Toaster.Position`.

### Forms and fields

- `ui.TextField(&m.name, "Name", "placeholder")` binds a `string`; `&m.query` can bind a `ui.Field` when the caret or selection matters. `.Submitted()` is Enter, `.Secure()` a password, `.AutoFocus()`, `.Icon(icon).Action(icon, "Clear")` with `.ActionClicked()`. `ui.TextArea(&m.notes, "Notes", "").Height(120)` is several rows. `Config.TextInput` is not needed for typing, caret, selection, clipboard or IME.
- `ui.FormField(&m.proxyField, "Proxy").FillWidth().Children(func() { ... })` is a form row: one title and one control child, in the slot `components.BeginField` uses. Keep the `ui.FormFieldState` beside the value. Tagged structs get the same form from `//go:generate go tool viva form`.
- `ui.Choice(&m.theme, themes, nil)` is a segmented choice and `ui.Tabs(&m.tab, tabs, nil)` a tab strip. Both write the value as they are declared; disable them with an `if`, not a chained `.Disabled`. `Tabs`/`Select` also honor `.Disabled` for input; `Choice` does not.

### Optional page packages and custom surfaces

- A heavy or stateful page control lives in an opt-in package under `ui/<capability>`; import it only when the page uses it.
- Windows: `ui/desktop` shows a page in a window of the platform (`desktop.Run`, `desktop.OpenWindow`, `desktop.Configure`, `desktop.Application`, `desktop.OpenFiles`); it is the one page package that starts the platform runtime, so a page, a component and their tests import `ui` alone.
- Another process: `ui/remoteview` shows a window that another process paints with package `remote` (`remoteview.New` on the connection, then `view.Box()`), and hands it the keyboard, the pointer, text input and accessibility requests; it imports `app` as `ui/desktop` does.
- Editors and visuals: `ui/codeeditor`, `ui/textview`, `ui/chart`, `ui/markdown`, `ui/image`, `ui/video`, `ui/calendar`, `ui/carousel`, `ui/columnresize`, `ui/reordergrid`. Navigation and overlays: `ui/command`, `ui/menubar`, `ui/navigationmenu`, `ui/sidebar`, `ui/hovercard`. Data and inputs: `ui/avatar`, `ui/avatareditor`, `ui/attachment`, `ui/metriccard`, `ui/marker`, `ui/skeleton`, `ui/aspectratio`, `ui/questionnaire`, `ui/messagescroller`, `ui/message`, `ui/inputgroup`, `ui/inputotp`, `ui/multiselect`, `ui/hierarchypicker`, `ui/buttongroup`, `ui/togglegroup`, `ui/steps`, `ui/descriptions`, `ui/timeline`, `ui/rate`, `ui/inputnumber`, `ui/datepicker`, `ui/timepicker`, `ui/transfer`, `ui/alert`, `ui/tag`, `ui/breadcrumb`, `ui/card`, `ui/empty`, `ui/result`, `ui/pagination`, `ui/editabletabs`, `ui/popconfirm`, `ui/divider`, `ui/typography`, `ui/validate`, `ui/upload`, `ui/anchor`, `ui/comment`, `ui/imagepreview`, `ui/mentions`, `ui/tour`, `ui/overflowlist`, `ui/overflowtext`, `ui/statistic`, `ui/inputtag`, `ui/autocomplete`, `ui/indicator`.
- A clipped row label that reveals in place on hover uses `overflowtext.New()` per label in the model: `r.Label(name, overflowtext.Spec{Owner: rowID, Background: rowColor, Height: ..., Fade: 12, Limit: 40})` inside the clipped pane. It adds no popup or hit and keeps the row's layout; `.Ellipsis().EllipsisTooltip(true)` is for text that ellipsizes in its own box.
- Read-only words the user may copy (an error, a fingerprint, a detail page) go in `ui.TextSelectionArea(&m.details).Children(...)`: the `Text`, `Paragraph` and `Wrap` inside can be dragged across, double-clicked and copied, while buttons and fields inside keep their presses. `Box.Unselectable()` takes a decorative text out.
- For read-only selectable output, keep a `textview.View` in the model and call `m.output.Declare(textview.Spec{Source: lines, Scroll: true})`. The caller owns lines, spans and actions; `ui/textview` owns selection and drawing without an editing model.
- The package name is the capability, never a `view` suffix. Name its state type by role, not by repeating the package: `calendar.State`, `message.Row`, `attachment.Card`, `hovercard.Card`. Keep locals out of the package name (`cal`, `msg`, `pic`); a model field may keep the domain noun (`m.calendar`).
- Some packages expose `pkg.View(label, &state)` (`calendar.View`, `markdown.View`); others expose a method on the state (`avatar.New().View(label)`, `questionnaire.New().View(label)`). `go doc github.com/vivaui/viva/ui/<package>` shows which.
- A page control can sit inside a `ui.Slot` at the rectangle a component painted: keep the slot's size, declare the control with `.Absolute().Left(0).Top(0).Size(...).Hit(id, label)`, and bind a copy when the application's dispatcher owns the value. `ui/slot_parity_test.go` keeps this exact for Checkbox, Switch and FormField.
- Keep a wholly custom surface as `ui.Slot(...).Draw(...)` with `gfx.Canvas` and `Begin*` recipes in package `components`. Do not rewrite the whole surface as page declarations only for uniformity: its layout and hit model belong to the application.

### Background work and animation

- Page work is a `ui.Effect`, never a goroutine started in the page: `var load = ui.NewEffect[Result, Key]` with `run` as its argument, declared with `ui.Effect(m.load, key)` and read with `m.load.Take()`. A new key cancels and restarts; `.Sequential()` waits for the cancelled run; `NewEffectKeyed` passes the key to the run. The run must not touch a `C`, `Box` or `Page`.
- A long-lived worker of your own stores its result under a lock, calls `Invalidator.Invalidate()`, and `Config.OnWake` copies it into the model on the window thread.
- Animation is a scheduled reason to draw, not a loop: read `ui.Canvas().Now()`, call `ui.Canvas().RequestFrame()` while it is still moving, and stop asking when it stops. `Progress` and `Spinner` schedule their own frames.

### Custom controls, drawing and drag

- A control you paint is `ui.Control(label, &m.handlers).Grow(1).Draw(m.draw)`. `ui.Handlers` receives keys, pointer, wheel and, with `gfx.RoleTextField` or `gfx.RoleTerminal`, typing and IME through `Text`. Its parts are declared in `Draw` with `d.Canvas.Hit(part, r)`; an event on a part reaches the same handlers with the part as its target.
- Custom layout: `ui.CustomLayout(&m.layout).Children(...)` with `ui.Layout`'s `MeasureWidth`, `PlaceWidth`, `MeasureHeight`, `PlaceHeight`. The page keeps identity, focus and hits; the layout owns the children's geometry.
- Drag and drop: a `ui.DragState` in the model, `.DragSource(&m.drag)` and `.DropTarget(&m.drag, accept, drop)` on `Hit` boxes, or `d.DragSource`/`d.DropTarget` inside a `Draw`. The page routes the pointer; `Dragging()`, `Source()`, `Target()`, `At()` paint the gesture. A press that does not move is still a click. A split pane is `ui.Splitter(&m.split)` with a `ui.SplitterState`, not a drag.
- Files from the system: `.DropFiles(&m.drop)` with a `ui.FileDropState` makes a box take files dragged onto it (`Over()` for the highlight, `Dropped()` for the files, once); `desktop.OpenFiles(options, done)` is the system's picker and `ui.FilePath(file)` a file's path where it has one. `ui/upload`, `ui/anchor`, `ui/comment`, `ui/imagepreview`, `ui/mentions`, `ui/tour`, `ui/overflowlist`, `ui/statistic`, `ui/inputtag`, `ui/autocomplete`, `ui/indicator` is the whole area with its file list.
- Painting your own thing: `ui.Slot().Draw(func(d *ui.DrawContext) { ... })`, with `d.Canvas.Fill`, `Rounded`, `Border`, `RoundedBorder`, `Elevate`, `DrawPath`, `Label`, `LabelCenter`, `d.Fade`, `d.DashedBorder`. A circle is a `Rounded` square. `Box.Rect()` is only valid in the paint that declared it.
- A shortcut is declared where it acts: `if ui.Shortcut(ui.Primary, "s") { m.save() }`; `box.Shortcut(0, "delete")` acts while the focus is inside that element. Plain keys stay with a field being typed in.

### Look finished

Take, do not invent:

- Colors and space come from the theme: `theme.Card`, `theme.MutedForeground`, `theme.Border`, radii from `theme.Metrics`, lengths in multiples of 4.
- Hover, pressed and focus are looks (`Hover`, `Pressed`, `Focus`, `Transition`), not hand-read canvas state.
- [`examples/recipes`](https://github.com/Lithe-IDEA/Lithe-viva/tree/main/examples/recipes) (also under the Viva module) holds nine finished components (settings row, list row, avatar, badge, stat card, hero, icon button, empty state, dimmable section), each tested in both themes. In Lithe, prefer existing shared controls and theme first; copy the nearest recipe only for a new custom page component and change it.
- [design-and-motion.md](design-and-motion.md) defines Lithe's own visual standards, DIY/theme rules, alignment/contrast guardrails, motion tiers and screenshot review checklist.
- [recipes.md](recipes.md) says which upstream recipe to start from and what to avoid.
- Components are source-distributed, typed Go, one file per component: read the file rather than looking for a hidden style engine.

A component is a function of the page: `func Name() ui.Box`, declared where it is used. `ui.ID()` names a custom control by its place (or the Key or `ui.Part("word")` before it). A component does not reach a lower layout engine and does not declare a `gfx.Tree`.

## 4. Where to look

- In Lithe, [AGENTS.md](../../../AGENTS.md), [develop-lithe](../develop-lithe/SKILL.md), [Viva 界面基线与高频易错点](../develop-lithe/references/viva-ui.md) and this file are the entry. In a standalone Viva app, the `AGENTS.md` written by `viva init` is the compact API reference. Read it before inventing a name.
- The pinned Viva source is the authority for this repository's API: `$(go -C desktop list -m -f '{{.Dir}}' github.com/vivaui/viva)`. Its `docs/`, `examples/` and `headless/control.go` match the linked commit.
- Guides: <https://vivaui.dev/en/docs/> — programming model, declarative layout, handling input, text input, overlays, theming, performance, testing, platforms. They describe upstream; when they disagree with the pinned source, the pinned source and this skill win.
- Platform behaviour and what still needs a real window: [`docs/conformance.md`](https://github.com/Lithe-IDEA/Lithe-viva/blob/main/docs/conformance.md) (also in the Viva module).
- Measurements and the machines they were taken on: [`docs/benchmarks/`](https://github.com/Lithe-IDEA/Lithe-viva/tree/main/docs/benchmarks) (also in the Viva module).

## 5. Verify without opening a window

Do not open a real window unless the user agrees; it interrupts them and depends on which display it lands on. Use these in order of cost.

1. **A Go test with `app.Driver`.** `driver, err := app.NewDriver(ui.NewPage(ui.PageConfig{View: m.page}).Config(base), nil)` runs the real painter, router and focus rules. Drive it with `Click`, `Key`, `Type`, `Scroll`, `Resize`, `Advance`, and read `driver.Snapshot()` for the labels, hit regions and focus. Find controls by their accessible name (`Hit.Label`), not by pixel. In Lithe, configs are already built with `desktop.Configure`; see `desktop/internal/agentchat/agents_inspector_test.go` and the Viva module's `examples/guides/hello/main_test.go`. UI tests run with `-tags dev`.
2. **The headless line protocol.** Import `github.com/vivaui/viva/headless/auto` from a file guarded by `//go:build vivahead`, build with `-tags vivahead`, and start the program with `VIVA_HEADLESS=1` and a throwaway `HOME`. It reads one command per line: `click "Label"`, `type`, `key`, `waitfor`, `shot`, `texts`, `layout`, `tree`, `focus`, `expect`, and `access` for what a screen reader asks of a control. Each reply ends in `ok` or `error`. The full command list is the comment above `Serve` in [`headless/control.go`](https://github.com/Lithe-IDEA/Lithe-viva/blob/main/headless/control.go); do not copy it elsewhere. In Lithe, tests call `headless.Open` directly under `//go:build vivahead` (visual captures add `&& lithevisual`, require `LITHE_VISUAL_OUTPUT_DIR`, and skip when it is unset); see `desktop/internal/workbench/visual_capture_test.go` and [`docs/ci-builds.md`](../../../docs/ci-builds.md).
3. **Read the frame.**
   - `layout` lists text that is clipped, spills or overlaps.
   - `tree` lists every control with its role, identity, name, value and state (`focused`, `disabled`, `covered` ...).
   - `expect` turns a look into a check that fails with what the frame has instead: `expect text "Connected" within 5000`, `expect state id:home/auto checked`, `expect layout clean`, `expect named`. `Session.Expect` takes the same words in a Go test.
   - When a step fails: not found → `tree`; text cut off → `layout`; focus wrong → `focus`; a press does nothing → look for `covered`.
4. **A real window** on each target platform for IME, focus loss, window-manager close, physical keyboard and high-DPI. Say plainly what you did not test. In Lithe, UI changes also need the headless PNG screenshot evidence required by [develop-lithe](../develop-lithe/SKILL.md); component tests do not replace native-window verification.

## 6. Before you finish

- In Lithe, run only the checks for the affected packages, as [develop-lithe](../develop-lithe/references/verification.md) requires: `gofmt` on changed files, `scripts/desktop/desktop-go.sh vet ./internal/<package>`, `scripts/desktop/desktop-go.sh --exec go run github.com/vivaui/viva/cmd/viva vet ./internal/<package>`, and `scripts/desktop/desktop-go.sh test -tags dev ./internal/<package>`. Do not run the full suite locally; Desktop CI does that.
- UI changes also need the headless screenshot evidence and i18n checks from develop-lithe (sections 5 and 11) when visible text or layout changes.
- If the page uses `Memo`, run the test with `ui.MemoCheck(true)` (or `PageConfig.MemoCheck`): it panics where the value misses something the part reads.
- For a painting or input path, report allocations per paint and steady-state time from `go test -bench`; for a linking change, report the stripped binary size before and after.
- State what you verified and what you did not: unit tests, headless `layout`/`expect`, and real-window behaviour are different claims.
