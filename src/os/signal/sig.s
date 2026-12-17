// Copyright 2026 The Gecko Authors. All rights reserved.
// Copyright 2012 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// The runtime package uses //go:linkname to push a few functions into this
// package but we still need a .s file so the Gecko tool does not pass -complete
// to the gecko tool compile so the latter does not complain about Gecko functions
// with no bodies.
