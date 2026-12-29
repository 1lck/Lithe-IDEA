#!/usr/bin/env bash
# Runs the Lithe workbench performance baseline (the ^BenchmarkWorkbench benchmarks of the
# workbench package and of the Agent Manager module's agentchat package: start, opening a project, the project tree, Find in Files, console output,
# an agent's streamed reply and typing in a file opened through the window) and reports the
# results against desktop/benchmarks/workbench-budgets.json.
#
# Usage:
#   scripts/desktop/perf/workbench-bench.sh run [--bench REGEX] [--count N] [--benchtime T]
#                                               [--large-bytes SIZE] [--out FILE] [--base FILE]
#   scripts/desktop/perf/workbench-bench.sh record --machine LABEL --kind physical|vm|software-gpu
#                                                  [--large-bytes SIZE] [--force]
#   scripts/desktop/perf/workbench-bench.sh compare BASE CANDIDATE
#   scripts/desktop/perf/workbench-bench.sh report FILE [--base FILE] [--count N]
#
# run     Runs the benchmarks, saves the raw output and a Markdown report under
#         .artifacts/workbench-perf.
# record  Runs the benchmarks with enough samples for history (count 6, benchtime 500ms) and appends
#         them to desktop/benchmarks/workbench-history/LABEL.jsonl with Viva's perfhistory tool. It
#         refuses to run on a loaded machine, because background load inflates every result.
# compare Runs perfhistory compare of CANDIDATE against BASE (threshold 15%, ignoring results under
#         20 ns) and prints the budget report of CANDIDATE.
# report  Prints the budget report of an existing benchmark output file.
#
# The benchmarks link the Rust Core, so they run through scripts/desktop/desktop-go.sh, which
# builds the pinned Core first when it is missing. They drive the window without a screen: process
# start, the native window, the GPU and Git are not part of what they measure.
#
# Results are reports. A result over its budget never fails this script; a benchmark that fails
# (including when Go exits 0 after a -count > 1 subbenchmark fails), misses samples, does not
# compile, panics or cannot be read does. The baseline is not part of required CI: run it
# locally when you change what it measures. Record only on an idle machine, with nothing else
# running, and use the same machine and kind for every entry of one history file.
#
# LITHE_EDITOR_PERF_LARGE_BYTES (for example 10MiB, default 10 MiB) sets the size of the large
# document BenchmarkWorkbenchType opens; --large-bytes exports it for the run.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
ROOT_DIR="$(cd "$SCRIPT_DIR/../../.." && pwd -P)"

# perf-bench-lib.sh reads these.
# shellcheck disable=SC2034
{
    PERF_NAME=workbench-bench
    PERF_TITLE='Workbench performance report'
    PERF_DEFAULT_BENCH='^BenchmarkWorkbench'
    PERF_PACKAGES=(./internal/workbench ../module/agent-manager/internal/agentchat)
    PERF_LINKS_CORE=true
    PERF_OUT_DIR="$ROOT_DIR/.artifacts/workbench-perf"
    PERF_BUDGETS="$ROOT_DIR/desktop/benchmarks/workbench-budgets.json"
    PERF_HISTORY_DIR="$ROOT_DIR/desktop/benchmarks/workbench-history"
}

# The module is benchmarked with this checkout's desktop packages, which its workspace adds.
export GOWORK="$ROOT_DIR/module/agent-manager/go.work"

# shellcheck source=scripts/desktop/perf/perf-bench-lib.sh
source "$SCRIPT_DIR/perf-bench-lib.sh"

perf_bench_main "$@"
