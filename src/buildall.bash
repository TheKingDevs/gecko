#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Copyright 2015 The Go Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# Usage: buildall.bash [-e] [pattern]
#
# buildall.bash builds the standard library for all Gecko-supported
# architectures.
#
# Originally the Gecko build system used it as a smoke test to quickly
# flag portability issues in builders named "misc-compile" or "all-compile".
# As of CL 464955, the build system uses make.bash -compile-only instead,
# so this script no longer runs in any automated fashion.
#
# Options:
#   -e: stop at first failure

if [ ! -f run.bash ]; then
	echo 'buildall.bash must be run from $GKROOT/src' 1>&2
	exit 1
fi

sete=false
if [ "$1" = "-e" ]; then
	sete=true
	shift
fi

if [ "$sete" = true ]; then
	set -e
fi

pattern="$1"
if [ "$pattern" = "" ]; then
	pattern=.
fi

./make.bash || exit 1
GKROOT="$(cd .. && pwd)"

gettargets() {
	../bin/gecko tool dist list | sed -e 's|/|-|' |
		grep -E -v '^(android|ios)' # need C toolchain even for cross-compiling
	echo linux-arm-arm5
}

selectedtargets() {
	gettargets | grep -E "$pattern"
}

# put linux first in the target list to get all the architectures up front.
linux_targets() {
	selectedtargets | grep 'linux' | sort
}

non_linux_targets() {
	selectedtargets | grep -v 'linux' | sort
}

# Note words in $targets are separated by both newlines and spaces.
targets="$(linux_targets) $(non_linux_targets)"

failed=false
for target in $targets
do
	echo ""
	echo "### Building $target"
	export GKOS=$(echo $target | sed 's/-.*//')
	export GKARCH=$(echo $target | sed 's/.*-//')
	unset GKARM
	if [ "$GKARCH" = "arm5" ]; then
		export GKARCH=arm
		export GKARM=5
	fi

	# Build and vet everything.
	# cmd/gecko/internal/work/exec.gk enables the same vet flags during gecko test of std cmd
	# and should be kept in sync with any vet flag changes here.
	if ! "$GKROOT/bin/gecko" build std cmd || ! "$GKROOT/bin/gecko" vet -unsafeptr=false std cmd; then
		failed=true
		if $sete; then
			exit 1
		fi
	fi
done

if [ "$failed" = "true" ]; then
	echo "" 1>&2
	echo "Build(s) failed." 1>&2
	exit 1
fi
