#!/bin/bash
set -e

#
# Copyright (C) 2026 Joelle Maslak
# All Rights Reserved - See License
#

doit() {
    if [ "$1" != "" ] ; then
        host="$1"
    else
        host=busy.antelope.net
    fi

    if [ "$2" != "" ] ; then
        path="$1"
    else
        path=git/antelope/go-adhd-dash
    fi

    rsync -avz . "$host:$path"
    ssh -t "$host" "(cd \"$path\" && sudo ./install-ubuntu.sh)"
}

doit "$@"

