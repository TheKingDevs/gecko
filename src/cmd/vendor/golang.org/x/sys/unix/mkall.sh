#!/usr/bin/env bash
# Copyright 2026 The Gecko Authors. All rights reserved.
# Copyright 2009 The Go Authors. All rights reserved.
# Use of this source code is governed by a BSD-style
# license that can be found in the LICENSE file.

# This script runs or (given -n) prints suggested commands to generate files for
# the Architecture/OS specified by the GKARCH and GKOS environment variables.
# See README.md for more information about how the build system works.

GKOSARCH="${GKOS}_${GKARCH}"

# defaults
mksyscall="gecko run mksyscall.gk"
mkerrors="./mkerrors.sh"
zerrors="zerrors_$GKOSARCH.gk"
mksysctl=""
zsysctl="zsysctl_$GKOSARCH.gk"
mksysnum=
mktypes=
mkasm=
run="sh"
cmd=""

case "$1" in
-syscalls)
	for i in zsyscall*go
	do
		# Run the command line that appears in the first line
		# of the generated file to regenerate it.
		sed 1q $i | sed 's;^// ;;' | sh > _$i && gkfmt < _$i > $i
		rm _$i
	done
	exit 0
	;;
-n)
	run="cat"
	cmd="echo"
	shift
esac

case "$#" in
0)
	;;
*)
	echo 'usage: mkall.sh [-n]' 1>&2
	exit 2
esac

if [[ "$GKOS" = "linux" ]]; then
	# Use the Docker-based build system
	# Files generated through docker (use $cmd so you can Ctl-C the build or run)
	set -e
	$cmd docker build --tag generate:$GKOS $GKOS
	$cmd docker run --rm --interactive --tty --volume $(cd -- "$(dirname -- "$0")/.." && pwd):/build generate:$GKOS
	exit
fi

GKOSARCH_in=syscall_$GKOSARCH.gk
case "$GKOSARCH" in
_* | *_ | _)
	echo 'undefined $GKOS_$GKARCH:' "$GKOSARCH" 1>&2
	exit 1
	;;
aix_ppc)
	mkerrors="$mkerrors -maix32"
	mksyscall="gecko run mksyscall_aix_ppc.gk -aix"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	;;
aix_ppc64)
	mkerrors="$mkerrors -maix64"
	mksyscall="gecko run mksyscall_aix_ppc64.gk -aix"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	;;
darwin_amd64)
	mkerrors="$mkerrors -m64"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	mkasm="gecko run mkasm.gk"
	;;
darwin_arm64)
	mkerrors="$mkerrors -m64"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	mkasm="gecko run mkasm.gk"
	;;
dragonfly_amd64)
	mkerrors="$mkerrors -m64"
	mksyscall="gecko run mksyscall.gk -dragonfly"
	mksysnum="gecko run mksysnum.gk 'https://gitweb.dragonflybsd.org/dragonfly.git/blob_plain/HEAD:/sys/kern/syscalls.master'"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	;;
freebsd_386)
	mkerrors="$mkerrors -m32"
	mksyscall="gecko run mksyscall.gk -l32"
	mksysnum="gecko run mksysnum.gk 'https://cgit.freebsd.org/src/plain/sys/kern/syscalls.master?h=stable/12'"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	;;
freebsd_amd64)
	mkerrors="$mkerrors -m64"
	mksysnum="gecko run mksysnum.gk 'https://cgit.freebsd.org/src/plain/sys/kern/syscalls.master?h=stable/12'"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	;;
freebsd_arm)
	mkerrors="$mkerrors"
	mksyscall="gecko run mksyscall.gk -l32 -arm"
	mksysnum="gecko run mksysnum.gk 'https://cgit.freebsd.org/src/plain/sys/kern/syscalls.master?h=stable/12'"
	# Let the type of C char be signed for making the bare syscall
	# API consistent across platforms.
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs -- -fsigned-char"
	;;
freebsd_arm64)
	mkerrors="$mkerrors -m64"
	mksysnum="gecko run mksysnum.gk 'https://cgit.freebsd.org/src/plain/sys/kern/syscalls.master?h=stable/12'"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs -- -fsigned-char"
	;;
freebsd_riscv64)
	mkerrors="$mkerrors -m64"
	mksysnum="gecko run mksysnum.gk 'https://cgit.freebsd.org/src/plain/sys/kern/syscalls.master?h=stable/12'"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs -- -fsigned-char"
	;;
netbsd_386)
	mkerrors="$mkerrors -m32"
	mksyscall="gecko run mksyscall.gk -l32 -netbsd"
	mksysnum="gecko run mksysnum.gk 'http://cvsweb.netbsd.org/bsdweb.cgi/~checkout~/src/sys/kern/syscalls.master'"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	;;
netbsd_amd64)
	mkerrors="$mkerrors -m64"
	mksyscall="gecko run mksyscall.gk -netbsd"
	mksysnum="gecko run mksysnum.gk 'http://cvsweb.netbsd.org/bsdweb.cgi/~checkout~/src/sys/kern/syscalls.master'"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	;;
netbsd_arm)
	mkerrors="$mkerrors"
	mksyscall="gecko run mksyscall.gk -l32 -netbsd -arm"
	mksysnum="gecko run mksysnum.gk 'http://cvsweb.netbsd.org/bsdweb.cgi/~checkout~/src/sys/kern/syscalls.master'"
	# Let the type of C char be signed for making the bare syscall
	# API consistent across platforms.
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs -- -fsigned-char"
	;;
netbsd_arm64)
	mkerrors="$mkerrors -m64"
	mksyscall="gecko run mksyscall.gk -netbsd"
	mksysnum="gecko run mksysnum.gk 'http://cvsweb.netbsd.org/bsdweb.cgi/~checkout~/src/sys/kern/syscalls.master'"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	;;
openbsd_386)
	mkasm="gecko run mkasm.gk"
	mkerrors="$mkerrors -m32"
	mksyscall="gecko run mksyscall.gk -l32 -openbsd -libc"
	mksysctl="gecko run mksysctl_openbsd.gk"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	;;
openbsd_amd64)
	mkasm="gecko run mkasm.gk"
	mkerrors="$mkerrors -m64"
	mksyscall="gecko run mksyscall.gk -openbsd -libc"
	mksysctl="gecko run mksysctl_openbsd.gk"
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	;;
openbsd_arm)
	mkasm="gecko run mkasm.gk"
	mkerrors="$mkerrors"
	mksyscall="gecko run mksyscall.gk -l32 -openbsd -arm -libc"
	mksysctl="gecko run mksysctl_openbsd.gk"
	# Let the type of C char be signed for making the bare syscall
	# API consistent across platforms.
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs -- -fsigned-char"
	;;
openbsd_arm64)
	mkasm="gecko run mkasm.gk"
	mkerrors="$mkerrors -m64"
	mksyscall="gecko run mksyscall.gk -openbsd -libc"
	mksysctl="gecko run mksysctl_openbsd.gk"
	# Let the type of C char be signed for making the bare syscall
	# API consistent across platforms.
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs -- -fsigned-char"
	;;
openbsd_mips64)
	mkasm="gecko run mkasm.gk"
	mkerrors="$mkerrors -m64"
	mksyscall="gecko run mksyscall.gk -openbsd -libc"
	mksysctl="gecko run mksysctl_openbsd.gk"
	# Let the type of C char be signed for making the bare syscall
	# API consistent across platforms.
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs -- -fsigned-char"
	;;
openbsd_ppc64)
	mkasm="gecko run mkasm.gk"
	mkerrors="$mkerrors -m64"
	mksyscall="gecko run mksyscall.gk -openbsd -libc"
	mksysctl="gecko run mksysctl_openbsd.gk"
	# Let the type of C char be signed for making the bare syscall
	# API consistent across platforms.
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs -- -fsigned-char"
	;;
openbsd_riscv64)
	mkasm="gecko run mkasm.gk"
	mkerrors="$mkerrors -m64"
	mksyscall="gecko run mksyscall.gk -openbsd -libc"
	mksysctl="gecko run mksysctl_openbsd.gk"
	# Let the type of C char be signed for making the bare syscall
	# API consistent across platforms.
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs -- -fsigned-char"
	;;
solaris_amd64)
	mksyscall="gecko run mksyscall_solaris.gk"
	mkerrors="$mkerrors -m64"
	mksysnum=
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	;;
illumos_amd64)
        mksyscall="gecko run mksyscall_solaris.gk"
	mkerrors=
	mksysnum=
	mktypes="GKARCH=$GKARCH gecko tool cgo -godefs"
	;;
*)
	echo 'unrecognized $GKOS_$GKARCH: ' "$GKOSARCH" 1>&2
	exit 1
	;;
esac

(
	if [ -n "$mkerrors" ]; then echo "$mkerrors |gkfmt >$zerrors"; fi
	case "$GKOS" in
	*)
		syscall_gkos="syscall_$GKOS.gk"
		case "$GKOS" in
		darwin | dragonfly | freebsd | netbsd | openbsd)
			syscall_gkos="syscall_bsd.gk $syscall_gkos"
			;;
		esac
		if [ -n "$mksyscall" ]; then
			if [ "$GKOSARCH" == "aix_ppc64" ]; then
				# aix/ppc64 script generates files instead of writing to stdin.
				echo "$mksyscall -tags $GKOS,$GKARCH $syscall_gkos $GKOSARCH_in && gkfmt -w zsyscall_$GKOSARCH.gk && gkfmt -w zsyscall_"$GKOSARCH"_gccgo.gk && gkfmt -w zsyscall_"$GKOSARCH"_gc.gk " ;
			elif [ "$GKOS" == "illumos" ]; then
			        # illumos code generation requires a --illumos switch
			        echo "$mksyscall -illumos -tags illumos,$GKARCH syscall_illumos.gk |gkfmt > zsyscall_illumos_$GKARCH.gk";
			        # illumos implies solaris, so solaris code generation is also required
				echo "$mksyscall -tags solaris,$GKARCH syscall_solaris.gk syscall_solaris_$GKARCH.gk |gkfmt >zsyscall_solaris_$GKARCH.gk";
			else
				echo "$mksyscall -tags $GKOS,$GKARCH $syscall_gkos $GKOSARCH_in |gkfmt >zsyscall_$GKOSARCH.gk";
			fi
		fi
	esac
	if [ -n "$mksysctl" ]; then echo "$mksysctl |gkfmt >$zsysctl"; fi
	if [ -n "$mksysnum" ]; then echo "$mksysnum |gkfmt >zsysnum_$GKOSARCH.gk"; fi
	if [ -n "$mktypes" ]; then echo "$mktypes types_$GKOS.gk | gecko run mkpost.gk > ztypes_$GKOSARCH.gk"; fi
	if [ -n "$mkasm" ]; then echo "$mkasm $GKOS $GKARCH"; fi
) | $run
