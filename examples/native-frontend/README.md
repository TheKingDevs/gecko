# Native frontend validation project

This project checks the Gecko-native frontend end to end:

- `gecko fmt` parses and prints `.gk` without the Go parser.
- `gecko build` accepts every Gecko control form.
- A plain Go module under `third_party/example.com/greet` is consumed without
  translation, proving Go module compatibility.
- Old Go-style control syntax is rejected with a positioned diagnostic.

Run it from the repository root after `make build`:

```sh
examples/native-frontend/check.sh
```

`make test` runs the same script as part of the smoke suite.
