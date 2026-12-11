# Shell parity inventory progress

- [x] S1 prototype probe set complete for every owned scene in both themes.
  2026-12-10T12:56+08:00 · Listed 34 canonical scene/theme JSON files in `probe/` (plus the supplemental `01-dark-header.json`).
- [x] S2 `agents_parity_shell_fixture_test.go` and `agents_parity_shell_visual_test.go` written for every owned scene.
  2026-12-10T14:02+08:00 · Added prototype history previews, inspector data, attention questions, record viewer, and all scene fixtures in `desktop/internal/workbench/agents_parity_shell_fixture_test.go` and `agents_parity_shell_visual_test.go`.
- [x] S3 native captures run with the SPEC §4.2 command and saved in `runs/shell/native/`.
  2026-12-10T14:02+08:00 · Captured scenes 03–22 and standalone 340/420/600/880 dark/light × zh-Hans/en in `native/`; all 4-look outputs for 1180 hit the documented 904pt shell clamp and are marked blocked in the fixture.
- [ ] S4 side-by-side images made per SPEC §4.3 in `runs/shell/sbs/`.
- [ ] S5 `inventory-shell.md` written one scene at a time.
- [ ] S6 the two test files committed with the SPEC §9 message.
- [ ] S7 final report sent. Stop after phase 1.
  2026-12-10T12:59+0800 · Scene 01 captured in four looks in `native/shell-01-sidebar-default-*` (`native-01.log`).

## Notes

- History fixtures use `agentShellHistory(catalog, app.now())` and the existing preview cache and row builder (`agents_history.go:207`). Ages are offset from the app clock.
- Record scene uses `recordViewer` and `applyRecordPage` data path (`agents_record.go:81,393`); toast uses `notifyAgentBackgroundAttention` (`agents_attention.go:151`).
- Inspector scene data comes from transcript `Files.Session`, `Usage`, `RateLimits`, and `Plan` (`agents_tab_view.go:648`).
- History and record scenes replace the conversation frame, so `agentShellCaptureAtRoot` carries the fitted root into the same parity dump format.
- 1180 standalone cannot fit in the 1600pt parity window: the right tool column leaves the editor minimum and left column in place (`shell.go:264-275`). Scene is skipped after two failed capture attempts.
- Passing capture command from worktree root: `LITHE_VISUAL_OUTPUT_DIR=$PWD/.artifacts/agent-proto-parity/runs/shell scripts/desktop/desktop-go.sh test -tags vivahead,lithevisual -run 'TestAgentProtoParityShell' -count=1 ./internal/workbench/`.
- P3 follow-ups done (9290b9f1f). The docked inspector resizes by mouse and keyboard in both hosts. The overlay shadow and ring are verified in both themes.

## Phase 2

- [x] P1 Header row — fce9dcb03
- [x] P2 Tab host header and body layout — fb5ea1e83
- [x] P3 Inspector — 221eae9bc
- [x] P3 Inspector splitter and shadow follow-up — 9290b9f1f
- [x] P5 History panel in both hosts — pending
- [x] P5 History panel in both hosts — $(git rev-parse --short HEAD)

- [x] P5 History panel in both hosts — cf5a3c693
- [x] P5 History panel content — f32f178fc
- [x] P5 Record banner — pending
- [x] P4 Overviews — 20093b50c, followed by `fix(agents): match the prototype overview rows and all-in-editor list`

## Notes

- P5 content uses probe 09-dark values and tab-host search probe 09-tab-content-dark.json. Child session details are unavailable from the current session history model (class C).
- [x] Drawer and rail cleanup — pending
- [ ] P6 Attention toast — outside ownership, recorded in report
- [x] P7 Switcher, more and filter popovers — follow-up ready to commit. Four-look parity passed for 06/08/10. Dark-zh SBS images were regenerated and reviewed. The Agent tests, vet, gofmt, i18n and runtime-bundle immutability checks passed. The suite includes an independently reproducible attachment-test failure at `agents_attachments_test.go:235` (`can send false`), unrelated to P7.
- [x] P7 switcher, more and filter follow-up — 3ca2a8f69. P7 visual checks and SPEC §10 slice gates passed.
- [x] P8 agent picker — implementation and four-look assertions complete. Scene 07 dark-zh SBS regenerated and inspected. SPEC §10 checks passed, including both Agent test variants, vet, formatting, i18n and runtime immutability. Final commit pending.
