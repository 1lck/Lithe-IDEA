#!/usr/bin/env bash
# Runs the Lithe editor performance baseline (the ^BenchmarkEditor benchmarks of the rope, syntax
# and editorview packages) and reports the results against desktop/benchmarks/editor-budgets.json.
#
# Usage:
#   scripts/desktop/perf/editor-bench.sh run [--bench REGEX] [--count N] [--benchtime T]
#                                            [--large-bytes SIZE] [--out FILE] [--base FILE]
#   scripts/desktop/perf/editor-bench.sh record --machine LABEL --kind physical|vm|software-gpu
#                                               [--large-bytes SIZE] [--force]
#   scripts/desktop/perf/editor-bench.sh compare BASE CANDIDATE
#   scripts/desktop/perf/editor-bench.sh report FILE [--base FILE] [--count N]
#
# run     Runs the benchmarks, saves the raw output and a Markdown report under .artifacts/editor-perf.
# record  Runs the benchmarks with enough samples for history (count 6, benchtime 500ms) and appends
#         them to desktop/benchmarks/history/LABEL.jsonl with Viva's perfhistory tool. It refuses to
#         run on a loaded machine, because background load inflates every result.
# compare Runs perfhistory compare of CANDIDATE against BASE (threshold 15%, ignoring results under
#         20 ns) and prints the budget report of CANDIDATE.
# report  Prints the budget report of an existing benchmark output file.
#
# Results are reports. A result over its budget never fails this script; a benchmark that fails
# (including when Go exits 0 after a -count > 1 subbenchmark fails), misses samples, does not
# compile, panics or cannot be read does. The baseline is not part of required CI: run it
# locally when you change the editor modules. Record only on an idle machine, with nothing else
# running, and use the same machine and kind for every entry of one history file.
#
# LITHE_EDITOR_PERF_LARGE_BYTES (for example 10MiB, default 10 MiB) sets the large document size;
# --large-bytes exports it for the run.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
ROOT_DIR="$(cd "$SCRIPT_DIR/../../.." && pwd -P)"

# perf-bench-lib.sh reads these.
# shellcheck disable=SC2034
{
    PERF_NAME=editor-bench
    PERF_TITLE='Editor performance report'
    PERF_DEFAULT_BENCH='^BenchmarkEditor'
    PERF_PACKAGES=(./internal/editor/rope ./internal/editor/syntax ./internal/editorview)
    PERF_LINKS_CORE=false
    PERF_OUT_DIR="$ROOT_DIR/.artifacts/editor-perf"
    PERF_BUDGETS="$ROOT_DIR/desktop/benchmarks/editor-budgets.json"
    PERF_HISTORY_DIR="$ROOT_DIR/desktop/benchmarks/history"
}

# shellcheck source=scripts/desktop/perf/perf-bench-lib.sh
source "$SCRIPT_DIR/perf-bench-lib.sh"

perf_bench_main "$@"
