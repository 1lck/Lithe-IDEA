#!/usr/bin/env bash
# The commands shared by the performance baselines of the Viva desktop client: run, record,
# compare and report. A baseline's own script (editor-bench.sh, workbench-bench.sh) sets the
# variables below, sources this file and calls perf_bench_main "$@".
#
#   PERF_NAME           name of the calling script without .sh, for messages and usage
#   PERF_TITLE          heading of the Markdown report
#   PERF_DEFAULT_BENCH  -bench regular expression that selects the whole baseline
#   PERF_PACKAGES       array of packages, relative to desktop/
#   PERF_LINKS_CORE     true when the packages link the Rust Core, so go runs through
#                       scripts/desktop/desktop-go.sh with the release Core; false runs go
#                       directly
#   PERF_OUT_DIR        where the raw outputs and reports of a run go (under .artifacts)
#   PERF_BUDGETS        budget file the report judges against
#   PERF_HISTORY_DIR    directory of the recorded history, one LABEL.jsonl per machine
#
# Results are reports. A result over its budget never fails a script; a benchmark that fails
# (including when Go exits 0 after a -count > 1 subbenchmark fails), misses samples, does not
# compile, panics or cannot be read does.

: "${PERF_NAME:?}" "${PERF_TITLE:?}" "${PERF_DEFAULT_BENCH:?}" "${PERF_PACKAGES:?}" "${PERF_LINKS_CORE:?}"
: "${PERF_OUT_DIR:?}" "${PERF_BUDGETS:?}" "${PERF_HISTORY_DIR:?}"

PERF_LIB_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
ROOT_DIR="$(cd "$PERF_LIB_DIR/../../.." && pwd -P)"

# Runs go test in desktop/ the way the baseline's packages need. A baseline that links the Core
# links its release build, the one a packaged application has: desktop-go.sh links the
# unoptimized development build unless told otherwise, and that build is many times slower on
# everything that crosses into the Core.
run_go_test() {
    if [[ "$PERF_LINKS_CORE" == true ]]; then
        LITHE_DESKTOP_CORE_PROFILE=release "$ROOT_DIR/scripts/desktop/desktop-go.sh" test "$@"
    else
        go -C "$ROOT_DIR/desktop" test "$@"
    fi
}

usage() {
    cat >&2 <<EOF
Usage:
  ${PERF_NAME}.sh run [--bench REGEX] [--count N] [--benchtime T] [--large-bytes SIZE]
                      [--out FILE] [--base FILE]
  ${PERF_NAME}.sh record --machine LABEL --kind physical|vm|software-gpu
                         [--large-bytes SIZE] [--force]
  ${PERF_NAME}.sh compare BASE CANDIDATE
  ${PERF_NAME}.sh report FILE [--base FILE] [--count N]

Defaults for run: --bench '${PERF_DEFAULT_BENCH}' --count 1 --benchtime 200ms.
Results are reports: a budget overrun never fails the script, while benchmark failures or missing samples do.
record must run on an idle machine; --force skips the load check.
EOF
}

usage_error() {
    printf '%s: %s\n\n' "$PERF_NAME" "$1" >&2
    usage
    exit 2
}

die() {
    printf '%s: %s\n' "$PERF_NAME" "$1" >&2
    exit 1
}

require_tool() {
    if ! command -v "$1" >/dev/null 2>&1; then
        die "$1 is required but was not found on PATH. $2"
    fi
}

# An option needs a non-empty value: $1 is the option, $2 its value.
require_value() {
    if [[ $# -lt 2 || -z "$2" ]]; then
        usage_error "$1 requires a value"
    fi
}

require_file() {
    if [[ ! -f "$1" ]]; then
        die "$2 not found: $1"
    fi
}

# Prints a path as absolute, so it stays valid when a tool runs in another directory.
absolute_path() {
    printf '%s/%s\n' "$(cd "$(dirname "$1")" && pwd -P)" "$(basename "$1")"
}

load_average_1m() {
    case "$(uname -s)" in
        Darwin) LC_ALL=C sysctl -n vm.loadavg | awk '{ print $2 }' ;;
        Linux) awk '{ print $1 }' /proc/loadavg ;;
        *) return 1 ;;
    esac
}

cpu_count() {
    case "$(uname -s)" in
        Darwin) sysctl -n hw.ncpu ;;
        *) nproc ;;
    esac
}

# Refuses to record on a loaded machine: Viva measured a 35 us result becoming 134 us at load 10,
# so a baseline recorded under load would hide or invent regressions.
require_idle_machine() {
    local force="$1"
    local load cores threshold
    if [[ "$force" == true ]]; then
        printf '%s: --force given, skipping the idle machine check.\n' "$PERF_NAME" >&2
        return 0
    fi
    load="$(load_average_1m)" || die 'Cannot read the 1-minute load average. Run on an idle machine and pass --force to skip this check.'
    cores="$(cpu_count)" || die 'Cannot read the CPU count. Run on an idle machine and pass --force to skip this check.'
    if [[ ! "$load" =~ ^[0-9]+([.][0-9]+)?$ || ! "$cores" =~ ^[0-9]+$ ]]; then
        die "Unrecognised load '$load' or CPU count '$cores'. Run on an idle machine and pass --force to skip this check."
    fi
    threshold="$(awk -v cores="$cores" 'BEGIN { printf "%.2f", cores / 4 }')"
    if awk -v load="$load" -v threshold="$threshold" 'BEGIN { exit !(load + 0 > threshold + 0) }'; then
        die "The 1-minute load average is $load on $cores cores (limit $threshold). A loaded machine inflates results (Viva measured 35 us becoming 134 us at load 10), so a recorded baseline would be wrong. Close other work and retry, or pass --force to record anyway."
    fi
}

verify_bench_output() {
    local file="$1" count="${2:-}"
    local args=(--check)
    if [[ -n "$count" ]]; then
        args+=(--count "$count")
    fi
    node "$PERF_LIB_DIR/editor-perf-report.mjs" "${args[@]}" "$file"
}

# Runs the benchmarks and saves the raw output. A benchmark that fails to build or panics makes
# go test fail, and pipefail turns that into a failure of this script; verify_bench_output also
# catches subbenchmark failures or missing samples where go test still exits 0.
run_benchmarks() {
    local bench="$1" count="$2" benchtime="$3" large_bytes="$4" out="$5"
    mkdir -p "$(dirname "$out")"
    if [[ -n "$large_bytes" ]]; then
        export LITHE_EDITOR_PERF_LARGE_BYTES="$large_bytes"
    fi
    printf 'Running %s (count %s, benchtime %s) into %s\n' "$bench" "$count" "$benchtime" "$out" >&2
    if ! run_go_test -run '^$' -bench "$bench" -benchmem -count "$count" \
        -benchtime "$benchtime" -timeout 60m "${PERF_PACKAGES[@]}" | tee "$out"; then
        die "go test failed; the output so far is in $out"
    fi
    if ! verify_bench_output "$out" "$count"; then
        die "benchmark output failed validation; the raw output is in $out"
    fi
}

render_report() {
    local candidate="$1" base="${2:-}" count="${3:-}"
    local args=(--budgets "$PERF_BUDGETS" --title "$PERF_TITLE")
    if [[ -n "$base" ]]; then
        args+=(--base "$base")
    fi
    if [[ -n "$count" ]]; then
        args+=(--count "$count")
    fi
    node "$PERF_LIB_DIR/editor-perf-report.mjs" "${args[@]}" "$candidate"
}

# Prints the report and saves it next to the raw output atomically once generation succeeds.
write_report() {
    local out="$1" base="${2:-}" count="${3:-}"
    local report="${out%.txt}.md"
    local tmp
    tmp="$(mktemp "${report}.XXXXXX")"
    if ! render_report "$out" "$base" "$count" > "$tmp"; then
        rm -f "$tmp"
        die "failed to generate report for $out"
    fi
    mv -f "$tmp" "$report"
    cat "$report"
    printf 'Report written to %s\n' "$report" >&2
}

timestamp() {
    date -u +%Y%m%dT%H%M%SZ
}

cmd_run() {
    local bench="$PERF_DEFAULT_BENCH" count=1 benchtime=200ms large_bytes='' out='' base=''
    while [[ $# -gt 0 ]]; do
        case "$1" in
            --bench) require_value "$@"; bench="$2"; shift 2 ;;
            --count) require_value "$@"; count="$2"; shift 2 ;;
            --benchtime) require_value "$@"; benchtime="$2"; shift 2 ;;
            --large-bytes) require_value "$@"; large_bytes="$2"; shift 2 ;;
            --out) require_value "$@"; out="$2"; shift 2 ;;
            --base) require_value "$@"; base="$2"; shift 2 ;;
            *) usage_error "Unknown option for run: $1" ;;
        esac
    done
    if [[ ! "$count" =~ ^[1-9][0-9]*$ ]]; then
        usage_error "--count must be a positive integer, not $count"
    fi
    require_tool go 'Install Go (see desktop/go.mod for the version).'
    require_tool node 'Install Node.js; the report generator needs it.'
    if [[ -n "$base" ]]; then
        require_file "$base" 'Base file'
        if ! verify_bench_output "$base"; then
            die "base benchmark output is invalid: $base"
        fi
    fi
    if [[ -z "$out" ]]; then
        out="$PERF_OUT_DIR/run-$(timestamp).txt"
    fi
    run_benchmarks "$bench" "$count" "$benchtime" "$large_bytes" "$out"
    write_report "$out" "$base" "$count"
}

cmd_record() {
    local machine='' kind='' large_bytes='' force=false
    while [[ $# -gt 0 ]]; do
        case "$1" in
            --machine) require_value "$@"; machine="$2"; shift 2 ;;
            --kind) require_value "$@"; kind="$2"; shift 2 ;;
            --large-bytes) require_value "$@"; large_bytes="$2"; shift 2 ;;
            --force) force=true; shift ;;
            *) usage_error "Unknown option for record: $1" ;;
        esac
    done
    if [[ -z "$machine" ]]; then
        usage_error 'record requires --machine LABEL'
    fi
    if [[ ! "$machine" =~ ^[A-Za-z0-9._-]+$ ]]; then
        usage_error "--machine must contain only letters, digits, dot, underscore and dash, not $machine"
    fi
    case "$kind" in
        physical | vm | software-gpu) ;;
        *) usage_error 'record requires --kind physical, vm or software-gpu' ;;
    esac
    require_tool go 'Install Go (see desktop/go.mod for the version).'
    require_tool node 'Install Node.js; the report generator needs it.'
    require_idle_machine "$force"

    local out
    out="$PERF_OUT_DIR/record-$(timestamp).txt"
    run_benchmarks "$PERF_DEFAULT_BENCH" 6 500ms "$large_bytes" "$out"
    mkdir -p "$PERF_HISTORY_DIR"
    go -C "$ROOT_DIR/desktop" run github.com/vivaui/viva/tools/perfhistory record \
        -machine "$machine" -kind "$kind" -dir "$PERF_HISTORY_DIR" < "$out"
    printf 'Appended the run to %s/%s.jsonl\n' "$PERF_HISTORY_DIR" "$machine" >&2
    write_report "$out" '' 6
}

cmd_compare() {
    if [[ $# -ne 2 ]]; then
        usage_error 'compare needs BASE and CANDIDATE'
    fi
    local base="$1" candidate="$2"
    require_tool go 'Install Go (see desktop/go.mod for the version).'
    require_tool node 'Install Node.js; the report generator needs it.'
    require_file "$base" 'Base file'
    require_file "$candidate" 'Candidate file'
    if ! verify_bench_output "$base"; then
        die "base benchmark output is invalid: $base"
    fi
    if ! verify_bench_output "$candidate"; then
        die "candidate benchmark output is invalid: $candidate"
    fi

    # The tool runs in desktop/, so a relative base path must be made absolute first.
    local base_path status=0
    base_path="$(absolute_path "$base")"
    go -C "$ROOT_DIR/desktop" run github.com/vivaui/viva/tools/perfhistory compare \
        -threshold 0.15 -min-ns 20 "$base_path" < "$candidate" || status=$?
    if [[ "$status" -eq 1 ]]; then
        printf '%s\n' 'perfhistory found regressions; this is a report, not a gate' >&2
    elif [[ "$status" -ne 0 ]]; then
        die "perfhistory failed with exit status $status"
    fi
    render_report "$candidate" "$base"
}

cmd_report() {
    local file='' base='' count=''
    while [[ $# -gt 0 ]]; do
        case "$1" in
            --base) require_value "$@"; base="$2"; shift 2 ;;
            --count) require_value "$@"; count="$2"; shift 2 ;;
            -*) usage_error "Unknown option for report: $1" ;;
            *)
                if [[ -n "$file" ]]; then
                    usage_error "Unexpected extra argument: $1"
                fi
                file="$1"
                shift
                ;;
        esac
    done
    if [[ -z "$file" ]]; then
        usage_error 'report needs FILE'
    fi
    if [[ -n "$count" && ! "$count" =~ ^[1-9][0-9]*$ ]]; then
        usage_error "--count must be a positive integer, not $count"
    fi
    require_tool node 'Install Node.js; the report generator needs it.'
    require_file "$file" 'Benchmark output'
    if [[ -n "$base" ]]; then
        require_file "$base" 'Base file'
    fi
    render_report "$file" "$base" "$count"
}

perf_bench_main() {
    local command="${1:-}"
    if [[ $# -gt 0 ]]; then
        shift
    fi
    case "$command" in
        run) cmd_run "$@" ;;
        record) cmd_record "$@" ;;
        compare) cmd_compare "$@" ;;
        report) cmd_report "$@" ;;
        help | -h | --help | '')
            usage
            exit 2
            ;;
        *) usage_error "Unknown command: $command" ;;
    esac
}

