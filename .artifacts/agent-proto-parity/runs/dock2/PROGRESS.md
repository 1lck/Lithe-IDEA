## Phase 2

- [x] P9 trigger popup (@, /, $) — 3965062f0
- [x] P9 trigger badges and sublines — 628bee7cf
- [x] P9 permission-mode popup — 9af29b9d6
- [x] P9 permission option row corrections — 94a5a542a
- [x] P9 permission popup inset correction — 6c452fd0d
- [x] P9 model popup and effort slider — d5a2d1b26
- [x] P9 permission row constants — 97850a305
- [x] P9 model popup and effort box corrections — 6bd9cff10
- [x] P9 usage cards (context and rate popups) — 844471ebc
- [x] P8 dormant composer card — ready after verification

## Notes
- Model popup correction refreshes scene 15 in four looks. The narrow composer fixture uses three models so the 244 pt popup width is verified without clipping its English descriptions.

- Shared fixture helpers live in `agents_parity_dock_fixture_test.go`. Existing probe JSON and PNG files under `runs/dock/probe/` are read-only.
- Scene 15 uses the existing 170 pt model-list viewport. Viva clips the fourth 43.5 pt option at the viewport edge, matching the prototype's scrollable list boundary.
- Usage-card native output includes the available real usage values. Per-category breakdown rows remain Class C because native usage contains no category token counts. Viva hovercard surface styling remains a V item.
