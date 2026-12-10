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
| `.turn-user` | theme colors | dark border/fill/text `rgb(47, 50, 56)` / `rgb(49, 52, 59)` / `rgb(225, 227, 232)`; light values in light probe | rendered theme assertions use Agent tokens | A |
| `.turn-user-text .inline-mention`, `.inline-skill` | sent prompt chips | probe has mention x=97.9 y=514.2 h=17.9, skill x=240.9 y=575 h=17.9; 11.5px mono, padding 0×5 (`01-sidebar-default-dark-stream.json`) | Native text renderer does not currently style inline mentions/skills as prototype chips | A |

P2 rendered assertions compare the first bubble x/y/w/h, theme border/fill/text colors, text size/weight/line box, and unclipped text against `01-sidebar-default-{dark,light}-stream.json` in all four looks. The second attached prompt is visibly shorter than the prototype due to remaining sent-prompt formatting differences and is assigned to the next slice that owns its renderer.

## Changes needed outside my ownership

- P2 owns `agentCopyButton` and `agentActionButton`, but their hit layout/hover reveal also feeds T4-owned footer and navigator work. Keep the shared control geometry stable while T4 updates those functions. The user bubble copy reveal currently occupies layout and is kept outside the bubble; verify hover behavior after T4 integration.

