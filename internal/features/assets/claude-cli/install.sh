#!/bin/sh
set -eu

install_dependencies() {
    if command -v apt-get >/dev/null 2>&1; then
        export DEBIAN_FRONTEND=noninteractive
        apt-get update
        apt-get install -y --no-install-recommends bash curl ca-certificates tar gzip coreutils libstdc++6
    elif command -v apk >/dev/null 2>&1; then
        apk add --no-cache bash curl ca-certificates tar gzip coreutils libgcc libstdc++
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y bash curl ca-certificates tar gzip coreutils libstdc++
    elif command -v yum >/dev/null 2>&1; then
        yum install -y bash curl ca-certificates tar gzip coreutils libstdc++
    else
        echo "ERROR: Unsupported package manager" >&2
        exit 1
    fi
}

install_dependencies
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
curl -fsSL --retry 3 https://claude.ai/install.sh -o "$TMP_DIR/install.sh"
# Stage the user-local installer output, then expose the binary to every container user.
HOME="$TMP_DIR" bash "$TMP_DIR/install.sh" "${VERSION:-latest}"
install -m 755 "$TMP_DIR/.local/bin/claude" /usr/local/bin/claude
/usr/local/bin/claude --version

sh ./configure.sh
