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

install_skill_assets() {
    script_dir="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
    share_dir="/usr/local/share/herdr-core"
    curl -fsSL --retry 3 \
        https://raw.githubusercontent.com/herdrdev/herdr-core/master/skills/herdr-core/SKILL.md \
        -o "$TMP_DIR/SKILL.md"
    install -d -m 755 "$share_dir/skills/herdr-core"
    install -m 644 "$TMP_DIR/SKILL.md" "$share_dir/skills/herdr-core/SKILL.md"
    install -m 755 "$script_dir/install-skill.sh" "$share_dir/install-skill.sh"
    install -m 755 "$script_dir/post-start.sh" "$share_dir/post-start.sh"

    remote_home="${_REMOTE_USER_HOME:-/root}"
    remote_user="${_REMOTE_USER:-}"
    agents_dir="$remote_home/.agents"
    skills_dir="$agents_dir/skills"
    target_dir="$skills_dir/herdr-core"
    target_file="$target_dir/SKILL.md"

    if [ -L "$agents_dir" ] || [ -L "$skills_dir" ] || [ -L "$target_dir" ] || [ -L "$target_file" ]; then
        return 0
    fi

    mkdir -p "$target_dir"
    install -m 644 "$share_dir/skills/herdr-core/SKILL.md" "$target_file"

    if [ "$(id -u)" = 0 ] && [ -n "$remote_user" ]; then
        owner="$remote_user"
        if remote_group="$(id -gn "$remote_user" 2>/dev/null)" && [ -n "$remote_group" ]; then
            owner="$remote_user:$remote_group"
        fi
        chown "$owner" "$agents_dir" "$skills_dir" "$target_dir" "$target_file"
    fi
}

install_skill_assets
