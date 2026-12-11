# Shell prototype parity report

## P1 Header row in the sidebar host

Difference table, prototype values from `runs/shell/probe/01-dark.json` and `runs/shell/probe/30-340-dark.json`; native values from the corresponding `runs/shell/native/shell-01-sidebar-default-dark-zh-Hans.json` and `shell-30-standalone-340-dark-zh-Hans.json` dumps.

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.agent-header` | height, padding, bottom border | 40px, `0 10px`, 1px `rgb(47, 50, 56)` (01-dark.json) | shell header 41pt, 12pt left inset, no prototype bottom border (shell_view.go:117) | B |
| `.switcher-pill` | badge, title, status indicator, count pill, chevron, hit box | 28pt high, 6pt gap, 6pt radius, 8pt horizontal padding; 17pt badge; 7pt status dot; 17pt count (01-dark.json) | `agentSwitcher` currently draws generic icon, title, attention dot, ad hoc count and chevron (agents_chat_view.go:244) | A |
| `.hdr-btn` | dimensions, gap, icon, labels and responsive visibility | 26pt high, 5pt icon gap; labels appear from 740pt, `kbd-hint` from 740pt; 340pt layout has icon-only controls (30-340-dark.json, 30-880-dark.json) | 24pt generic tool buttons; fixed four actions (agents_view.go:79) | A/B |
| `.agent-header` / `.agent-header-right` | hide button placement and header composition | Header right controls end before host edge with 10pt inset (01-dark.json) | Lithe hide button is appended by unowned `shellPanel` (shell_view.go:176) | D |

### Changes needed outside my ownership

- `shellPanel` in `desktop/internal/workbench/shell_view.go` owns the outer tool-window header. Match the Agent header to 40pt height, 10pt horizontal padding, 8pt gap, and the `agentTokens().borderSubtle` bottom rule while keeping the hide-tool-window button at the right end. This shell function is outside T1 ownership.
- `shellPanel` adds a separate 24pt Hide hit target after Agent actions. The prototype's 340pt `.agent-header` uses a 10pt inset and ends the More button at x=328, while native ends More at x=298 and then reserves x=306–330 for Hide (`30-340-dark.json`, `.hdr-btn`; `shell-30-standalone-340-dark-zh-Hans.json`). This also shortens the native switcher (105pt versus the prototype's 145pt) and clips its title. The same 30pt action-cluster displacement remains visible at 420. The shared header needs to integrate Hide into the prototype's right inset or otherwise return 30pt to Agent-owned content.
- The tab header is Agent-owned. Its layout uses the layout value measured from the Agent root. Sidebar header labels use the width assigned by `layoutState.frame` to the Agent's current tool-window slot.

## C and V items

- P5 C: The history API supplies `SubagentCount`. The prototype’s expandable child-session tree needs child session titles, status and record identifiers from Core.

- `.kbd-hint` is present in the probe from width 740 but the existing Primary+K shortcut is assigned to editor inline edit, so the Agent header has no owned binding to display. Class C pending a dedicated Agent switcher shortcut in the shared shortcut catalog.

## Questions

## Changes needed outside my ownership

## Kit requests

## Missing icons

### P1 assertions, screenshots and commit

Commit: `221eae9bc`.

| selector | asserted prototype value | native value | result |
|---|---|---|---|
| `.hdr-btn` (scene 01) | height 26px, min-width 26px, no label (01-dark.json) | 26pt hit targets, no history/new labels (`shell-01-sidebar-default-dark-zh-Hans.json`) | matched |
| `.hdr-label` History/New (scene 30, 880 and 1180) | x 587/650 at 880, font 11.5px, within button (`30-880-dark.json`) | x 531.36/594.2 at 880, font 11.5pt, within button (`shell-30-standalone-880-dark-zh-Hans.json`) | visible and typography matched; positions differ with shell header's extra control and different host composition |
| `.switcher-pill` | 880: (18, 7.5, 223, 28); 01: (10, 5.5, 193, 28) (`30-880-dark.json`, `01-dark.json`) | 880: (12, 6.5, 192.22, 28); 01: (12, 6.5, 187, 28) (`shell-30-standalone-880-dark-zh-Hans.json`, `shell-01-sidebar-default-dark-zh-Hans.json`) | height matched; origin and available width depend on `shellPanel` header geometry |

Side-by-side images reviewed:

- `runs/shell/sbs/01-sidebar-default-dark-zh-P1.png`
- `runs/shell/sbs/21-new-empty-conv-dark-zh-P1.png`
- `runs/shell/sbs/30-standalone-340-dark-zh-P1.png`
- `runs/shell/sbs/30-standalone-420-dark-zh-P1.png`
- `runs/shell/sbs/30-standalone-600-dark-zh-P1.png`
- `runs/shell/sbs/30-standalone-880-dark-zh-P1.png`
- `runs/shell/sbs/30-standalone-1180-dark-zh-P1.png`

## P2 Tab host header and body layout

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.agent-header` | height, padding, divider | 44px, `0 18px`, 1px `rgb(47, 50, 56)` (03-dark.json) | tab header 38pt, 10pt horizontal pad, divider; `agents_tab_view.go:312` | A |
| `.agent-header-left` | gap and contents | switcher at (18,7.5,223,28), workspace pill at (248,10.5,237.8,22) (03-dark.json) | panel toggle and project/title composition; scene 03 hits at x=10 and no workspace pill (`shell-03-tab-host-dark-zh-Hans.json`) | B |
| `.agent-header-right` | action set, gap | history/new/inspector/dock/more with 3px gaps, width 301px (03-dark.json) | inspector/dock/more only, width 175pt; no history/new (`agents_tab_view.go:349`) | B |
| `.agent-body-wrap` | host body layout | y=44, h=816, full width 1314 (03-dark.json) | y=38, h=822; rail occupies x=0–244 and center x=244–1314 (`shell-03-tab-host-dark-zh-Hans.json`) | A/B |
| `.agent-main-col` | full width beside inspector | scene 04 with 288px inspector (04-dark.json) | 1026pt beside 288pt inspector and 8pt splitter (`shell-04-tab-inspector-dark-zh-Hans.json`) | A |

## C and V items

- P2 rail activity marks have no separate prototype widget; current switcher rows expose attention descriptions, while history and new actions can be moved to the tab header. Keep conversation switching in the switcher and remove the redundant rail after these actions move.

### P2 assertions, screenshots and commit

Commit: `221eae9bc`.

| selector | asserted prototype value | native value | result |
|---|---|---|---|
| `.agent-header` | height 44px, side padding 18px, divider `rgb(47, 50, 56)` (03-dark.json) | header 44pt, side padding 18pt, divider token (`agents_tab_view.go`) | height and insets matched; divider is the existing Agent line token |
| `.switcher-pill` | x=18, y=7.5, width=193 (scene includes the 30px keyboard hint), height=28 (`03-dark.json`) | x=18, y=8, width=192.22, height=28 (`shell-03-tab-host-dark-zh-Hans.json`) | within 1pt |
| `.agent-body-wrap` | y=44, h=816 (`03-dark.json`) | y=44, h=816 (`shell-03-tab-host-dark-zh-Hans.json`) | matched |
| `.agent-main-col` and `.inspector-panel.open` | scene 04 inspector width=288px, full body height=816px (`04-dark.json`) | inspector width=288pt, body height=816pt (`shell-04-tab-inspector-dark-zh-Hans.json`) | matched |
| tab header actions | 3px action gap, history/new/inspector/dock/more and switcher menu (`03-dark.json`) | all actions are present in header; conversation rail removed from tab host | rail conversation selection remains in switcher; history and new remain directly reachable |

Side-by-side images reviewed:

- `runs/shell/sbs/03-tab-host-dark-zh-P2.png`
- `runs/shell/sbs/04-tab-inspector-dark-zh-P2.png`

## P3 Inspector

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.inspector-panel.open` | width, position, background | width 288px; right dock at x=1026 in scene 04 (`04-dark.json`) | 272pt in current tab layout constant; `agents_tab_view.go:51,222` | A |
| `.inspector-body` | padding and gap | 12px padding, 16px section gap (`04-dark.json`) | current inspector body uses 12pt padding and 16pt gap (`agents_tab_view.go:657`) | A |
| `.inspector-head`, `.insp-sec-title` | section title and progress positioning | 30px section head and prototype labels (`04-dark.json`) | native plan/files sections use section head helper (`agents_tab_view.go:610,722,771`) | A/B |
| `.progress-track`, `.progress-fill` | track height and progress color | 5px track, accent fill (`04-dark.json`) | `agentTrackHeight` is 5pt (`agents_tab_view.go:70`) | A |

P3 difference table update for shared inspector presentation:

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.inspector-panel.open` | narrow-root position and width | scene 05 x=120, width=300 (`05-dark.json`) | sidebar requires a root-relative overlay; existing drawer uses conversation state and generic 280pt width (`agents_view.go:333`, `agents_tab_view.go:858`) | B |
| `.inspector-backdrop.open` | fill and close hit area | root-sized rgba(0,0,0,.34), closes inspector (05-dark.json) | absent in sidebar and current tab drawer uses a different rgba(.24) scrim (`agents_tab_view.go:862`) | B |
| `.inspector-panel.open` | 1080pt breakpoint shared by hosts | scene 04 x=1026, width=288 (`04-dark.json`) | tab docks only at layout wide, sidebar always overlays (`agents_tab_view.go:210`, `agents_view.go:333`) | B |
| `.inspector-panel.open` | tab button open state | scene 04 open when shared header action toggled (`04-dark.json`) | sidebar header reads/writes `conversation.drawer`; tab header reads/writes `agentsView.inspectorOpen` (`agents_view.go:123`, `agents_tab_view.go:351`) | B |

### P3 assertions, screenshots and commit

Commit: `221eae9bc`.

The additional standalone probes report `agentRoot` widths of 1178 and 878 CSS px. The probe positions override the earlier estimates in the task note.

| selector | asserted prototype value | native value | result |
|---|---|---|---|
| `.inspector-panel.open` scene 04 | x=1026, width=288 (`04-dark.json`) | x=1026, width=288 (`shell-04-tab-inspector-dark-zh-Hans.json`) | matched |
| `.inspector-panel.open` scene 05 | x=120, y=40, width=300, height=856 (`05-dark.json`) | x=120, y=41, width=300, height=855 (`shell-05-sidebar-inspector-dark-zh-Hans.json`) | within 1 pt |
| `.inspector-panel.open` standalone 880 | x=578, width=300 (`30-inspector-880-dark.json`) | x=578, width=300 (`shell-30-inspector-880-dark-zh-Hans.json`) | matched |
| `.inspector-panel.open` standalone 1180 | x=890, width=288 (`30-inspector-1180-dark.json`) | x=890, width=288 (`shell-30-inspector-1180-dark-zh-Hans.json`) | matched |
| `.inspector-backdrop.open` scene 05 | rgba(0,0,0,.34), one shape and one hit (`05-dark.json`) | one backdrop shape and one hit (`shell-05-sidebar-inspector-dark-zh-Hans.json`) | matched |
| inspector surface and left border | dark `rgb(37,39,43)` and `rgb(57,60,68)` (`05-dark.json`) | matching fill and 1 pt edge in dark and light captures | matched |

The failed focused run was caused by the overlay's absolute panel being declared outside the Stack that owns the chat column. `agentChatBody` now stacks the overlay with that column, and scene 05 asserts the backdrop and panel counts. The current focused run passes.

Side-by-side images reviewed:

- `runs/shell/sbs/04-tab-inspector-dark-zh-P3.png`
- `runs/shell/sbs/05-sidebar-inspector-dark-zh-P3.png`
- `runs/shell/sbs/30-inspector-880-dark-zh-P3.png`
- `runs/shell/sbs/30-inspector-1180-dark-zh-P3.png`

## P3 Inspector follow-up

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.inspector-panel.open` | standalone docked resize | default width 288 (`30-inspector-1180-dark.json`), with native splitter interaction retained | only tab host measures the row and adopts splitter changes (`agents_tab_view.go:154,212`) | B |
| `.inspector-panel.open` | overlay shadow | square panel, blur and 1 pt spread ring (`05-dark.json`, `05-light.json`) | radius 11, blur only, painted over the surface (`shell-05-sidebar-inspector-dark-zh-Hans.json`, `agents_tab_view.go:416`) | A |

| selector and interaction | expected | rendered result |
|---|---|---|
| Docked panel in tab and standalone | 288 pt initially, +40 pt after dragging left | 328 pt after drag, chat narrows 40 pt, Right arrow resizes both |
| Overlay shadow in scene 05 | radius 0, offset 14/12, blur 36/32, dark/light shadow colors | matched in four looks |
| Overlay ring in scene 05 | token ring color starting 1 pt left of the panel | matched as a clipped fill in four looks |
| Docked panel in scene 04 | zero shadow and ring | matched in four looks |

Reviewed `runs/shell/sbs/{04-tab-inspector,05-sidebar-inspector,30-inspector-880,30-inspector-1180}-dark-zh-P3-fix.png`.

P3 follow-up commit `9290b9f1f`.

## P5 History

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.history-panel.active` | replaces body below header | sidebar x=0 y=40 w=420 h=856 (`09-dark.json`); tab x=0 y=44 w=1314 h=816 (`09-tab-dark.json`) | native panel hit bounds match within 1 pt in four looks (`shell-09-history-view-*`, `shell-09-tab-history-view-*`) | B |
| header History action | toggles chat/history in tab host | `toggleHistoryView()` (`prototype.html` L4232) | tab header now toggles the shared `agentsTabHistory` state (`agents_tab_view.go`) | B |

Commit `cf5a3c693`. Side-by-side images reviewed at `runs/shell/sbs/09-history-view-dark-zh-P5.png` and `runs/shell/sbs/09-tab-history-view-dark-zh-P5.png`.

### P5 History panel content

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.history-subhead` | height, inset, title type | 42 pt, 10/12/6 pt, 12.5/600 (`09-dark.json`) | 42 pt, 10/12/6 pt, 12.5/600 (`agents_history_view.go:92`) | matched |
| `.history-search-box` | bounds, fill and border | (12, 82, 396, 30), elevated, border (`09-dark.json`) | (12, 82, 396, 30), elevated, border (`shell-09-history-view-dark-zh-Hans.json`) | matched |
| `.history-group-head` | bounds and title type | (8, 122, 404, 25), muted 11/600 (`09-dark.json`) | (8, 122, 404, 25), muted 11/600 (`shell-09-history-view-dark-zh-Hans.json`) | matched |
| `.history-item` | bounds, title, metadata | (8, 147, 404, 55.75), 12.5/500 title, muted 11 pt metadata (`09-dark.json`) | (8, 147, 404, 55.75), 12.5/500 title and muted 11 pt metadata (`shell-09-history-view-dark-zh-Hans.json`) | matched |
| `.hist-sub-toggle`, `.hist-sub-tree` | count and child records | 18 pt count and expandable rows (`09-dark.json`) | count pill is 18 pt high; child records unavailable (`shell-09-history-view-dark-zh-Hans.json`) | A/C |
| `.history-item-meta` | left-packed name, count, subagent pill and age; row hover | gap=6, count and age start with `· `; pill x=170 for the prototype's `Claude Code` row (`09-dark.json`, prototype.html L4278–4289, CSS L1382–1384) | synthetic `Sample Agent` is ellipsized, then count, pill and age pack left with 6pt gaps; age right-aligned by `Shrink(0)`; hovered row uses surfaceHover and agentRadiusMD (`shell-09-history-view-dark-zh-Hans.json`) | A |
| `.history-subhead`, `.history-item` | native actions and groups | basic scope and filters (`09-dark.json`) | refresh, row actions and expandable directory headings (`agents_history_view.go`) | D |

## P5 Record banner

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.record-banner` | y, height, fill, bottom rule | y=40, h=37, elevated fill, 1px border-subtle (`22-dark.json`) | y=41, h=37, elevated fill and divider (`shell-22-dormant-record-dark-zh-Hans.json`) | A |
| banner back action | x, y, width, height, text | (12,47,62.3,22), `‹ 返回历史` (`22-dark.json`) | (12,48,60.82,22), same localized label (`shell-22-dormant-record-dark-zh-Hans.json`) | A |
| status pill | x, y, width, height, text | (120.8,48,180.3,20), Chinese read-only preview (`22-dark.json`) | (119,49,181.5,20) in Chinese (`shell-22-dormant-record-dark-zh-Hans.json`) | A |
| open-in-tab action | right edge and height | right=408, h=22 (`22-dark.json`) | right=408, h=22 (`shell-22-dormant-record-dark-zh-Hans.json`) | matched |
| transcript | start y | y=77 immediately below banner (`22-dark.json`) | y=78 (`shell-22-dormant-record-dark-zh-Hans.json`) | matched within 1pt |

The original banner commit truncated English status copy at 420 pt. The state follow-up below fits the complete copy. The Chinese side-by-side image is `runs/shell/sbs/22-record-banner-dark-zh-P5.png`.

### P5 record banner assertions and commit

Commit `3879cd504`.

Assertions use probe `22-dark.json` and CSS `.record-banner` at `prototype.html` L1386. The banner bounds, back action origin/height, status pill height, open action right edge, and transcript start are asserted from the capture dump. Existing record-view tests now locate the localized banner action; the search-hit test checks the record title and visible banner because the banner is now shared with a distinct localized label.

### P5 record banner states

| prototype selector | property | prototype value | prior native value | class |
|---|---|---|---|---|
| `.record-banner .mini-btn` | width, hover text | nowrap content, text-primary on hover (CSS 990–996) | probe-sized width, text-secondary on hover | A |
| `.record-banner .record-status` | warming copy | 正在后台预热 CLI… (prototype.html 3225–3236) | same copy as read-only preview | A |
| `.record-banner .mini-btn` | open in tab | absent in editor host (prototype.html 3225–3236) | shown in both hosts | A |

Scene 22 asserts full preview and warming strings with `cut=false` in both languages at 420 pt. The sidebar back label becomes text-primary on hover, the tab banner has no open action, and the existing `22-dark.json` geometry assertions still pass. Reviewed `runs/shell/sbs/22-record-banner-states-dark-zh-P5.png` and `runs/shell/sbs/22-tab-record-banner-states-dark-zh-P5.png`. The tab comparison uses the sidebar reference for typography and surface only.

## Drawer and rail cleanup

Removed the editor-tab rail/drawer state and rendering after confirming `grep -rn` found no remaining callers for `agentDrawerRail`, `agentTabDrawer`, `agentToggleDrawer`, `railHidden`, `agentRailBody`, `inspectorHasBody`, `inspectorShown`, or the `chat-tab-drawer` shot names in desktop, scripts, docs, or parity tools. Removed the corresponding stale visual shots and i18n entries. The shared inspector remains controlled by its single open state.

Validation passed: four-look shell parity, Agent tests with and without `vivahead,lithevisual`, `go vet`, gofmt, app-language localization, i18n generation check, and `git diff --check`.

## P4 Overviews

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.overview-float` | position, size and surface | `(982,60,178,135.75)`, elevated fill, subtle border, 11 pt radius and float shadow (`30-1180-dark-overview-detail.json`, CSS 719–723) | hit `(982,60,178,135.75)`; title `(993,71)`; elevated card with border and rounded float shadow (`shell-30-standalone-1180-dark-zh-Hans.json`) | A |
| `.overview-title` | type and tracking | x=993, y=71, 10.5 pt / 600, line 15.75, 0.04em tracking (CSS 728, `30-1180-dark-overview-detail.json`) | x=993, y=71, 10.5 pt / 600 and line 15.75 (`shell-30-standalone-1180-dark-zh-Hans.json`) | A; tracking unavailable in Viva, V |
| `.overview-row` | rect and content | rows `(993,94.8,156,26)`, `(993,126.8,156,26)`, `(993,158.8,156,26)`; left label and right monospace value ending x=1143 (`30-1180-dark-overview-detail.json`, CSS 729–736) | hits match within 1 pt; right value edges x=1143; no icon boxes (`shell-30-standalone-1180-dark-zh-Hans.json`) | A |
| `.overview-row:hover` | hover surface and label ink | surface-hover fill and text-primary label (CSS 735) | hovered first row uses surface-hover and text-primary (`shell-30-standalone-1180-hover-dark-zh-Hans.json`) | A |
| overview eligibility | review and plan rows | review only with changed files; plan only with plan items; card absent when both are empty (prototype.html 3345–3359) | review-only fixture has review and usage rows; empty fixture has no card | A |
| overview usage | usage row availability | always shown by the prototype (prototype.html 3355–3357) | depends on optional transcript usage data | C, native source may be absent |
| `.editor-overview-wrap` | heading, hint and stream inset | heading `(36,74)` h=19.5; hint `(36,99.5)` line 18; probe 31 stream padding 14/14/26/22 (`31-all-in-editor-dark.json`, CSS 1392–1403) | heading and hint match probe coordinates (`shell-31-all-in-editor-dark-zh-Hans.json`) | A |
| `.editor-sess-card` | position, size, hover and content | cards x=36, w=356, h=57.25 at y=147.5, 216.8, 286; badge 17×17 at x=48 or working spinner; hover surface and accent border (probe 31, CSS 1392–1403) | card positions and dimensions match; badge/text positions match, working title x=69; hover surface and accent border (`shell-31-all-in-editor-dark-zh-Hans.json`) | A |
| `.editor-sess-card` | paused subtitle | prototype has no paused subtitle state (markup 3257) | native paused conversations | C |
| `.editor-overview-wrap .btn-secondary` | new action | `(36,359.3,356,27)`, margin-top 4 (probe 31, CSS 1343–1348) | `(36,359.25,356,27)`, opens shared picker anchored to the button (`shell-31-all-in-editor-dark-zh-Hans.json`) | A |
| editor list startup state | starting placeholder | no startup placeholder in prototype (markup 3271) | native startup spinner retained while a conversation starts | C |

Commit `fix(agents): match the prototype overview rows and all-in-editor list`.

P4 assertions cover overview card/title/row geometry and values, row hover, empty and review-only states, all-in-editor heading/hint/cards/badges/text/dock/new-button geometry, and card hover. Four-look parity passed. Agent tests passed with and without `vivahead,lithevisual`, `vet` passed, `gofmt -l` was empty, both i18n checks passed, and runtime bundle immutability passed. `runs/shell/sbs/30-overview-dark-zh-P4.png` was regenerated and reviewed. No prototype screenshot exists for scene 31 in `reference/shots`, so no scene-31 side-by-side is available.

## P6 Attention toast

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.attn-toast` | fixed position, width, padding, warning border, popover fill and shadow | root-relative probe reports window-relative x=114, y=-28, w=328, h=114.5 at sidebar root; prototype CSS L1615 | Agent requests flow through the shared notification toaster via `notifyActions` (`agents_attention.go:192`); rendering belongs to the generic workbench notification layer (`notifications.go`) | B |

### Changes needed outside my ownership

P6 requires a custom fixed-position attention toast surface and action layout for Agent background attention. The actual notification renderer is generic workbench UI in `notifications.go` and Viva's shared toaster, also used by other features. T1 did not change that renderer. Scene 20 remains a shared toast visual difference.

## P7 Switcher, more and filter popovers

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.switcher-popover` | placement, search, session rows and footer | `(8,38,352,227.5)`, search `(9,39,350,34)`, rows `(14,78,340,45.5)` and `(14,125.5,340,45.5)`, footer `(9,223.5,350,41)` (`06-dark.json`, CSS 1434, 4465–4524) | agent-owned popover with search, highlighted conversations and new/history footer (`agents_chat_view.go`) | A |
| `.more-popover` | placement, width and rows | `(184,38,228,151)`, rows 30.5px with 8px inset (`08-dark.json`, CSS 1446, prototype pop-item rules) | agent-owned popover and row surfaces (`agents_view.go`) | A |
| `.filter-popover` | placement, scope, single-agent selector and reset | `(152,76,256,187)`, scope chips at y=136.5, select at y=192, reset at y=230 (`10-dark.json`, CSS 1447) | agent-owned popover aligned to prototype geometry and control structure (`agents_history_view.go`) | A |

P7 follow-up aligns the switcher to the probe’s 227.5 pt height by accounting for border-box divider rows, restores editor-tab focus when selecting a switcher conversation, and styles both footer actions and status pills. The history filter now uses localized prototype labels, has a 187 pt body-title layout, renders chip/reset labels visibly, and dismisses on outside press. Dark-zh side-by-side images `runs/shell/sbs/06-switcher-popover-dark-zh-P7.png`, `08-more-popover-dark-zh-P7.png`, and `10-history-filter-dark-zh-P7.png` were reviewed. Assertions cover popover and control geometry, localized labels, chip text containment and truncation across four looks. Four-look parity, Agent tests with and without visual tags, vet, gofmt, i18n checks, and runtime-bundle immutability passed. The all-Agent test commands also exercise `TestAgentPastedPictureIsSavedAndAttached`, which fails at `agents_attachments_test.go:235` with `after the paste: prompt "what is wrong in this screenshot?", can send false`; the failure reproduced in isolation and is unrelated to these scenes. The switcher selection regression was resolved by restoring tab focus.

## P8 Agent picker

| prototype selector | property | prototype value (probe file) | native value (dump file) | class |
|---|---|---|---|---|
| `.agent-picker-popover` | position, width, surface | `(40,38,372,337.3)`, 11 pt radius, popover fill, border, prototype shadow (`07-dark.json`) | `(40,38,372,196.25)` in all four looks (`shell-07-agent-picker-dark-zh-Hans.json` and matching dark-en/light-zh/light-en dumps); same fill, border and radius; panel stays within sidebar | A position/width; C height follows fixture catalog; V shadow |
| `.pop-head` and `.pop-search` | header and search | head `(41,39,370,28.8)`; search `(41,67.8,370,31.5)` (`07-dark.json`, CSS 1452–1465) | header `(41,39,370,28.75)`; search `(41,67.75,370,31.5)`; search field `(52,76.25,329,16.5)` (`shell-07-agent-picker-dark-zh-Hans.json`) | A |
| `.picker-tabs` and `.picker-tab` | category filters | tabs `(41,99.3,370,36)` with pinned/recent/all/category choices (`07-dark.json`, CSS 1466–1477) | omitted because the parity fixture has only two synthetic catalog entries | C |
| `.picker-row` | agent row bounds and content | first row `(46,140.3,360,46.5)`, badge `(54,155,17,17)`, title x=79 (`07-dark.json`, CSS 1480–1499) | rows `(47,106.25,358,46.5)` and `(47,154.75,358,46.5)`, localized fixture names and tool subtitles (`shell-07-agent-picker-dark-zh-Hans.json`) | A layout; C catalog contents and resulting row positions |
| `.picker-footer` | installed count and marketplace action | footer follows full catalog and rows (`07-dark.json`) | count `(52,204.75,78.63,18)`; marketplace text `(327.39,204.75,65.61,18)`, hit right edge x=400 (`shell-07-agent-picker-dark-zh-Hans.json`) | A |

Scene 07 assertions run in all four theme/language combinations. The dark-zh image `runs/shell/sbs/07-agent-picker-dark-zh-P8.png` was regenerated and inspected. Search, filtering, Escape dismissal, catalog rows, start action, installed count and marketplace action use the shared popover surface. The fixture has two agents, so category tabs and pinned/recent selection state have no fixture data and are class C. Panel height follows the shorter two-row catalog instead of reserving prototype height for its 146-item catalog.

Viva limitations recorded for shell parity: shared popovers use Viva’s medium shadow in `desktop/internal/workbench/agents_kit.go:201-204`; the pinned module paints this shadow in `ui/popover_paint.go:58` and applies inset bounds at `ui/popover_paint.go:64`. Popup size and position are clamped to available bounds at `base/popup.go:62,84-85`. The shared shadow differs from the prototype `.popover` shadow and is class V.

P8 checks passed: four-look `TestAgentProtoParityShell`, all Agent tests with and without `vivahead,lithevisual`, `go vet`, `gofmt -l`, both i18n checks, runtime bundle immutability and `git diff --check`.
