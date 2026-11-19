#!/bin/bash

# This is an end-to-end test of Gecko SIMD. It updates all generated
# files in this repo and then runs several tests.

which go >/dev/null || exit 1

set -ex

# Regenerate SIMD files
gecko run . -w -o godefs -arch amd64 go_amd64.yaml types.yaml categories.yaml
# Regenerate SSA files from SIMD rules
gecko run -C ../../../../cmd/compile/internal/ssa/_gen .

# Rebuild compiler
gecko install cmd/compile

# Tests
# Set the GKEXPERIMENT explicitly.
GKEXPERIMENT=simd GKARCH=amd64 gecko run -C ../../../../simd/archsimd/testdata .
GKEXPERIMENT=simd GKARCH=amd64 gecko test -v ../../../../simd/archsimd
GKEXPERIMENT=simd GKARCH=amd64 gecko test gecko/doc gecko/build
GKEXPERIMENT=simd GKARCH=amd64 gecko test cmd/api -v -check -run ^TestCheck$
GKEXPERIMENT=simd GKARCH=amd64 gecko test cmd/compile/internal/ssagen -simd=0

# Check tests without the GKEXPERIMENT
GKEXPERIMENT= gecko test gecko/doc gecko/build
GKEXPERIMENT= gecko test cmd/api -v -check -run ^TestCheck$
GKEXPERIMENT= gecko test cmd/compile/internal/ssagen -simd=0

# TODO: Add some tests of SIMD itself
