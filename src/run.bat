:: Copyright 2026 The Gecko Authors. All rights reserved.
:: Copyright 2012 The Go Authors. All rights reserved.
:: Use of this source code is governed by a BSD-style
:: license that can be found in the LICENSE file.

@echo off

if not exist ..\bin\gecko.exe (
    echo Must run run.bat from Gecko src directory after installing cmd/gecko.
    exit /b 1
)

setlocal

set GKENV=off
..\bin\gecko tool dist env > env.bat || exit /b 1
call .\env.bat
del env.bat

set GKPATH=c:\nonexist-gkpath
..\bin\gecko tool dist test --rebuild %* || exit /b 1
