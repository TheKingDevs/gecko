// Copyright 2026 The Gecko Authors. All rights reserved.
// Copyright 2021 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

#include "textflag.h"

#ifdef GKARCH_386
#define PTRSIZE 4
#endif
#ifdef GKARCH_arm
#define PTRSIZE 4
#endif
#ifdef GKARCH_mips
#define PTRSIZE 4
#endif
#ifdef GKARCH_mipsle
#define PTRSIZE 4
#endif
#ifdef GKARCH_wasm32
#define PTRSIZE 4
#endif
#ifndef PTRSIZE
#define PTRSIZE 8
#endif

TEXT	internal∕abi·FuncPCTestFn(SB),NOSPLIT,$0-0
	RET

GLOBL	internal∕abi·FuncPCTestFnAddr(SB), NOPTR, $PTRSIZE
DATA	internal∕abi·FuncPCTestFnAddr(SB)/PTRSIZE, $internal∕abi·FuncPCTestFn(SB)
