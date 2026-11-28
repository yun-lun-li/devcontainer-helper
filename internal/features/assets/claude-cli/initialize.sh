#!/bin/sh
set -eu
umask 077
mkdir -p "$HOME/.claude"
if [ ! -e "$HOME/.claude.json" ]; then
    (set -C; printf '{}\n' > "$HOME/.claude.json") || [ -f "$HOME/.claude.json" ]
fi
if [ ! -f "$HOME/.claude.json" ]; then
    echo "ERROR: $HOME/.claude.json must be a regular file" >&2
    exit 1
fi
