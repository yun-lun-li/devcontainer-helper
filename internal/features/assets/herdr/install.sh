#!/bin/sh
set -eu

install_dependencies() {
    if command -v apt-get >/dev/null 2>&1; then
        export DEBIAN_FRONTEND=noninteractive
        apt-get update
        apt-get install -y --no-install-recommends curl ca-certificates tar gzip coreutils sed
    elif command -v apk >/dev/null 2>&1; then
        apk add --no-cache curl ca-certificates tar gzip coreutils sed
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y curl ca-certificates tar gzip coreutils sed
    elif command -v yum >/dev/null 2>&1; then
        yum install -y curl ca-certificates tar gzip coreutils sed
    else
        echo "ERROR: Unsupported package manager" >&2
        exit 1
    fi
}

install_dependencies
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
curl -fsSL --retry 3 https://releases.herdr.dev/core/install.sh -o "$TMP_DIR/install.sh"
HC_INSTALL_DIR=/usr/local/bin sh "$TMP_DIR/install.sh"
/usr/local/bin/herdr-core --version
