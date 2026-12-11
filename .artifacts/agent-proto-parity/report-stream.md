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
| `.thought-row`, `.thought-trigger`, `.thought-body` | trigger geometry, expanded card and purple icon | scene 41 trigger x=27.5 y=687.8 w=89.5 h=22.5; body x=33.5 y=714.3 w=365.5 h=111 (`41-sidebar-thought-open-dark-stream.json`), CSS 810–823 | trigger construction and expanded body styling implemented; scene 41 capture currently places trigger at y=674.16 and assertion fails to identify the body border | A |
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


P3 correction commit `115972178` (`fix(agents): match the prototype worked rail, header and thought trigger`). The fixture now leaves thoughts folded by default and opens turn 2 by its entry serial only in scene 41. The worked header fills 384 pt, uses named 16.5/15 pt line heights, and no longer applies unnamed vertical nudges. The transcript gaps are named and rail row content is inset beside 1.5 pt border-subtle rule pieces. Footer visibility is checked against captured pixels at rest and after hover.

P3 final capture measurements from `runs/stream/p3-final7/native/stream-01-sidebar-default-dark-zh-Hans.json` and `stream-41-sidebar-thought-open-dark-zh-Hans.json`: scene 01 worked heading x=15, y=153.56, w=384, h=40.5 (probe y=152.5); worked title y=157.56 (probe 156.5); summary y=175.06 (probe 174); prose y=203.06 (probe 202); code card y=317.5 (probe 316.3). Scene 01 visible rule starts at y=674.0. Scene 41 trigger x=27.5, y=674.16, w=89.17, h=22.5 (probe y=687.8, w=89.5); visible rail pieces end at y=1224.5 while the probe rail ends at y=1738.9. The expected body rectangle x=33.5, y=714.3, w=365.5, h=111 was not found by the current box lookup.

Validation status: the lead reported the SPEC §10 gates passing in the interrupted `p2x` run. A fresh four-look `TestAgentStreamPrototypeParity` run from this session failed. Exact assertions were worked title y=157.56 vs 156.50, summary y=175.06 vs 174, prose y=203.06 vs 202, inline code y=204.50 vs 203, code card y=317.50 vs 316.30 in all four scene 01 looks, and `expanded thought body border is missing` in all four scene 41 looks. This correction is committed with those failures recorded for follow-up.
