# T2 stream phase 2 progress

- [x] S1 Prototype probe set complete for every owned scene and theme.
  2026-12-10T12:55+08:00 — Verified all 28 JSON names for 15 configurations under `runs/stream/probe/`. Clean branch `feat/agent-proto-stream`. These captures are complete and must be preserved.
- [x] S2 Both `agents_parity_stream_*_test.go` files cover every owned scene.
  2026-12-10T13:36+08:00 — Added fixture data and visual subtests for scenes 01, 03, 18, 19, 21, 22, 25, 26, 30 at five widths, and 40 at two scroll positions. Paths `desktop/internal/workbench/agents_parity_stream_fixture_test.go` and `desktop/internal/workbench/agents_parity_stream_visual_test.go`.
- [x] S3 Native captures run via SPEC §4.2 and saved under `runs/stream/native/`.
  2026-12-10T13:42+08:00 — Collected 52 pairs. The second 1180 attempt failed in all looks at 1104×886 versus 1178×886. See `runs/stream/native-1180.log`; preserve existing captures.
- [x] S4 Side-by-sides made via SPEC §4.3 under `runs/stream/sbs/`.
- [x] S5 `inventory-stream.md` written scene by scene.
- [x] S6 Both test files committed with the SPEC §9 message.
- [x] S7 Phase 1 complete.

## Notes

- [x] Re-checked scene 18 after P5: native content is 358.6 pt versus prototype 393.4 pt, so it fits at 384 pt. The missing question interaction/card data is documented in report-stream.md.

- Capture command for existing scenes: `LITHE_VISUAL_OUTPUT_DIR=$PWD/.artifacts/agent-proto-parity/runs/stream scripts/desktop/desktop-go.sh test -tags vivahead,lithevisual -run 'TestAgentStreamPrototype' -count=1 ./internal/workbench/`. Use a new output directory for phase 2. The 1180 subtest is fixture blocked.
- `agents_parity_stream_visual_test.go:25` wraps `pp.show` and `pp.fit`. The visual tests name captures `stream-<NN>-<name>-<theme>-<locale>`. The SC30 fit uses width minus 2 and height 886. SC40 scrolls `conversation.transcriptBox.ScrollState()` to the requested fraction.
- The stream fixture uses `agentStreamIdem` for the default conversation and builds question and queued streams in the fixture file. Scene 03 starts with the completed tab transcript.
- Probe element coordinates and native dump entries are both root-relative. `.agentRoot` is viewport absolute. Native screenshot crop uses `.root`, which is window absolute.

- 13:43 — Generated 14 dark/en full-root sbs files. Scene 30/1180 is blocked. Inventory §1 is on disk. Saved probes for scenes 18 and 19 resolved to tab, even though the requested host was sidebar.

## Phase 2

- [x] P1 Stream container — 7e53c41c5, 11b7e33f1, 6d2777037

- Scene 22 stream width asserted from the dormant record probe. Scene 03 probe confirms 840 px.
- [x] Probe correction: scenes 18 and 19 use the corrected sidebar probes. The prototype reserves a 7 px scrollbar gutter only in the overflowing scene 18.
- [x] P2 User turn — 1259230ce, 17f60a7e7, 4ada53cd7
- [x] P3 Assistant turn, worked row and thought — fbb6362c0, 115972178, a93fbb8cd
- [x] P4 Steps, file pills and command card — aed985bfc
- [x] P5 Prose and code — 3daf17bba
- Re-check scene 18: native must overflow like the prototype and come out w=377. Check this after P5, and give the cause in report-stream.md if it still does not.

- P3 follow-up four-look parity and SPEC §10 checks pass after named -1 pt heading nudge and trigger-relative scene 41 assertions.
- [x] P9 corrected probes for scenes 18 and 19 — dark/light sidebar probes saved.
- [x] P9 Other streams — question, queue, tab, empty and record streams have four-look rendered assertions; scenes 18/19 use corrected sidebar probes.
- [x] Final SPEC §10 gates — visual parity, Agent suites with and without visual tags, vet, gofmt, both i18n checks and runtime bundle immutability passed. One parallel non-visual Agent invocation failed the paste-image test once; isolated rerun passed.

P9 notes: scene 18 native content remains 358.6 pt versus prototype 393.4 pt, so the list fits and uses 384 pt content width. Missing prototype question interaction/card data is recorded as C. Scene 21 matches the available catalog identity layout; starter cards and plugin switch metadata are unavailable in native catalog data. Scene 22 has no native six-step aggregate field.
