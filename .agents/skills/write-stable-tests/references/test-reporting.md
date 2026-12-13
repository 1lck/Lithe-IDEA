# Test Stability Reports

## Outputs

Every timing runner writes these artifacts below `.artifacts/test-stability/`:

- `index.html` is the current runner dashboard. Regenerate it locally to combine
  the selected reports as described below.
- `<lane>.html` is a self-contained report for one Go or Rust lane.
- `<lane>.junit.xml` is the standard CI and IDE interchange report.
- `<lane>.json` is the normalized machine-readable timing source.
- `<lane>.log`, when available, contains the raw runner output.

[Desktop CI](../../../../.github/workflows/desktop-ci.yml) attempts to upload
this directory as `core-cache-<OS>-<arch>` at the end of each platform job.
On macOS and Windows, `timing-wrapper.junit.xml` covers the wrapper fixtures.
Neither this file nor `core-cache.junit.xml` proves that application tests ran.
Inspect the test names and per-scenario files, and check the workflow logs
for skipped or interrupted steps. Screenshots use separate artifacts.

## Interpretation

The dashboard separates correctness from performance:

- `failed`, `error`, `timeout`, and `incomplete` are stability failures.
- A duration at or above `maxMs` exceeds the hard performance budget and is
  emitted as a JUnit failure even when the underlying assertion passed.
  A Rust case may carry its own `maxMs` for a scoped integration budget; otherwise
  the report-level value applies. HTML and JUnit use the same effective value.
- A passing case at or above `warnMs` but below `maxMs` stays green in JUnit.
  The dashboard counts it under performance warnings, separately from healthy
  passes. The total includes skipped cases and shows how many were skipped.
- Go records the elapsed time reported by `go test -json`, including both
  parent tests and subtests. Parent time already includes its children; sums of
  these rows are not wall-clock duration. Package names distinguish equal test
  names. Empty matches, all-skipped selections, unfinished cases, package failures and invalid output
  fail rather than producing an empty passing report. Output is capped at
  64 MiB. A failed or unconfirmed process-tree cleanup is a failure and is
  recorded explicitly; killing only the direct process is not proof the tree
  was cleaned up.

Module health is derived from Go package names and Rust crate/module paths. Do not infer a production bottleneck from one slow test.
First determine whether the cost is test setup, external I/O, subprocess work,
or the behavior under test, then optimize the owning boundary.

## Regenerating HTML

The timing runners regenerate their own reports automatically. To intentionally
rebuild a combined HTML and JUnit view from every JSON file in the directory,
run:

```bash
node .agents/skills/write-stable-tests/scripts/generate-test-report.mjs
```

For feature-gated Rust targets, pass `--no-default-features --features client,server`
to `run-rust-tests-with-timing.mjs`.
The runner forwards these flags to Cargo and records the selected features in
JSON so a passing client-only run cannot be mistaken for server coverage.
