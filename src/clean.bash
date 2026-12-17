#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Copyright 2009 The Go Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

set -e

if [ ! -f run.bash ]; then
	echo 'clean.bash must be run from $GKROOT/src' 1>&2
	exit 1
fi
export GKROOT="$(cd .. && pwd)"

gkbin="${GKROOT}"/bin
if ! "$gkbin"/gecko help >/dev/null 2>&1; then
	echo 'cannot find go command; nothing to clean' >&2
	exit 1
fi

"$gkbin/go" clean -i std
"$gkbin/go" tool dist clean
"$gkbin/go" clean -i cmd
