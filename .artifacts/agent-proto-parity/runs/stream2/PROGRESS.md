# T4 stream2 phase 2 progress

## Phase 2

- [x] P6 Diff card and changed files — implemented and parity assertions passed in four looks. Full-root sbs retains fixture content and scroll-position differences documented in report.
- [x] P7 Subagent card — class C, no live transcript source field.
- [x] P8 Turn footer, prompt navigator and scroll-to-bottom pill — implemented and viewport-relative pill assertion passed. Hover styling is implemented, but no dedicated hover capture was produced.

## Notes

- P6 and P8 share `agents_chat_view.go` and are committed together as `dd0f24b27`.
- P7 is a data limitation. The report lists the exact missing transcript fields and Core operation request.
- All required checks passed.
