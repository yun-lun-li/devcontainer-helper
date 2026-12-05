#!/bin/sh
set -eu

if ! command -v curl >/dev/null 2>&1 || ! command -v git >/dev/null 2>&1 || ! command -v gh >/dev/null 2>&1; then
    if command -v apk >/dev/null 2>&1; then
        apk add --no-cache curl git github-cli
    elif command -v apt-get >/dev/null 2>&1; then
        export DEBIAN_FRONTEND=noninteractive
        apt-get update
        apt-get install -y --no-install-recommends curl git gh
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y curl git gh
    elif command -v yum >/dev/null 2>&1; then
        yum install -y curl git gh
    else
        echo 'Install curl, git, and gh in the container image; supported package managers are apk, apt-get, dnf, and yum.' >&2
        exit 1
    fi
fi

for command_name in curl git gh; do
    if ! command -v "$command_name" >/dev/null 2>&1; then
        echo "The GitHub host-pass Feature requires $command_name in the container." >&2
        exit 1
    fi
done

install -d /usr/local/lib/dch-github-auth /usr/local/bin
install -m 0755 gh-wrapper.sh /usr/local/lib/dch-github-auth/gh
install -m 0755 credential-helper.sh /usr/local/bin/git-credential-dch-pass

real_gh=$(command -v gh)
case "$real_gh" in
    /usr/local/bin/gh)
        if [ ! -L "$real_gh" ] || [ "$(readlink "$real_gh")" != /usr/local/lib/dch-github-auth/gh ]; then
            install -m 0755 "$real_gh" /usr/local/lib/dch-github-auth/gh-real
        fi
        ;;
    '')
        echo 'The GitHub CLI installation did not provide gh.' >&2
        exit 1
        ;;
    *)
        ln -sf "$real_gh" /usr/local/lib/dch-github-auth/gh-real
        ;;
esac
ln -sf /usr/local/lib/dch-github-auth/gh /usr/local/bin/gh

git config --system --unset-all 'credential.https://github.com.helper' || :
git config --system --add 'credential.https://github.com.helper' ''
git config --system --add 'credential.https://github.com.helper' dch-pass
