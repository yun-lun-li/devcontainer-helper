#!/bin/sh
set -eu
remote_home="${_REMOTE_USER_HOME:-/root}"
mkdir -p "$remote_home"
for name in .claude .claude.json; do
    link="$remote_home/$name"
    target="/mnt/dch/user-state/$name"
    if [ -L "$link" ] && [ "$(readlink "$link")" = "$target" ]; then
        continue
    fi
    if [ -e "$link" ] || [ -L "$link" ]; then
        echo "ERROR: $link already exists in the image; refusing to replace it" >&2
        exit 1
    fi
    ln -s "$target" "$link"
done
