#!/bin/bash
set -euo pipefail

#
# Copyright (C) 2026-2027 Joelle Maslak
# All Rights Reserved - See License
#

# Copies the commit checked out to the production server, and installs it
# there. It must be what is on GitHub's main, whole: an older or unfinished
# checkout would take away work already deployed.
#
# Usage: move-to-prod.sh [host [path]]

die() {
    echo "move-to-prod: $*" >&2
    exit 1
}

# check_current stops unless the checkout is exactly GitHub's main.
check_current() {
    local changes behind ahead
    changes=$(git status --porcelain)
    if [ "$changes" != "" ] ; then
        echo "$changes" >&2
        die "there are changes not committed; commit or remove them first"
    fi

    git fetch --quiet origin main || die "could not fetch GitHub's main to compare with"
    behind=$(git rev-list --count HEAD..FETCH_HEAD)
    ahead=$(git rev-list --count FETCH_HEAD..HEAD)
    if [ "$behind" != 0 ] ; then
        die "this checkout lacks commits on GitHub's main ($behind); run: git pull --rebase"
    fi
    if [ "$ahead" != 0 ] ; then
        die "commits here are not on GitHub's main ($ahead); run: git push"
    fi
}

doit() {
    local host="${1:-busy.antelope.net}"
    local path="${2:-git/antelope/go-adhd-dash}"

    cd "$(dirname "$0")"
    check_current

    # The server's repository and build directory are its own, and what git
    # ignores is built, not source; none of them is copied, or minded there.
    local copy=(rsync -avz --exclude=/.git --exclude=/build/ --exclude-from=.gitignore)

    # A file only on the server is one since removed here, which could break
    # the build, or work done there and never committed. Only a person can
    # tell which, so nothing is deleted: with --dry-run, --delete only lists
    # them.
    local preview extra
    preview=$("${copy[@]}" --delete --dry-run ./ "$host:$path/") || die "could not compare with $host"
    extra=$(grep '^deleting ' <<<"$preview" | sed 's/^deleting /    /' || true)
    if [ "$extra" != "" ] ; then
        echo "$extra" >&2
        die "these are in $path on $host but not in this commit; commit or remove them first"
    fi

    "${copy[@]}" ./ "$host:$path/"
    ssh -t "$host" "cd \"$path\" && sudo ./install-ubuntu.sh"
}

doit "$@"
