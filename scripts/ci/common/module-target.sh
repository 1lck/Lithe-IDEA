# shellcheck shell=bash
# Sourced from a module root. Keep Go's host environment intact for tools and probes.
: "${mode:?Set the module build mode before loading module-target.sh}"
host_os=$(go env GOHOSTOS | tr -d '\r')
host_arch=$(go env GOHOSTARCH | tr -d '\r')
host_target=$host_os-$host_arch
target=${LITHE_MODULE_TARGET:-$host_target}
if [[ $(go env GOOS | tr -d '\r')-$(go env GOARCH | tr -d '\r') != "$host_target" || ${TARGET:-$target} != "$target" ]]; then
    echo "Unset GOOS/GOARCH and check TARGET against the module target $target." >&2
    exit 2
fi
if [[ -n ${LITHE_MODULE_TARGET:-} ]]; then
    case "$host_os:$target" in
        linux:darwin-arm64|linux:darwin-amd64|linux:linux-arm64|linux:linux-amd64|linux:windows-amd64) ;;
        *) echo "Unsupported Linux module build: $host_target -> $target" >&2; exit 2 ;;
    esac
    if [[ $host_target != "$target" && $mode != package && $mode != build ]]; then
        echo "Run $mode on $target. Cross-builds only support packaging." >&2
        exit 2
    fi
fi
os=${target%-*}
arch=${target#*-}
case "$arch" in
    amd64) cpu=x86_64; apple_arch=x86_64 ;;
    arm64) cpu=aarch64; apple_arch=arm64 ;;
    *) echo "Unsupported architecture: $arch" >&2; exit 2 ;;
esac
if [[ $host_os == windows ]]; then PYTHON=${PYTHON:-python}; fi
# Module scripts use the host interpreter even when targeting Windows.
# shellcheck disable=SC2034
python=${PYTHON:-python3}

module_sign_macos() {
    if [[ $host_os == darwin ]]; then
        codesign --force --sign - --timestamp=none "$1"
        codesign --verify --strict "$1"
    else
        rcodesign -C /dev/null sign --timestamp-url none "$1"
        rcodesign print-signature-info "$1" | grep -F 'CodeSignatureFlags(ADHOC'
    fi
}

module_apple_link() {
    local output=$1
    shift
    if [[ $host_os == darwin ]]; then
        xcrun clang -arch "$apple_arch" -mmacosx-version-min=13.0 -Wl,-adhoc_codesign "$@" -o "$output"
        codesign --verify --strict "$output"
        [[ $(lipo -archs "$output") == "$apple_arch" ]]
    else
        LITHE_CORE_TARGET=$cpu-apple-darwin MACOSX_DEPLOYMENT_TARGET=13.0 \
            ../../scripts/desktop/darwin-cc.sh -Wl,-adhoc_codesign "$@" -o "$output"
        module_sign_macos "$output"
    fi
}

# Only scope these settings to the target Go build. Host tests use their own compiler.
module_go_build() (
    export GOOS=$os GOARCH=$arch
    if [[ -z ${LITHE_MODULE_TARGET:-} ]]; then exec "$@"; fi
    export CGO_ENABLED=1
    case "$os" in
        darwin)
            export LITHE_CORE_TARGET=$cpu-apple-darwin MACOSX_DEPLOYMENT_TARGET=13.0
            export CGO_LDFLAGS="${CGO_LDFLAGS:-} \"$SDKROOT/libclang_rt.osx.a\""
            export CC="\"$PWD/../../scripts/desktop/darwin-cc.sh\"" ;;
        linux)
            export LITHE_CORE_TARGET=$cpu-unknown-linux-gnu LITHE_ZIG_TARGET=$cpu-linux-gnu.2.28
            export CC="\"$PWD/../../scripts/desktop/zig-cc.sh\"" ;;
        windows) export CC=x86_64-w64-mingw32-gcc ;;
    esac
    exec "$@"
)
