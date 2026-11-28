#!/bin/sh
set -eu
remote_home="${_REMOTE_USER_HOME:-/root}"
remote_user="${_REMOTE_USER:-}"
codex_dir="$remote_home/.codex"
mkdir -p "$remote_home"
if [ -L "$codex_dir" ] || { [ -e "$codex_dir" ] && [ ! -d "$codex_dir" ]; }; then
    echo "ERROR: $codex_dir already exists in the image; refusing to replace it" >&2
    exit 1
fi
if [ ! -d "$codex_dir" ]; then
    mkdir -m 700 "$codex_dir"
fi
owner=""
if [ "$(id -u)" = 0 ] && [ -n "$remote_user" ]; then
    owner="$remote_user"
    if remote_group="$(id -gn "$remote_user" 2>/dev/null)" && [ -n "$remote_group" ]; then
        owner="$remote_user:$remote_group"
    fi
    chown "$owner" "$codex_dir"
fi
for name in auth.json config.toml AGENTS.md skills sessions archived_sessions history.jsonl session_index.jsonl; do
    link="$codex_dir/$name"
    target="/mnt/dch/user-state/.codex/$name"
    if [ -L "$link" ] && [ "$(readlink "$link")" = "$target" ]; then
        continue
    fi
    if [ -e "$link" ] || [ -L "$link" ]; then
        echo "ERROR: $link already exists in the image; refusing to replace it" >&2
        exit 1
    fi
    ln -s "$target" "$link"
    if [ -n "$owner" ]; then
        chown -h "$owner" "$link"
    fi
done
