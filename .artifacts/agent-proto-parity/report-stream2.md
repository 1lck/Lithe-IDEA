# Stream2 native parity report

## Difference tables

### P6 Diff card and changed files

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.diff-file-info` | toggle structure, badge, filename and counts | header child offsets +1/+11/+28/+49, badge 15×15; `01-diff-sidebar-420-dark-stream2.json` | native stream2-01 capture, `agents_diff.go` | A |
| `.diff-dir` | visibility and path | shown from 500px root; hand-abbreviated `order-service/.../idempotency/` | full project-relative path with end ellipsis, `agents_diff.go` | B |
| `.diff-actions .mini-btn` | open action | icon button 22px with 5px horizontal padding, `01-diff-sidebar-420-dark-stream2.json` | opens native Diff tab, `agents_diff.go` | D |
| `.diff-mode-toggle` | wide toggle and default split | 70×23 at 880, CSS 1576 and `01-diff-standalone-880-dark-stream2.json` | 70×23 in zh-Hans; mode defaults split and tracks separately from collapse | A |
| `.diff-hunk-bar` | hunk position and fill size | x +1, y +36, card width −2, 23.2px; `01-diff-sidebar-420-dark-stream2.json` | native hunk fill measured relative to diff card in four-look parity test | A |
| `.diff-unified .ln`, `.sig`, code, rows | unified columns, code origin and row pitch | line-number x +1/w 26.3, sign w 11.4, code origin +46.7, row pitch 17.7; `01-diff-sidebar-420-dark-stream2.json` | native dump compares line rule, first five row text tops, code text origin and line width against probe literals | A |
| `.diff-split` | split columns and wrapped rows | number 32, tryLock row 35.4; `01-diff-standalone-880-dark-stream2.json` | 32 and 35.5 in native 880 capture | A |
| `.changed-summary-card`, rows | changed files panel geometry and content inset | card 377×124.8, head +1/+1 at 375×35, rows +1 x / +36+29.25×i y at 375×29.25, badge +10, path +31; `01-diff-sidebar-420-footer-dark-stream2.json` | four-look assertions locate card and row hits/content, then compare their measured boxes | A |
| `.turn-footer`, `.foot-action` | footer actions and placement | action height 22, label inset 6, action gap 4, footer gap 9; `01-diff-sidebar-420-footer-dark-stream2.json` and `01-diff-sidebar-420-footer-dark-stream2.json` (footer selectors) | native dump measures copy/regenerate hit boxes, painted label, and footer action top | A |
| `.mini-btn.accept`, `.mini-btn.revert` | accept and revert actions | Accept/revert buttons in probe card | no Core operation exists for accepting or undoing one agent file change | C |

The prototype directory abbreviates its middle components by hand. Native shows the real relative path and truncates its end.

### P7 Subagent card

No live transcript subagent field reaches desktop. `agents.Entry` has no subagent/thread field. `SubagentCount` is catalog metadata and recorded-session subagents are queried separately in `desktop/internal/agents/session_tools.go`. No card was fabricated.

### P8 Turn footer, prompt navigator and scroll-to-bottom pill

| prototype selector | property | prototype value (probe file or CSS) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.turn-footer` | action gap, time size and hover | 4px gap, 11px, CSS 1057–1065 | `agents_chat_view.go` uses 4px and 11pt; hover treatment applied by action button state | A |
| `.prompt-nav` | left and dot spacing | left 5px sidebar, 12px tab, gap 8; CSS 675, 1574 | `agents_chat_view.go` positions at 5/12 and gap 8 | A |
| `.prompt-dot-preview` | width and text | 240px, body 11.5px, mono metadata 10px; CSS 688–703 | `agents_chat_view.go` width and type sizes match | A |
| `.scroll-bottom-btn` | viewport placement and size | 28×28, right 16, bottom 12; `40-sidebar-scroll-0.5-dark-stream.json` | `agents_chat_view.go` right 16, bottom 12, icon 14px; test compares against transcript viewport | A |

## C and V items

- C — Diff accept/revert buttons need a Core operation for accepting or undoing an agent file change. The changed-files card's bulk accept/revert controls share this missing operation.
- C — P7 subagent card has no live transcript source field (`agents.Entry` lacks subagent/thread identity).
- V — none.

## Commits

- `dd0f24b27` — `feat(agents): match the prototype diff card, turn footer and scroll button` (P6 and P8 combined because they share `agents_chat_view.go`).
- `2fe30f73f` — `fix(agents): match the prototype changed files, turn footer, navigator and scroll button` (review fixes and final assertions for P6 and P8).
- P7 is class C and requires no product code.

## Changes needed outside my ownership

- Add a Core operation that accepts or undoes an agent file change, including a bulk operation for the changed-files card. This enables the prototype's accept/revert actions.
- Add subagent/thread identity and display data to live transcript entries if the product is expected to render the prototype subagent card.

## Questions

None.

## Open

- Full-root scene captures contain different conversation content because the native fixture and prototype default scene do not share identical row content. The diff-card element crop and viewport-scrolled scene 40 capture are included for visual inspection.
- The native dump exposes painted line-number rule bounds, not DOM table-cell boxes. The test asserts the rule's offset from the diff card against the probe. Collapse interaction also verifies the card becomes 37pt tall and removes the hunk body.
- The tagged full Agent suite fails twice in the existing `TestAgentPastedPictureIsSavedAndAttached` at `agents_attachments_test.go:235`, where the pasted image leaves `can send` false. The targeted streamcards parity tests passed.

## Validation

- Four-look streamcards parity test passed with `-tags vivahead,lithevisual` after replacing the placeholder geometry checks with dump-to-probe comparisons for the hunk bar, unified rows, changed-files rows, and turn footer.
- `scripts/desktop/desktop-go.sh test -run 'Agent' -count=1 ./internal/workbench/` passed.
- `scripts/desktop/desktop-go.sh test -tags vivahead,lithevisual -run 'Agent' -count=1 ./internal/workbench/` failed in existing `TestAgentPastedPictureIsSavedAndAttached` at `agents_attachments_test.go:235`, where `can send` remained false after paste.
- `scripts/desktop/desktop-go.sh vet ./internal/workbench/` passed.
- `gofmt -l` on both changed Go test files printed nothing.
- `node scripts/i18n/verify-app-language-localization.mjs` and `node scripts/i18n/generate-i18n.mjs --check` passed.
- `scripts/desktop/verify/verify-runtime-bundle-immutability.sh` passed.
- `git diff --check` passed before the measurement commit.

## Side-by-side images

- `.artifacts/agent-proto-parity/runs/stream2/sbs/01-diff-sidebar-dark-zh-P6-card.png`
- `.artifacts/agent-proto-parity/runs/stream2/sbs/40-scroll-dark-zh-P8.png`

### Review fixes

| prototype selector | property | prototype value (probe file or CSS) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.file-badge` | shared badge geometry and ink | 15×15, radius 3, 9.5px / 700 mono; CSS 473–477 | one `agentFileBadgeBox` helper shared by diff and changed-file rows, `agents_look.go` | A |
| `.changed-summary-head` | title and inset | text-only, 35px, border-only inset; probe `01-diff-sidebar-420-dark-stream2.json` | 35px text-only head; row is the full 29.25px button, `agents_chat_view.go` | A |
| `.changed-summary-row` | file action visibility and tooltip | file path with stats, CSS 1041–1056 | open-file control stays in flow at zero opacity until hover/focus; formatted path tooltip uses `SharedFormat`, `agents_chat_view.go` | D |
| `.foot-action` | text action geometry and hover | 22px high, 6px horizontal padding, 11px text; CSS 1058–1069 | text-only copy and regenerate actions use explicit hover state, `agents_chat_view.go` | A |
| `.prompt-nav`, `.prompt-dot-wrap` | vertical center, dot sizes and colors | viewport-centered; 6×6 borderStrong and 6×14 accent; scene 40 probe and CSS 675, 1574 | assertions pass in four looks; `agents_chat_view.go` | A |
| `.prompt-dot-preview` | hover card width and placement | 240px, CSS 690–705 | 240px preview capture and four-look assertion, `agents_chat_view.go` | A |
| `.scroll-bottom-btn:hover` | border and fill | accent border and unchanged popover fill; CSS 707–717 | hover capture confirms accent `rgb(53, 116, 240)` and popover `rgb(42, 45, 51)` | A |
| `.scroll-bottom-btn` | floating shadow | `0 8px 24px rgba(0,0,0,.42)` plus ring in dark and `0 6px 20px rgba(15,23,42,.10)` plus ring in light; CSS 712 | token float shadow values match both themes, `agents_tokens.go:148,175` | A |
| `.diff-unified .code` | text box and line width | probe line width 369px for `PREFIX = "idem:order:"`; `01-diff-sidebar-420-dark-stream2.json` | native text box and measured glyph width both 369pt, one line, `stream2-01-diff-dark-zh-Hans.json` | A |

The native unified code box width equaled its measured glyph width, so no 16pt adjustment was needed. `TestAgentStreamCardsPrototypeDiff` asserts the captured box equals its measured text width, remains one line, and has `Cut == false`.

The visual parity suite passed in all four theme and language combinations. The full `-run 'Agent' -tags vivahead,lithevisual` suite failed twice in the unrelated `TestAgentPastedPictureIsSavedAndAttached` case at `agents_attachments_test.go:235`, where `can send` remained false after paste. The untagged Agent suite passed. Vet, gofmt, localization verification, and generated-i18n check passed.

The two existing regenerate interaction tests now find the prototype-facing label through the stream2 i18n key. The first post-change untagged Agent run exposed these stale labels, and the updated tests pass.
