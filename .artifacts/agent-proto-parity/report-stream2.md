# Stream2 native parity report

## Difference tables

### P6 Diff card and changed files

| prototype selector | property | prototype value (probe file) | native value (dump file or file:line) | class |
|---|---|---|---|---|
| `.diff-file-info` | toggle structure, badge, filename and counts | header child offsets +1/+11/+28/+49, badge 15×15; `01-diff-sidebar-420-dark-stream2.json` | native stream2-01 capture, `agents_diff.go` | A |
| `.diff-dir` | visibility and path | shown from 500px root; hand-abbreviated `order-service/.../idempotency/` | full project-relative path with end ellipsis, `agents_diff.go` | B |
| `.diff-actions .mini-btn` | open action | icon button 22px with 5px horizontal padding, `01-diff-sidebar-420-dark-stream2.json` | opens native Diff tab, `agents_diff.go` | D |
| `.diff-mode-toggle` | wide toggle and default split | 70×23 at 880, CSS 1576 and `01-diff-standalone-880-dark-stream2.json` | 70×23 in zh-Hans; mode defaults split and tracks separately from collapse | A |
| `.diff-unified .ln`, `.sig`, row | unified columns and horizontal overflow | line-number 26.3, sign 11.4, row 17.7; `01-diff-sidebar-420-dark-stream2.json` | line-number rule at 26.3, measured mono width, side-scroll rows in native capture | A |
| `.diff-split` | split columns and wrapped rows | number 32, tryLock row 35.4; `01-diff-standalone-880-dark-stream2.json` | 32 and 35.5 in native 880 capture | A |
| `.changed-summary-card`, rows | changed files panel | header 35, rows 29.25, CSS 1040 | `agents_chat_view.go` changed-files card uses token border/fill, 35 header and 29.25 rows | A |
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
- P7 is class C and requires no product code.

## Changes needed outside my ownership

- Add a Core operation that accepts or undoes an agent file change, including a bulk operation for the changed-files card. This enables the prototype's accept/revert actions.
- Add subagent/thread identity and display data to live transcript entries if the product is expected to render the prototype subagent card.

## Questions

None.

## Open

- The full-root scene 01 sbs has different conversation content and scroll position because the native fixture and prototype default scene do not share identical row content. Card-level assertions use the matching diff card and probe-relative geometry. The full-root sbs is scene context, and its scroll/content difference remains open.
- The native dump exposes painted line-number rule bounds, not DOM table-cell boxes. The test asserts the rule's offset from the diff card against the probe. Collapse interaction also verifies the card becomes 37pt tall and removes the hunk body.
- Changed-file card rows and hover states are styled in the owned function, but this fixture does not provide a dedicated pointer-hover capture for those rows.

## Validation

- Four-look streamcards parity tests passed with `-tags vivahead,lithevisual`.
- `-run 'Agent'` passed with and without `-tags vivahead,lithevisual`.
- Workbench vet passed.
- `gofmt -l` on changed Go files printed nothing.
- App-language localization and generated-i18n checks passed.
- Runtime bundle immutability check passed.

## Side-by-side images

- `.artifacts/agent-proto-parity/runs/stream2/sbs/01-diff-sidebar-dark-zh-P6.png`
- `.artifacts/agent-proto-parity/runs/stream2/sbs/01-footer-sidebar-dark-zh-P8.png`
