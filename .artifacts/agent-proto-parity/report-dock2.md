# Agent prototype parity report — dock2

## P9 trigger popup (@, /, $)

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.composer-popup` | popup surface | width 326px, 1px strong border, radius 11px, popover fill and shadow (11/12/13 dark probe) | `agents_composer.go:488`, width from composer shell, editor fill, radius 7px | A |
| `.pop-head` | header layout | height 28.75px, padding 6px 10px, 10.5px/600 muted (11-trigger-at-dark-dock.json) | header 26px at `agents_composer.go` | A |
| `.pop-item` | candidate row | padding 7px 8px, gap 8px, radius 6px, 43.5px file row and 32px command row (11/12/13 dark probes) | row min-height 32px, padding 5px 8px at `agents_composer.go` | A |
| `.pop-item` | selector-specific icon/badge | 20px square badge, candidate name/description order (11/12/13 dark probes) | 20px square icon/badge, detail and description currently inline (agents_composer.go) | A |
| `.pop-item-sub` | open-file status | `order-service/.../order · 已打开` (11-trigger-at-dark-dock.json) | localized directory plus open label (`agents_composer.go:422`) | A |

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.file-badge` | command and resource palette | yellow, pink and blue (12/13 dark and light probes, prototype.html 478–485) | warning, purple and accent tokens (`agents_dock_popovers.go`) | A |
| `.file-badge` | file-kind badges | C for a class, T for a test (prototype.html 2171–2174) | generic extension badge needs language plugin file-kind data | C |
| `.pop-item-sub` | subline and row height | two lines when subline displayed (12/13 probes) | empty resource description reserves a single line and command argument hints are omitted (`agents_dock_popovers.go`, `agents_composer.go`) | D |

## P9 trigger popup follow-up

Commit `628bee7cf` fixed the trigger badges and sublines.

| Asserted property | Probe value | Native value |
|---|---|---|
| slash badge fill and ink | dark `rgba(179, 174, 96, 0.2)`, `rgb(212, 203, 106)`; light `rgba(158, 136, 13, 0.14)`, `rgb(138, 116, 6)` (12 probes) | matched |
| skill badge fill and ink | `rgba(199, 125, 187, 0.2)`, `rgb(199, 125, 187)` both themes (13 probes) | matched |
| MCP badge fill and ink | dark `rgba(86, 168, 245, 0.18)`, `rgb(86, 168, 245)`; light `rgba(53, 116, 240, 0.12)`, `rgb(36, 92, 209)` (13 probes) | matched |
| header bottom rule | `borderSubtle`, 1px after 27.75px header (11/12/13 probes) | matched |
| candidate subline and height | subline present means 43.5px, otherwise 29px (12/13 probes) | same function supplies both |

Side-by-side images: `runs/dock2/sbs/12-trigger-slash-dark-zh-P9-trigger-fix.png`, `runs/dock2/sbs/13-trigger-dollar-dark-zh-P9-trigger-fix.png`.

## P9 permission-mode popup

Initial implementation commit: `9af29b9d6 feat(agents): match permission mode popup to the prototype`.
Correction commit: `94a5a542a fix(agents): match the prototype permission option rows`.

| Asserted property | Probe value | Native value |
|---|---|---|
| popup surface and width | 270px, strong border, radius 11px, popover fill (14 dark/light probes) | 270pt through `agentPopover` and shared tokens |
| heading | x 52, y 641.3, 268×28.8px, 10.5px/600 muted, 1px subtle bottom rule | derived from popup surface; 10.5pt/600 and `borderSubtle` |
| first/next rows | x 57, y 675, 258×45.5px, then 47.5px apart, 7px 8px padding, gap 8 | x popup+6, heading bottom+5, 258×45.5pt, 2pt inter-row margin |
| first row text | main at 65,682, h31.5; title 16.5 and description 15, one line each | 12pt/500 and 11pt/400, no column gap, ellipsis and tooltip |
| selected styling | `rgba(53,116,240,.15)` / `#74A4FF` dark; `rgba(53,116,240,.10)` / `#255AC8` light | `accentSoft` and `accentText` tokens |

Side-by-side image: `runs/dock2/sbs/14-perm-mode-popup-dark-zh-P9-mode-fix.png`.

## P9 model popup and effort slider

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `#model-popup` | surface and width | width 286px, strong border, radius 11px, popover fill and shadow (15-model-popup-dark-dock.json) | width 280, default popover surface (`agents_chat_view.go:1655`) | A |
| `.pop-head` / `.pop-search` | search header | 28.75px header and 30px search field (15 probe) | search field only, native search control (`agents_model_picker.go:93`) | A |
| `.pop-item` | model rows | 30px rows, selected check, 6px radius (15 probe) | 30px button with check, native theme hover (`agents_model_picker.go:120`) | A |
| `.effort-box` / `.effort-ticks` | slider layout | labeled track, thumb, four ticks and labels (15-model-popup-dark-dock.json) | Viva slider marks have no separate tick-label presentation (`agents_chat_view.go:1805`) | B |

### P9 model popup and effort box correction

Commit `6bd9cff10` matched the prototype model popup rows, search rule and effort box.

| Asserted property | Probe value | Native value |
|---|---|---|
| model popup and search | 286×286; search row 31.5 high, input 12px text and 16.5 high (`runs/dock/probe/15-model-popup-dark-dock.json`) | 286×286 with shared popover surface and 1px search rule; 12pt input text |
| model list | four-option list 170px high, rows 43.5px with 2px gaps; two-option list 99px; one description-free row 28.5px (probe 15; CSS 1522–1536) | content-derived list and row sizes; scrollbar gutter 7px only when overflowing |
| selected option | `accentSoft` fill, `accentText` title, centered 11.2×15.5 check glyph (probe 15; CSS 1526–1532) | selected fill and title use tokens; check remains 12×12 icon (V) |
| effort box | 284×82.5, heading at +10, slider 16px high, ticks at +47.5, popup total 286px (runs/dock2/probe/16-model-effort-dark.json; CSS 1539–1542) | geometry and text assertions pass; range is 260px vs prototype 262px from browser inline-block margin overflow (V) |
| narrow popup | composer width 260px gives popup width 244px | 244px in permission and model popup narrow cases |

Side-by-side image: `runs/dock2/sbs/15-model-popup-dark-zh-P9-model-fix.png`.

## P9 usage cards

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `#usage-popup` | popup width, content padding, and group gap | 288px wide, 11px padding, 10px gap (16/17 dark probes) | 288pt width, 11pt content inset, 10pt vertical gap (`agents_chat_view.go:2010`) | A |
| `.usage-popup` | fill, 1px strong border, 11px radius, popover shadow | CSS 1433–1438; dark fill `rgb(42, 45, 51)`, light fill `rgb(255, 255, 255)`, 11px radius (16/17 probes) | Viva hovercard surface has its own fill, border, radius and shadow | V |
| `.ctx-bar`, `.progress-track` | bar width, height and radius | 264×6px and 264×5px, radius 99; context track uses `surface-active`, quota uses success green (16/17 dark probes; CSS 1545–1548 and 1429–1430) | 264×6pt and 264×5pt with token colors (`agents_dock_popovers.go`) | A |
| usage headings and values | typography, alignment, real usage values | headings and row text 11px/16.5px; context heading 12px bold, context percent/token count and rate percent (16/17 probes) | Native context usage uses `ContextUsed`, `ContextWindow`, `Model`; quota uses plugin rate-window data (`agents_chat_view.go:2017`) | A |
| popup vertical size | content height | 288×251px including prototype category breakdown and extra content (16/17 dark probes) | 288×223pt with unavailable category rows omitted | C |

## P8 dormant composer card

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.composer-card` | radius and surface | CSS 1181–1185; 13px radius, `--ide-elevated`, strong border (22-dormant-record-dark-dock.json) | 13pt radius, `tokens.elevated`, strong border (`agents_chat_view.go:1426`, `agents_record.go:625`) | A |
| `.composer-toolbar` | padding and gap | CSS 1276–1280; 4px 8px 7px and 6px gap (22-dormant-record-dark-dock.json) | 5px 9px 7px and 6pt gap (`agents_chat_view.go:1469`, `agents_record.go:652`) | A |

## C and V items

- P9 trigger popup C: modified and added file status needs per-path VCS state in the composer. No VCS call was added.
- P9 trigger popup C: file-kind badges (C for a class, T for a test, prototype.html 2171–2174) need a file kind from the language plugin. Native shows the generic extension badge.
- P9 model popup C: additional session configuration options are native data and do not appear in the prototype.
- P9 model popup V: the selected check uses Viva's 12×12 icon in place of the 11.2×15.5 text glyph from probe 15.
- P9 model popup V: the range is 260pt wide in native and 262px in the prototype because the browser's inline-block margin overflows by 2px (Viva `base/layout.go:42`).
- P9 model popup V: Viva paints its own track and thumb (pinned Viva `components/slider.go:145`), which differ visibly from the browser range control in the side-by-side image.
- P9 usage card C: per-category context breakdown rows and the three-color segmented context bar require category token counts unavailable in native `agents.Usage`, which carries `ContextUsed`, `ContextWindow`, and `Model` only. No values or segments are fabricated.
- P9 usage card V: hovercard surface styling is fixed by pinned Viva at `components/hover_card.go:157` (`paintPopupSurface(..., gfx.ShadowMD)`), and its parent content rendering is at `ui/hovercard/hovercard.go:317`. The public hovercard options do not provide the prototype `.popover` fill, border, radius, shadow, or matching hover-open placement.

## P9 trigger popup values

The assertions cover popup surface and colors, header typography, row dimensions, title typography, localized open-file subtitle, the flat candidate order and count through fixture and existing composer tests, and uncropped English text.

| Asserted property | Probe value | Native value |
|---|---|---|
| popup width and strong border | 326px, `rgb(75, 79, 90)` (11/12/13 dark probes) | 326pt, `rgb(75, 79, 90)` |
| inner fill | 324×217px, `rgb(42, 45, 51)` dark (11/12/13 probes) | 324×217pt, token fill |
| header type | 10.5px, weight 600 (11/12/13 probes) | 10.5pt, semibold |
| candidate row | 312×43.5px, 12px/500 title and 11px/400 sub (11 probe) | 312×43.5pt, 12pt/500 and 11pt/400 |
| open file subline | `order-service/.../order · 已打开` (11-trigger-at-dark-dock.json) | `order-service/.../order · 已打开` zh, `order-service/.../order · Open` en |

Side-by-side images: `runs/dock2/sbs/11-trigger-at-dark-zh-P9-trigger.png`, `runs/dock2/sbs/12-trigger-slash-dark-zh-P9-trigger.png`, `runs/dock2/sbs/13-trigger-dollar-dark-zh-P9-trigger.png`.

## Changes needed outside my ownership

Exact model slider parity needs a Viva styling hook for the track and thumb in `components/slider.go:145`.

The usage popup needs a Viva hovercard surface and hover-open placement hook to match the prototype `.popover`. The current pinned implementation fixes its surface in `components/hover_card.go:157` and routes it through `ui/hovercard/hovercard.go:317`.

## Questions

None.

## P9 permission popup inset correction

Commit `6c452fd0d` matched the prototype permission popup insets.

| Asserted property | Probe value | Native value |
|---|---|---|
| popup bounds | x 51, y 640.3, 270×181.3 (`14-perm-mode-popup-dark-dock.json`) | x 51, y 638.5, 270×181.5 in native dark zh dump; parity geometry is measured relative to the popup |
| `.pop-head` bottom rule | x popup+1, y popup+28.8, width 268, height 1, `borderSubtle` | same x offset, width and color, with 1.5pt native vertical layout variation |
| `.pop-list` and first option | padding 5 all sides; first row x popup+6, y popup+34.7, 258×45.5 | x popup+6, y popup+35, 258×45.5 |
| popup height | 181.3px including border, heading, list padding, rows and gaps | 181.5pt |

Side-by-side image: `runs/dock2/sbs/14-perm-mode-popup-dark-zh-P9-insets.png`.

## Model popup SPEC §10 verification

- The dock2 visual suite passed in all four looks (`model-four-look.log`, 19.688s).
- The tagged `Agent` suite passed (`model-agent-visual-tests.log`, 12.696s). The untagged suite passed on retry (`model-agent-tests-retry.log`, 14.561s). Its first run reported `TestAgentPastedPictureIsSavedAndAttached`: `after the paste: prompt "what is wrong in this screenshot?", can send false`.
- Vet, both i18n checks, runtime bundle immutability, `git diff --check`, and `gofmt -l` passed.

## P9 permission list row constants

Probe `14-perm-mode-popup-dark-dock.json` confirms title 16.5px, description 15px, row vertical padding 7px, and 2px row gap (CSS 1512–1536). Native row and list height now use the same named constants, including optional description lines. Existing assertions remain 45.5pt rows, 2pt gaps, and 181.3pt popup height.

Side-by-side image: `runs/dock2/sbs/14-perm-mode-popup-dark-zh-P9-insets.png`.

P9 usage cards — `844471ebc` (`feat(agents): match the prototype usage popups`); four-look assertion dispatch and geometry — `0c6a14f19`. Four-look values are recorded from `16-usage-ctx-popup-dark-dock.json` and `17-usage-rate-popup-dark-dock.json`. SBS images are `runs/dock2/sbs/16-usage-ctx-popup-dark-zh-P9-usage.png` and `runs/dock2/sbs/17-usage-rate-popup-dark-zh-P9-usage.png`.

P8 dormant composer — `15b177636` (`feat(agents): match the prototype dormant composer card`). Scene 22 uses `22-dormant-record-dark-dock.json`; the field is x=28, y=752, 364×64 and the placeholder is x=37, y=760, 354×20. The refreshed SBS is `runs/dock2/sbs/22-dormant-record-dark-zh-P8.png`.

## P8 dormant composer checks

- Scene 22 parity assertions passed in four looks (`dormant-four-look.log`, 19.399s).
- Untagged and tagged Agent test suites, vet, i18n verification, generated i18n check, gofmt, diff check, and runtime bundle immutability passed.
- `agentDormantPromptCard` and `agentRecordComposer` now use the shared 13pt composer radius, elevated surface, and border without the extra inset padding. The toolbar dimensions are checked against probe 22.
- Side-by-side image: `runs/dock2/sbs/22-dormant-record-dark-zh-P8.png`.

## P8 dormant composer final parity update

Probe `22-dormant-record-dark-dock.json` sets `.composer-card` to x=12, y=763.6, 396×98.9 and `#composer-input` to x=13, y=764.6, 394×57.9 with `9px 11px 6px` padding and 13px text. The native dark zh dump has the 396×98.9 shell and 394pt field, with toolbar controls at x=21/51/81/319.5/371 and widths 26/26/168.5/47.5/28. The assertions check control Y relative to the measured native field bottom, plus shell-to-field geometry, field text style, and labels. The sidebar SBS was regenerated and visually inspected at `runs/dock2/sbs/22-dormant-record-dark-zh-P8.png`.

- P8 dormant field V: pinned Viva enforces a 64pt minimum in `base/textarea.go:371` and documents the `AutoGrow` 64px floor in `base/textarea.go:857`. Scene 22's prototype field is 57.9px, so native is 6.1pt taller. The test uses the measured field bottom for toolbar-relative assertions while retaining the exact probe-backed horizontal geometry and control dimensions.
- P8 vertical composition V: the native composer is vertically displaced by the separate grounding footer height that has not been merged from dock. Toolbar controls remain asserted relative to the field bottom.

P8 final assertion and placeholder adjustment commit: `517b48b43` (`fix(agents): align dormant composer vertical assertions`).

### P8 final SPEC §10 checks

- Four-look `TestAgentDockPopPrototypeValues` passed (`runs/dock2/dormant-controls-four-look.log`).
- Untagged `-run 'Agent'` passed (`runs/dock2/dormant-agent-tests.log`).
- Tagged `-tags vivahead,lithevisual -run 'Agent'` passed (`runs/dock2/dormant-agent-visual-tests.log`).
- `vet ./internal/workbench/`, `gofmt -l`, and `git diff --check` passed.
- `generate-i18n.mjs --check` and `verify-app-language-localization.mjs` passed with 14,997/14,997 translations in both locales.
- `verify-runtime-bundle-immutability.sh` passed for macOS and Windows shared desktop sources.
