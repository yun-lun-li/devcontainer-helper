#!/bin/sh
set -eu
umask 077
mkdir -p "$HOME/.codex/skills" "$HOME/.codex/sessions" "$HOME/.codex/archived_sessions"
touch "$HOME/.codex/history.jsonl" "$HOME/.codex/session_index.jsonl"
