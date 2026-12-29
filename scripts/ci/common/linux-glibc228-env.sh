#!/usr/bin/env bash
# Manages and runs commands inside the pinned AlmaLinux 8.10 (glibc 2.28) build container so
# Linux Rust Core archives, helper binaries, and cgo-linked desktop packages stay compatible
# with distributions shipping glibc 2.28+ (such as UOS 1070, Kylin V10, Debian 10+, Ubuntu 20.04+).
#
# Usage:
#   scripts/ci/common/linux-glibc228-env.sh glibc
#   scripts/ci/common/linux-glibc228-env.sh prepare
#   scripts/ci/common/linux-glibc228-env.sh exec [--] <command> [args...]
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd -P)"
TARGET_GLIBC="2.28"
BASE_IMAGE="${LITHE_LINUX_GLIBC228_BASE_IMAGE:-almalinux:8.10}"
IMAGE_TAG="${LITHE_LINUX_GLIBC228_IMAGE:-lithe-linux-glibc228-build:almalinux-8.10}"

usage() {
    cat >&2 <<'EOF'
Usage:
  linux-glibc228-env.sh glibc
  linux-glibc228-env.sh prepare
  linux-glibc228-env.sh exec [--] <command> [args...]
EOF
}

require_docker() {
    if ! command -v docker >/dev/null 2>&1; then
        printf '%s\n' 'docker is required for the Linux glibc 2.28 build container.' >&2
        exit 1
    fi
}

normalize_path() {
    local p="$1"
    while [[ "$p" != "/" && "$p" == */ ]]; do
        p="${p%/}"
    done
    printf '%s\n' "$p"
}

is_under() {
    local child parent
    child="$(normalize_path "$1")"
    parent="$(normalize_path "$2")"
    [[ "$child" == "$parent" || "$child" == "$parent"/* ]]
}

RW_MOUNTS=()
RO_MOUNTS=()

add_rw_mount() {
    local dir
    dir="$(normalize_path "$1")"
    [[ -n "$dir" ]] || return 0
    local existing
    for existing in "${RW_MOUNTS[@]+"${RW_MOUNTS[@]}"}"; do
        if is_under "$dir" "$existing"; then
            return 0
        fi
    done
    RW_MOUNTS+=("$dir")
}

add_ro_mount() {
    local dir
    dir="$(normalize_path "$1")"
    [[ -n "$dir" && -d "$dir" ]] || return 0
    local existing
    for existing in "${RW_MOUNTS[@]+"${RW_MOUNTS[@]}"}"; do
        if is_under "$dir" "$existing"; then
            return 0
        fi
    done
    for existing in "${RO_MOUNTS[@]+"${RO_MOUNTS[@]}"}"; do
        if is_under "$dir" "$existing"; then
            return 0
        fi
    done
    RO_MOUNTS+=("$dir")
}

is_system_bin_dir() {
    case "$(normalize_path "$1")" in
        /usr/bin|/bin|/usr/sbin|/sbin|/usr/local/bin|/usr/local/sbin) return 0 ;;
        *) return 1 ;;
    esac
}

append_tool_path() {
    local dir="$1"
    [[ -n "$dir" && -d "$dir" ]] || return 0
    dir="$(normalize_path "$dir")"
    if is_system_bin_dir "$dir"; then
        return 0
    fi
    case ":$TOOL_PATH_PREFIX:" in
        *":$dir:"*) return 0 ;;
    esac
    if [[ -n "$TOOL_PATH_PREFIX" ]]; then
        TOOL_PATH_PREFIX="$TOOL_PATH_PREFIX:$dir"
    else
        TOOL_PATH_PREFIX="$dir"
    fi
}

prepare_image() {
    require_docker
    local host_uid host_gid host_user host_home
    host_uid="$(id -u)"
    host_gid="$(id -g)"
    host_user="$(id -un)"
    host_home="${HOME:-/tmp}"
    if [[ ! "$host_user" =~ ^[A-Za-z0-9._-]+$ ]]; then
        host_user="builder"
    fi

    docker build \
        --build-arg "HOST_UID=$host_uid" \
        --build-arg "HOST_GID=$host_gid" \
        --build-arg "HOST_USER=$host_user" \
        --build-arg "HOST_HOME=$host_home" \
        -t "$IMAGE_TAG" - >&2 <<EOF
FROM ${BASE_IMAGE}
ARG HOST_UID=1000
ARG HOST_GID=1000
ARG HOST_USER=builder
ARG HOST_HOME=/home/builder
RUN dnf -y module enable nodejs:22 && \
    dnf -y install --setopt=install_weak_deps=False \
      gcc binutils git-core ca-certificates nodejs tar gzip xz findutils diffutils which && \
    dnf clean all
RUN if ! getent group "\${HOST_GID}" >/dev/null 2>&1; then \
      groupadd -g "\${HOST_GID}" "\${HOST_USER}"; \
    fi && \
    if [ "\${HOST_UID}" != "0" ] && ! getent passwd "\${HOST_UID}" >/dev/null 2>&1; then \
      user_name="\${HOST_USER}"; \
      if getent passwd "\${user_name}" >/dev/null 2>&1; then user_name="lithebuilder"; fi; \
      useradd -M -d "\${HOST_HOME}" -g "\${HOST_GID}" -u "\${HOST_UID}" -s /bin/bash "\${user_name}"; \
    fi && \
    mkdir -p "\${HOST_HOME}" && \
    chown "\${HOST_UID}:\${HOST_GID}" "\${HOST_HOME}"
EOF

    local actual_glibc
    actual_glibc="$(docker run --rm "$IMAGE_TAG" getconf GNU_LIBC_VERSION | tr -d '\r')"
    if [[ "$actual_glibc" != "glibc $TARGET_GLIBC" ]]; then
        printf 'Expected glibc %s inside %s, got %s.\n' "$TARGET_GLIBC" "$IMAGE_TAG" "$actual_glibc" >&2
        exit 1
    fi
    docker run --rm "$IMAGE_TAG" bash -c 'command -v gcc node git >/dev/null && gcc --version | head -n1 && node --version && git --version' >&2
}

exec_in_container() {
    if [[ "${1:-}" == "--" ]]; then
        shift
    fi
    if [[ $# -eq 0 ]]; then
        usage
        exit 2
    fi
    require_docker

    if ! docker image inspect "$IMAGE_TAG" >/dev/null 2>&1; then
        if [[ "${LITHE_LINUX_BUILD_NO_AUTO_PREPARE:-0}" == "1" ]]; then
            printf 'Container image %s is missing and LITHE_LINUX_BUILD_NO_AUTO_PREPARE=1 is set.\n' "$IMAGE_TAG" >&2
            exit 1
        fi
        prepare_image
    fi

    local host_home work_dir
    host_home="$(normalize_path "${HOME:-/tmp}")"
    work_dir="$(cd "$PWD" && pwd -P)"

    add_rw_mount "$ROOT_DIR"
    add_rw_mount "$host_home"
    add_rw_mount "$work_dir"

    if [[ -n "${LITHE_CORE_RUST_DIR:-}" && -d "${LITHE_CORE_RUST_DIR}" ]]; then
        add_rw_mount "$(cd "$LITHE_CORE_RUST_DIR" && pwd -P)"
    fi

    # Scan command arguments for --out <dir> or --out=<dir> so out-of-tree outputs remain writable.
    local prev_arg="" arg out_dir
    for arg in "$@"; do
        out_dir=""
        if [[ "$prev_arg" == "--out" ]]; then
            out_dir="$arg"
        elif [[ "$arg" == --out=* ]]; then
            out_dir="${arg#--out=}"
        fi
        if [[ -n "$out_dir" ]]; then
            mkdir -p "$out_dir"
            add_rw_mount "$(cd "$out_dir" && pwd -P)"
        fi
        prev_arg="$arg"
    done

    TOOL_PATH_PREFIX=""
    if command -v go >/dev/null 2>&1; then
        local host_goroot host_gocache host_gomodcache
        host_goroot="$(go env GOROOT || true)"
        host_gocache="$(go env GOCACHE || true)"
        host_gomodcache="$(go env GOMODCACHE || true)"
        if [[ -n "$host_goroot" && -d "$host_goroot" ]]; then
            add_ro_mount "$host_goroot"
            append_tool_path "$host_goroot/bin"
        fi
        if [[ -n "$host_gocache" ]]; then
            mkdir -p "$host_gocache"
            add_rw_mount "$host_gocache"
        fi
        if [[ -n "$host_gomodcache" ]]; then
            mkdir -p "$host_gomodcache"
            add_rw_mount "$host_gomodcache"
        fi
    fi

    if command -v cargo >/dev/null 2>&1 || command -v rustc >/dev/null 2>&1; then
        local host_cargo_home host_rustup_home cargo_path rustc_path host_sysroot
        host_cargo_home="${CARGO_HOME:-$host_home/.cargo}"
        host_rustup_home="${RUSTUP_HOME:-$host_home/.rustup}"
        mkdir -p "$host_cargo_home" "$host_rustup_home"
        add_rw_mount "$host_cargo_home"
        add_rw_mount "$host_rustup_home"
        cargo_path="$(command -v cargo 2>/dev/null || true)"
        rustc_path="$(command -v rustc 2>/dev/null || true)"
        if [[ -n "$cargo_path" ]]; then
            append_tool_path "$(dirname "$cargo_path")"
        fi
        if [[ -n "$rustc_path" ]]; then
            append_tool_path "$(dirname "$rustc_path")"
            host_sysroot="$(rustc --print sysroot 2>/dev/null || true)"
            if [[ -n "$host_sysroot" && -d "$host_sysroot" ]]; then
                add_ro_mount "$host_sysroot"
            fi
        fi
    fi

    if [[ -n "${LITHE_REMOTE_SERVER_STAGE:-}" && -d "${LITHE_REMOTE_SERVER_STAGE}" ]]; then
        add_ro_mount "$(cd "$LITHE_REMOTE_SERVER_STAGE" && pwd -P)"
    fi

    local container_path="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
    if [[ -n "$TOOL_PATH_PREFIX" ]]; then
        container_path="$TOOL_PATH_PREFIX:$container_path"
    fi

    local docker_args=(
        run --rm --init
        --user "$(id -u):$(id -g)"
        -w "$work_dir"
        -e "HOME=$host_home"
        -e "PATH=$container_path"
        -e "GIT_CONFIG_COUNT=1"
        -e "GIT_CONFIG_KEY_0=safe.directory"
        -e "GIT_CONFIG_VALUE_0=*"
    )

    local m
    for m in "${RW_MOUNTS[@]+"${RW_MOUNTS[@]}"}"; do
        docker_args+=(-v "$m:$m")
    done
    for m in "${RO_MOUNTS[@]+"${RO_MOUNTS[@]}"}"; do
        docker_args+=(-v "$m:$m:ro")
    done

    local env_var
    for env_var in CARGO_HOME RUSTUP_HOME CARGO_INCREMENTAL CARGO_PROFILE_DEV_DEBUG \
        CARGO_PROFILE_RELEASE_BUILD_OVERRIDE_STRIP GOROOT GOCACHE GOMODCACHE \
        GOOS GOARCH GOFLAGS CGO_ENABLED CI GITHUB_ACTIONS TERM; do
        if [[ -n "${!env_var+x}" ]]; then
            docker_args+=(-e "$env_var")
        fi
    done

    local lithe_var
    while IFS= read -r lithe_var; do
        [[ -n "$lithe_var" ]] || continue
        docker_args+=(-e "$lithe_var")
    done < <(compgen -v LITHE_ || true)

    exec docker "${docker_args[@]}" "$IMAGE_TAG" "$@"
}

case "${1:-}" in
    glibc)
        if [[ $# -ne 1 ]]; then
            usage
            exit 2
        fi
        printf '%s\n' "$TARGET_GLIBC"
        ;;
    prepare)
        if [[ $# -ne 1 ]]; then
            usage
            exit 2
        fi
        prepare_image
        ;;
    exec)
        shift
        exec_in_container "$@"
        ;;
    *)
        usage
        exit 2
        ;;
esac
