---
name: write-stable-tests
description: Write and review deterministic, bounded Lithe tests and test infrastructure, including Viva desktop Go and shared Rust, and keep host tests free of any dependency on a concrete plugin. Use especially for concurrency, timers, polling, subprocess, watcher, lifecycle, or cancellation tests that could hang CI, and for any test that touches plugins.
---

# Write Stable Tests

Apply this Skill after `develop-lithe`. Its purpose is to make a broken test
fail locally with a useful diagnostic instead of waiting for a CI job timeout.

## Local verification ownership

Follow [develop-lithe](../develop-lithe/references/verification.md#本地只跑相关的): run only affected packages and cases locally. The lead coordinates builds, including timing, screenshot and benchmark runners. Delegates return suggested commands unless assigned a specific check. Leave full-suite coverage to Desktop CI.

## Toolchain boundaries

- Viva desktop timing uses Go, Node.js and `scripts/desktop/desktop-go.sh`
  (macOS: `zsh`; Windows: PowerShell + Git Bash). Reuse an existing matching
  Core build instead of triggering cold builds.
- Day-to-day verification runs on macOS; Desktop CI covers Windows. Use a real
  Windows machine only when [debug-windows](../debug-windows/SKILL.md) applies.
- `DesktopGo` is the only supported Windows timing scope. Run Rust tests in the
  linked external Core checkout under its own rules.

## Read the platform guidance

- Windows desktop Go and Core Rust details:
  [references/windows-and-rust.md](references/windows-and-rust.md).
- HTML/JUnit reports, performance budgets and CI artifacts:
  [references/test-reporting.md](references/test-reporting.md).
- UI changes: follow [interface.md](../develop-lithe/references/interface.md) (headless scenarios + attached
  PNG screenshots). Timing reports alone are not UI evidence.

## Preserve these invariants

- Every wait has an explicit local deadline. The CI step timeout is never the
  first mechanism capable of terminating a stuck test.
- Do not use real-time sleeps to synchronize state. Inject a clock, scheduler,
  event, continuation, channel, or controllable test double.
- Do not move a blocking wait into a detached task merely to make an async test
  compile. Blocking a cooperative executor or main/UI thread is forbidden.
- Every spawned task, timer, process, thread, continuation, stream, and gate has
  one owner and a cleanup path that runs after assertion failures as well as
  success. Prefer `defer` or the framework's teardown mechanism.
- A concurrency test describes and controls its event order: operation starts,
  reaches the synchronization point, is released or cancelled, and terminates.
- Polling is a last resort. It must use a monotonic deadline, produce a useful
  timeout diagnostic, and poll an observable boundary rather than private state.
- Unit tests do not depend on real network services, installed developer tools,
  machine speed, personal paths, or wall-clock time. Put unavoidable external
  dependencies in an explicitly identified integration test.
- Assert observable behavior. Do not weaken production behavior, expose private
  state solely for a test, or delete a test to satisfy the stability gate.

## Viva Go test pitfalls

- Run UI/widget tests with `-tags dev` so Viva's strict attribute and nameless-leaf
  checks fire instead of silently passing until dev/runtime panic.
- Wait for the specific operation boundary (`settleUntil` / busy-clear / modal layout
  ready), not an unbounded `settle()` over unrelated background tasks; before clicking
  inside a centered modal, wait for async content that changes its geometry.
- Never call `t.Fatalf` / `t.FailNow` inside a background goroutine or async callback;
  record the error and assert on the main test goroutine.
- Exercise real UI input (`driver.Type`, `driver.Key`, `sendClick`) rather than
  bypassing widget/shortcut/overlay routing by calling internal handlers directly.

## Plugins in host tests

Tests in this repository and in the Core repository have zero dependency on any
concrete plugin. The definitions, the allowed inputs and the self-check command
are in [plugin architecture](../develop-lithe/references/plugin-architecture.md),
“插件归属与宿主零依赖”; this section only
states what that means for writing a test.

- A host test never reads a concrete plugin's package, repository checkout,
  build output or manifest, whether through an environment variable, a fixed
  path, a download or a Git submodule. It never uses a real plugin ID and never
  asserts what a concrete plugin does.
- To exercise a generic extension point, write a synthetic manifest inline in
  the test with an obviously fictional ID such as `dev.lithe.test.<name>`, and
  back it with a test double you control. Core contract fixtures (through
  `LITHE_PLUGIN_CONTRACT_DIR`) and the marketplace index snapshot are the only
  other plugin inputs; assertions on the snapshot apply a rule to every entry,
  never to one entry by ID.
- A test that needs a real plugin is a plugin test. It lives in that plugin's
  repository and runs in that repository's CI against a pinned host or Core
  version. Skipping it when the plugin is absent does not make it acceptable in
  the host: it keeps plugin knowledge in the host and never runs in CI.

## Required workflow

1. Read the changed behavior, implementation, and nearby tests. Identify every
   asynchronous boundary and resource whose completion the test will await.
2. Choose deterministic synchronization before writing assertions. For a race
   regression, write the intended event sequence explicitly in the test or its
   test-double names.
3. Run the fast static gate and inspect its coverage before the test suite:

   ```bash
   ./.agents/skills/write-stable-tests/scripts/verify-test-stability.sh
   ./.agents/skills/write-stable-tests/scripts/verify-test-stability.sh --base origin/main
   ```

   On Windows use:

   ```powershell
   ./.agents/skills/write-stable-tests/scripts/verify-test-stability.ps1
   ./.agents/skills/write-stable-tests/scripts/verify-test-stability.ps1 -BaseRevision origin/main
   ```

   Without `--base` the gate compares the working tree with `HEAD`; with
   `--base` it compares the committed `HEAD` (or `--head`) with that revision,
   so use the reviewed revisions for local validation. Desktop CI checks the
   PR base against the tested merge commit, or the previous and current
   `main` revisions on push. A manual run has no event baseline.
   The gate is a ratchet on
   blocking patterns in test code: a pattern is new when the base revision has
   no line with the same rule, enclosing test declaration, and statement text.
   Moving a test between files or re-indenting it is therefore not a violation,
   while adding a second sleep to a test that already had one is. After
   changing the gate scripts, run their self-test:

   ```bash
   node .agents/skills/write-stable-tests/scripts/test-verify-test-stability.mjs
   node --test --test-timeout=60000 --test-concurrency=1 .agents/skills/write-stable-tests/scripts/test-go-timing.mjs .agents/skills/write-stable-tests/scripts/test-windows-timing.mjs
   ```

   The static scanner enforces ratchet rules on `desktop/**/*_test.go`, `module/**/*_test.go`
   (`go-real-sleep`, `go-fatal-in-goroutine`) and `**/*.rs` (`rust-real-sleep`,
   `rust-unbounded-receive`), ignoring comments and string literals. A scope with
   no applicable Go or Rust test files prints `N/A` rather than a passed check.
   Static scanning complements — and does not replace — manual review of waits,
   cancellation, cleanup, `-tags dev`, `-race`, and the timing runners below.

4. Select the runner for the changed tests. Use the linked Core checkout for
   Rust. For repository Node tests, use `node --test --test-timeout=60000 <files>`
   and inspect the executed cases and skips. For desktop Go, run the applicable
   platform harness and confirm the changed tests ran in its HTML and JUnit reports.

   ```bash
   ./.agents/skills/write-stable-tests/scripts/test-stability-macos.sh --package ./internal/workbench --filter '^TestName$'
   ```

   ```powershell
   ./.agents/skills/write-stable-tests/scripts/test-stability-windows.ps1 -Scope DesktopGo -GoPackages ./internal/workbench -GoTestPattern '^TestName$'
   ```

   Always pass explicit affected packages (`--package` on macOS, `-GoPackages`
   on Windows). A test name alone does not limit compilation to one package.
   Replace `TestName` with a real test name. Both wrappers pass `-tags=dev` for
   Viva attribute validation. Desktop CI runs the full package checks, including
   default-tag packages and both buildinfo modes. Do not repeat them locally.
   Local timing runs serially with `-count=1` and records each test's duration.
   Zero matches, an entirely skipped selection, unfinished tests, failures and
   budget overruns fail the runner. A suite deadline stops the process tree;
   individual durations are checked after Go reports them, rather than
   interrupting a buffered result.
   Parent and subtest durations overlap, so totals are not wall time.
   Unsupported scopes or missing desktop sources fail fast instead of passing
   as an empty lane.

5. Run the remaining targeted checks required by `develop-lithe`. Report local
   commands and executed cases separately from CI results for the current head.
   Identify missing coverage, including skipped platforms. For timed suites, report the HTML
   path and slowest changed tests. Open
   `.artifacts/test-stability/index.html` to review failures, module health, and
   performance warnings before handoff.

## Exceptions

Do not add a scanner exception merely to make the gate pass. If a real-time or
blocking primitive is unavoidable at a native synchronous boundary, keep it
off the cooperative executor, add a short local timeout, guarantee cleanup, and
place this annotation immediately above the relevant line:

```text
test-stability: allow(<rule-id>) reason: <why deterministic synchronization is impossible>
```

The reason must describe the architectural constraint, not restate the code.
New exceptions require explicit mention in the handoff.
