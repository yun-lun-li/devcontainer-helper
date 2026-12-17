#!/bin/sh
set -eu

script_dir="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"

if [ -f "$script_dir/install-skill.sh" ]; then
    /bin/sh "$script_dir/install-skill.sh"
fi

resolve_herdr_bin() {
    if [ -n "${HERDR_BIN:-}" ] && [ -x "$HERDR_BIN" ]; then
        printf '%s\n' "$HERDR_BIN"
        return 0
    fi
    if bin="$(command -v herdr-core 2>/dev/null)"; then
        printf '%s\n' "$bin"
        return 0
    fi
    if bin="$(command -v hc 2>/dev/null)"; then
        printf '%s\n' "$bin"
        return 0
    fi
    return 1
}

resolve_shell() {
    case "${SHELL:-}" in
        ""|*/sh) ;;
        *)
            if [ -x "$SHELL" ]; then
                printf '%s\n' "$SHELL"
                return 0
            fi
            ;;
    esac
    if bash_path="$(command -v bash 2>/dev/null)"; then
        printf '%s\n' "$bash_path"
        return 0
    fi
    command -v sh 2>/dev/null || printf '/bin/sh\n'
}

if herdr_bin="$(resolve_herdr_bin)"; then
    herdr_shell="$(resolve_shell)"
    "$herdr_bin" server stop </dev/null >/dev/null 2>&1 || true
    SHELL="$herdr_shell" "$herdr_bin" server start </dev/null >/dev/null 2>&1 || true
fi
