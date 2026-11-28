#!/bin/sh
set -eu

install_dependencies() {
    if command -v curl >/dev/null 2>&1 &&
       command -v tar >/dev/null 2>&1 &&
       command -v gzip >/dev/null 2>&1 &&
       [ -d /etc/ssl/certs ] &&
       command -v ps >/dev/null 2>&1 &&
       ps --version >/dev/null 2>&1; then
        return
    fi

    if command -v apt-get >/dev/null 2>&1; then
        export DEBIAN_FRONTEND=noninteractive
        apt-get update
        apt-get install -y --no-install-recommends curl ca-certificates tar gzip procps
    elif command -v apk >/dev/null 2>&1; then
        apk add --no-cache curl ca-certificates tar gzip procps
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y curl ca-certificates tar gzip procps-ng
    elif command -v yum >/dev/null 2>&1; then
        yum install -y curl ca-certificates tar gzip procps-ng
    else
        echo "ERROR: Unsupported package manager" >&2
        exit 1
    fi
}

install_dependencies
umask 022
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
curl -fsSL --retry 3 https://chatgpt.com/codex/install.sh -o "$TMP_DIR/install.sh"
HOME="$TMP_DIR" \
CODEX_HOME="/usr/local/share/codex" \
CODEX_INSTALL_DIR="/usr/local/bin" \
CODEX_NON_INTERACTIVE=1 \
CODEX_RELEASE="${CODEXVERSION:-latest}" \
sh "$TMP_DIR/install.sh"
/usr/local/bin/codex --version

sh ./configure.sh
