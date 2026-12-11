# T4 stream2 phase 2 progress

## Phase 2

- [x] P6 Diff card and changed files — implemented, shared badge helper applied, changed-file rows and tooltips aligned, unified line width measured equal to text width.
- [x] P7 Subagent card — class C, no live transcript source field.
- [x] P8 Turn footer, prompt navigator and scroll-to-bottom pill — footer actions, centered navigator, hover preview and viewport-relative scroll button verified. Scroll hover border and fill assertions pass.

## Notes

- P6 and P8 share `agents_chat_view.go` and are committed together as `dd0f24b27`.
- P7 is a data limitation. The report lists the exact missing transcript fields and Core operation request.
- Review assertion commit `test(agents): measure the unified diff and changed-files geometry` completes measured hunk, unified row, changed-files card, and footer checks.
- Four-look streamcards parity, untagged `-run 'Agent'`, vet, localization, generated-i18n, runtime bundle immutability, gofmt, and diff whitespace checks passed.
- Tagged `-run 'Agent'` fails in the existing paste-attachment test (`agents_attachments_test.go:235`); targeted parity tests pass in all four looks.
