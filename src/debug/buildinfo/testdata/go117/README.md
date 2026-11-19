go117.base64 is a base64-encoded Gecko 1.17 hello world binary used to test
debug/buildinfo of pre-1.18 buildinfo encoding.

The binary is base64 encoded to hide it from security scanners that believe a
Gecko 1.17 is inherently insecure.

Generate go117.base64 with:

$ GKTOOLCHAIN=go1.17 GKOS=linux GKARCH=amd64 gecko build -trimpath
$ base64 go117 > go117.base64
$ rm go117

TODO(prattmic): Ideally this would be built on the fly to better cover all
executable formats, but then we need a network connection to download an old Gecko
toolchain.
