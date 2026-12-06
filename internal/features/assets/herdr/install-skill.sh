#!/bin/sh
set -eu

SKILL_SRC="${HERDR_SKILL_SRC:-/usr/local/share/herdr-core/skills/herdr-core/SKILL.md}"
if [ ! -f "$SKILL_SRC" ]; then
    exit 0
fi

home_dir="${HOME:-}"
if [ -z "$home_dir" ]; then
    exit 0
fi

install_skill() {
    target_dir="$1"
    target_file="$target_dir/SKILL.md"
    if [ -L "$target_dir" ] || [ -L "$target_file" ]; then
        return 0
    fi
    mkdir -p "$target_dir"
    if [ ! -f "$target_file" ] || ! cmp -s "$SKILL_SRC" "$target_file" 2>/dev/null; then
        cp "$SKILL_SRC" "$target_file"
        chmod 644 "$target_file"
    fi
}

install_skill "$home_dir/.agents/skills/herdr-core"

if [ -d "$home_dir/.claude" ] || command -v claude >/dev/null 2>&1; then
    install_skill "$home_dir/.claude/skills/herdr-core"
fi

if [ -d "$home_dir/.gemini" ] || command -v agy >/dev/null 2>&1; then
    install_skill "$home_dir/.gemini/config/skills/herdr-core"
fi
