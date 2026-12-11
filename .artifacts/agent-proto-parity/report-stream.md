# Stream phase 2 report

## P1 Stream container

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.agent-stream` | padding top/right/bottom/left | 14/14/26/22 px (`probe/30-standalone-340-dark-stream.json`) | 18/12/36/12 pt plus row edge pads (`agents_chat_view.go:379`) | A |
| `.stream-inner` | turn gap | 18px at narrow/medium, 20px at wide (`probe/30-standalone-340-dark-stream.json`, `probe/03-tab-host-dark-stream.json`) | Native rows add 6pt vertical padding each, with no stream gap (`agents_chat_view.go:386`) | A |
| `.stream-inner` | max width | 820px at 740px container, 840px at 1080px (`probe/30-standalone-880-dark-stream.json`, `probe/03-tab-host-dark-stream.json`) | 720pt/740pt constants with asymmetric gutters (`agents_tab_view.go:67-81`) | A |
| `.agent-stream` | medium padding | 16/20/26/28 px (`probe/30-standalone-600-dark-stream.json`) | 18/12/36/12 pt plus row edge pads (`agents_chat_view.go:379`) | A |
| `.agent-stream` | wide padding | 22/32/30/36 px (`probe/03-tab-host-dark-stream.json`) | 18/12/36/12 pt plus row edge pads (`agents_chat_view.go:379`) | A |

## C and V items

## Changes needed outside my ownership


## Questions

Fixed in 11b7e33f1: padding outside max width, relative insets, symmetric turn gap. Root layout now reaches standalone and record hosts. Scene 22 probe has `.stream-inner` width 384 at the 420 px root.

Fixed in 6d2777037: native reserves 7 pt only while the transcript list overflows, based on its own scroll state. A bounded regression test covers fit, overflow and return to fit. Scene 18 width follows its native scroll state until later slices bring its content height in line with the prototype.

| probe selector | probe value | asserted native value |
|---|---|---|
| `.stream-inner`, scene 03 | x=235.5, w=840 | rendered first user region and prose start, width; dark/light and zh/en |
| `.stream-inner`, scene 30 widths 340/420/600/880/1180 | x/w=22/295, 22/375, 28/543, 36/803, 167.5/840 | rendered region x and width |
| section gap, scenes 03 and 30 | 20/18/18/18/20/20 | gap between first turn footer and next user region |
| `.stream-inner`, scene 22 dormant record | x=22, w=384 | rendered list viewport minus 22/14 px stream padding |

| probe value | asserted native value |
|---|---|
| `.agent-stream` at 340px padding 14/14/26/22 | `agentStreamSpacing(agentLayoutNarrow)` = 14/14/26/22 |
| `.agent-stream` at 600px padding 16/20/26/28 | `agentStreamSpacing(agentLayoutMedium)` = 16/20/26/28 |
| `.stream-inner` in scene 03 max-width 820, margin auto, gap 20 | `agentStreamBounds(agentLayoutTab)` = 820 with centered container; stream gap 20 |
| `.stream-inner` at 1180px max-width 840, margin auto, gap 20 | `agentStreamBounds(agentLayoutWide)` = 840 with centered container; stream gap 20 |
| `.stream-inner>section` gap 12 within turn at 340px | row vertical spacing is 12pt within a turn |

Side-by-side images regenerated after correction: `runs/stream/sbs/18-conv-questions-dark-zh-P1.png`, `runs/stream/sbs/19-conv-queue-working-dark-zh-P1.png`. Both were visually inspected.

Validation: visual parity scenes, Agent tests with and without visual tags, vet, and gofmt passed. Visual review confirms the container positions. Other differences visible in the captures belong to later slices.


## P1 scrollbar gutter correction

Commit `6d2777037`. The transcript uses its own list scroll state to reserve 7 pt only while content overflows. A headless regression test covers fitting, overflowing and replacing tall content with short content. Native scene 18 currently fits in its viewport, so its width is 384; after P5, recheck for overflow and 377 width.

| probe selector | probe value | asserted native value |
|---|---|---|
| `.stream-inner`, 18 | x=22, w=377 while overflowing (`18-conv-questions-{dark,light}-stream.json`) | x=22, w=384 while native scene currently fits, with width selected from `streamGutter` |
| `.stream-inner`, 19 | x=22, w=384 (`19-conv-queue-working-{dark,light}-stream.json`) | x=22, w=384 |

Side-by-side images: `runs/stream/sbs/18-conv-questions-dark-zh-P1.png`, `runs/stream/sbs/19-conv-queue-working-dark-zh-P1.png`.
Validation passed for targeted parity scenes, gutter transition regression, Agent tests with and without visual tags, vet and gofmt.

## P2 User turn

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.turn-user-wrap`, `.turn-user` | first bubble geometry | x=67.2, y=54, w=331.8, h=60.5 (`01-sidebar-default-dark-stream.json`) | x=67.24, y=55, w=331.76, h=60.56 (`native/stream-01-sidebar-default-dark-zh-Hans.json`) | A |
| `.turn-user` | padding, gap, border, fill, radius and line height | 9px 12px, gap 7px, 1px `rgb(47, 50, 56)`, `rgb(49, 52, 59)`, radii 12/12/4/12, 19.5px (`01-sidebar-default-dark-stream.json`) | 9×12, 7, 1px token border and fill, radius 12, text 13px/20.28 (`agents_chat_view.go`) | A |
| `.turn-user` | tab host width and text position | x=672.2, w=403.3; text x=685.2 (`03-tab-host-dark-stream.json`) | rendered tab bubble and text asserted in four looks | A |
| `.turn-user:hover` | border color | `rgb(57, 60, 68)` (`01-sidebar-default-dark-stream.json`, prototype.html:746) | token `border`, asserted after pointer move | A |
| `.turn-user-foot`, `.foot-action` | flow, reveal, geometry and copy hover look | x=308.1 y=118.5 w=90.9 h=22; action x=308.1 w=56 (`01-sidebar-default-dark-stream.json`, prototype.html:778–782, 1063–1068) | in-flow 22 pt row revealed by prompt row state; click copies prompt | A |
| `.turn-user` | theme colors | dark border/fill/text `rgb(47, 50, 56)` / `rgb(49, 52, 59)` / `rgb(225, 227, 232)`; light values in light probe | rendered theme assertions use Agent tokens | A |

P2 commit 1 (`1259230ce`): bubble and footer geometry, hover border and footer reveal are asserted in scenes 01 and 03 across four looks. Scene 01 captures use a fixed prompt turn start time of 14:18. Prompt time for turns loaded from history needs a send time on `agents.Entry` (class C). Viva `base/box.go` exposes only one `Radius(float32)`, so per-corner radius 12/12/4/12 on the user bubble needs a Viva fork feature; native uses 12 on all corners (class V). The text-selection test passes with bubble hover following the outer row, which also changes the bubble border while the pointer is on its footer (class B).

## Changes needed outside my ownership



Commit `75eed5e17` established the first bubble styling.


P2 commit 2 (`17f60a7e7`): sent mention attachment spans keep their file links and use the Markdown `Mono` style. The native scene 01 mention color is the accent text token. Pinned Viva `markdown.Span` has only `Text`, `Style`, `Link` and `Image`, with `Style` supporting bold, italic, strike and mono; it cannot draw the prototype chip fill, radius or padding (class V). Sent prompts carry no skill ranges from Core, so `$check-changes` remains plain (class C).

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.turn-user-text .inline-mention` | color and monospace | accentText, mono, x=97.9 y=514.2 w=237.7 h=17.9 (`01-sidebar-default-dark-stream.json`) | accentText and mono span asserted in scene 01, geometry impacted by platform font and layout (`agents_inline_attachments.go`) | A |

C and V items for P2: per-corner radius 12/12/4/12 on the user bubble needs a Viva fork feature; native uses 12 on all corners (V). Bubble border also changes while the pointer is on the footer under it (B). Prompt time for turns loaded from history needs a send time on `agents.Entry` (C). Inline chip fill, radius and padding in sent prompts need per-span decoration in the Viva markdown view (V). Sent prompts carry no skill ranges (C).

Side-by-side images: `runs/stream/sbs/01-user-turn-dark-zh-P2-rest.png`, `runs/stream/sbs/03-user-turn-dark-zh-P2-rest.png`, `runs/stream/sbs/01-user-turn-dark-zh-P2.png`, `runs/stream/sbs/03-user-turn-dark-zh-P2.png`.


P2 footer correction (`4ada53cd7`): `agentUserRow` now sizes the footer, copy button and timestamp from their contents, leaving the prototype's 4 pt column gap to place the footer in both hosts. Scene 01 and 03 assertions compare bubble height (60.5 and 40.3 pt), footer y against the bubble bottom + 4, label padding, gap and right alignment. English verifies the copy label is not clipped, zh verifies its 56 pt button width. The radius uses `agentUserBubbleRadius`; Viva's single-radius limitation remains the V item above.

| probe selector | probe value | assertion |
|---|---|---|
| `.turn-user`, scene 01 | x=67.2, y=54, w=331.8, h=60.5 (`01-sidebar-default-dark-stream.json`) | bubble rect and footer bottom gap asserted |
| `.turn-user-foot`, scene 01 | x=308.1, y=118.5, w=90.9, h=22 | footer right edge, y, content gap and button asserted |
| `.turn-user`, scene 03 | x=672.2, y=66, w=403.3, h=40.3 (`03-tab-host-dark-stream.json`) | bubble rect and footer bottom gap asserted |
| `.turn-user-foot`, scene 03 | x=984.6, y=110.3, w=90.9, h=22 | footer right edge, y, content gap and button asserted |



## P3 Assistant turn, worked row and thought

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.worked-header` | left overhang and content-sized hit/background | x=15, y=152.5, w=384, h=40.5 with padding 4px 7px and margin-left -7px (`01-sidebar-default-dark-stream.json`, prototype.html:789–793) | content-sized heading in a `-7` inset row. The native snapshot reports x=15 and h=40.5 (`agentTranscriptView`, `agentWorkedRow`) | A |

| `.worked-title`, `.worked-sub` | text color and line box | x=22, y=156.5, 74.5×16.5 and x=22, y=174, 88×15 (`01-sidebar-default-dark-stream.json`) | x=22, y=156.56 and y=174.06, with matching line heights and semantic text tokens (`agentWorkedRow`) | A |
| `.thought-row`, `.thought-trigger`, `.thought-body` | trigger geometry, expanded card and purple icon | scene 41 trigger x=27.5 y=687.8 w=89.5 h=22.5; body x=33.5 y=714.3 w=365.5 h=111 (`41-sidebar-thought-open-dark-stream.json`), CSS 810–823 | trigger x/size and expanded body geometry/styles are asserted against scene 41 probe values, with y anchored to the rendered trigger | A |
| `.turn-assistant`, `.worked-rail` | spacing and rule | prose gap 9, rail item gap 6; rule x=22, 1.5px wide, y=687.8–1623.9 (`01-sidebar-default-dark-stream.json`, prototype.html:801–803) | named gap constants and per-row rule segments; current capture starts the thought rail at y=674.0 in scene 01 and y=674.0 in scene 41 | A |

P3 commit `fbb6362c0`: content-sized worked heading and prototype rail spacing are implemented. Probe-backed assertions cover the worked heading x/height and title/summary x/y across all four looks. Earlier captures exposed a one-point title offset caused by centered row items. The heading now vertically centers its title line while preserving the 40.5 pt block. Default prototype probes fold the thought trigger, while the native fixture opens it, so thought detail geometry is left for follow-up comparison when a matching open probe exists.

Side-by-side images: `runs/stream/sbs/01-worked-dark-zh-P3.png`, `runs/stream/sbs/19-conv-queue-working-dark-zh-P3.png`.

## P4 Steps, file pills and command card

| prototype selector | property | prototype value (probe file) | previous native value | class |
|---|---|---|---|---|
| `.step-line` | height and gap | 24 pt minimum and gap 6 (`19-conv-queue-working-dark-stream.json`) | 22 pt height and gap 7 (`agentToolView`) | A |
| `.file-pill` | height, gap, padding, surface and border | 22 pt, gap 5, padding 0/7, surface and subtle border (`19-conv-queue-working-{dark,light}-stream.json`) | 24 pt, gap 6, padding 0/8, no border (`agentFilePill`) | A |
| `.cmd-exec-card` | surface, border and radius | elevated, border, radius-md (`prototype.html:850–853`) | surface, custom radius and a second inset from padding (`agentStepCard`) | A |

Viva limitation, P5: `components/markdown.go:1929` sizes inline-code backgrounds to `font size × 1.5` (18 pt at 12 pt code), while the probe's line box is 19.5 px. The renderer does not expose inline-code padding, border or height as style options. Fenced code wraps at the Markdown view width and uses fixed 10 pt horizontal / 8 pt vertical padding, while `.code-snippet pre` requires unwrapped horizontal scrolling, 11 pt horizontal / 9 pt vertical padding and 11.5 pt code (`prototype.html:953–957`). Record these as V items for a Viva Markdown API change.

P4 commit `aed985bfc`: step rows match the 24 pt minimum and 6 pt gap; file pills match their 22 pt height, 5 pt gap, padding, surface, border, radius, font and color. The command card uses the prototype elevated surface and border, with the redundant inner pad removed. Scene 19 assertions cover the file pill across all four looks.

## P5 Prose and code

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.assistant-prose p` | font and line height | 13 px / 21.06 px; first paragraph x=22, y=202, w=377 (`01-sidebar-default-dark-stream.json`) | 13 pt / 21.06 pt, asserted at the same x/y (`agents_markdown.go`) | A |
| `.assistant-prose .inline-code` | fill and decoration | surface fill, 11.7 px mono, 1 px vertical and 5 px horizontal padding, radius 4 (`prototype.html:942–946`) | surface fill; Viva uses fixed 1.5× glyph height and owns padding/radius (`agents_markdown.go`) | V |
| `.code-snippet` | card position, fill and border | x=22, y=316.3, w=377, h=95.9 (`01-sidebar-default-dark-stream.json`) | position, width and theme fill/border asserted; fenced lines wrap to a shorter card in Viva (`components/markdown.go`) | V |

P5 validation passed: all four-look parity scenes, Agent tests with and without visual tags, vet, gofmt and both i18n checks. Scene 18 still fits natively. Its list viewport is 686 pt tall and its content extent is 358.6 pt, so it has no native scrollbar gutter and remains 384 pt wide. The prototype content is 393.4 pt, still below that viewport. The 34.8 pt content-height difference comes from the prototype question interaction/card rows absent from the native question fixture, after the user prompt row. P9 owns those scene-specific streams.

Side-by-side image: `runs/stream/sbs/01-prose-dark-zh-P5.png`, visually inspected.


P3 correction commits `115972178` and `a93fbb8cd` (`fix(agents): align scene 01 offset and scene 41 rail assertions`). The follow-up uses the explicitly permitted -1 pt worked-heading nudge for the measured 1.06 pt excess in the user-wrap-to-assistant spacing. The fixture leaves thoughts folded by default and opens turn 2 by its entry serial only in scene 41. Scene 01 rail continuity is checked after scrolling turn 2 into view. Scene 41 uses the 896 pt overflowing viewport and asserts the thought body and rail relative to the trigger. Footer visibility is checked against captured pixels at rest and after hover.

P3 measured follow-up: the original `p3-final7` capture was taken before the trigger-relative assertions and overflowing viewport fix. The current four-look parity run passes with scene 01 rail assertions performed after scrolling turn 2 into view and scene 41 using the 896 pt viewport. Scene 41 absolute Y follows the rows currently present on this branch because turn footer and diff/changed-files rows belong to T4.

P3 follow-up validation: four-look `TestAgentStreamPrototypeParity` passes. Agent tests pass with and without `vivahead,lithevisual`; vet, gofmt, `generate-i18n.mjs --check`, app-language localization, and runtime bundle immutability checks pass. In scene 41, the measured native trigger is y=674.16 due to stream rows that T4 owns in P6/P8. The test checks body y as trigger y + 22.5 + 4, body width 365.5, height 111, paragraph y as body y + 9, and the rule continuity through the body.


P9 corrected probe set: scenes 18 and 19 dark/light were re-probed with their SPEC §8 sidebar setup scripts and selectors, replacing the old tab-host results.

## P9 Other streams

P9 scene captures and four-look assertions cover the sidebar question and queue streams, the tab question and queue streams, the empty conversation, and the dormant record stream. The corrected scene 18 and 19 probes are the sidebar-host dark/light files.

| scene / probe selector | probe value | native assertion / observed value |
|---|---|---|
| 18 `.stream-inner` | x=22, w=377 in the overflowing sidebar (`18-conv-questions-{dark,light}-stream.json`) | x=22 and width follows the native list scroll state's gutter decision. The transcript content currently fits, giving w=384. Missing native question-card/interactions account for the height difference. |
| 19 `.stream-inner` | x=22, w=384, no overflow (`19-conv-queue-working-{dark,light}-stream.json`) | x=22, w=384, with no gutter. Queue and plan contents are captured in the native scene. |
| 25 `.stream-inner`, first `.turn-user` | centered tab column, x=239, top inset 22, width 840 (`25-tab-conv-queue-dark-stream.json`) | column placement, top inset and prompt width asserted in all four looks. |
| 26 `.stream-inner`, first `.turn-user` | centered tab column x=239 and width 840 (`26-tab-conv-questions-dark-stream.json`) | column placement, top inset and prompt width asserted. If the native transcript overflows, the content starts at x=235.5 after reserving 7 pt. |
| 21 `.stream-inner` | x=22, y=54, w=384, h=270.5 (`21-new-empty-conv-dark-stream.json`) | native stream origin and badge placement asserted; badge x=28, y=81.5, 28×28; `Sample Agent` x=66, y=84.5. Header title is x=40, y=10.75, w=107.09. |
| 22 `.stream-inner`, first `.turn-user` | x=22, w=384 (`22-dormant-record-dark-stream.json`) | record view stream width asserted against probe. The record transcript remains rendered with its available saved entry data. |

Scene 21 prototype markup supplies its ready panel, agent switch count and two starter cards directly in `renderEmptyConversation` (`reference/prototype.html:3292–3315`). Native agent catalog data contains the selected agent identity but no plugin switch count or starter prompt metadata/actions. These absent catalog fields are C items. Scene 18 likewise lacks the prototype question interaction/card state and height (prototype content 393.4 pt, native content 358.6 pt in the earlier viewport measurement), so its native list does not overflow and its content width stays 384. The question interaction/card model is a C item. Scene 22's prototype aggregate six-step summary has no corresponding aggregate in the native record entry data and is a C item. No new P9 Viva API limitation was found.

P9 side-by-side images, dark zh-Hans: `runs/stream/sbs/18-conv-questions-dark-zh-P9.png`, `19-conv-queue-working-dark-zh-P9.png`, `21-new-empty-conv-dark-zh-P9.png`, `22-dormant-record-dark-zh-P9.png`, `25-tab-conv-queue-dark-zh-P9.png`, and `26-tab-conv-questions-dark-zh-P9.png`. All six were inspected. The images show the expected outstanding differences from missing scene data, including the prototype question UI, empty-state starter cards and plugin action, and its record aggregate.

## C and V items

- P2 C: historical prompt entries do not carry a send time (`agents.Entry`); sent prompt data has no skill-reference ranges.
- P2 V: Viva `markdown/markdown.go:41–54` has no per-span fill, padding or radius, so sent-prompt mention chips cannot match the prototype decoration. Viva `base/box.go:325–328` exposes one box radius, so the bubble cannot use distinct corner radii.
- P5 V: Viva `components/markdown.go:1928–1929` fixes inline-code background height to 1.5× code font size and exposes no per-inline-code padding/border. Fenced code layout and fixed decoration are implemented in `components/markdown.go:1928–1929` and `components/markdown.go:2008–2018`, limiting horizontal overflow and prototype padding.
- P9 C: native agent catalog data has no plugin-provided empty-state starter prompts or switch count/action; Core question entries do not expose the prototype's question interaction state/card metadata; native record entry data has no six-step aggregate summary.

## Final SPEC §10 checks

- `git diff --name-only -- '*.go' | xargs gofmt -l` — passed, no output.
- `node scripts/i18n/generate-i18n.mjs --check` — passed, 14,979/14,979 shared translations complete in en-US and zh-CN.
- `node scripts/i18n/verify-app-language-localization.mjs` — passed.
- `scripts/desktop/desktop-go.sh vet ./internal/workbench/` — passed.
- `LITHE_VISUAL_OUTPUT_DIR=$PWD/.artifacts/agent-proto-parity/runs/stream scripts/desktop/desktop-go.sh test -tags vivahead,lithevisual -run 'TestAgentStreamPrototype' -count=1 ./internal/workbench/` — passed, four looks.
- `scripts/desktop/desktop-go.sh test -tags vivahead,lithevisual -run 'Agent' -count=1 ./internal/workbench/` — passed.
- `scripts/desktop/desktop-go.sh test -run 'Agent' -count=1 ./internal/workbench/` — passed on isolated rerun. The initial concurrent invocation failed `TestAgentPastedPictureIsSavedAndAttached` once while other test processes were running; the same command passed by itself.
- `scripts/desktop/verify/verify-runtime-bundle-immutability.sh` — passed for shared desktop sources and 17 workflows.
