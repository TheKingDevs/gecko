## Runtime {#runtime}

### Panic output {#panic-output}

A panic in a Gecko program now prints the panic message, a blank
line, the `goroutine 1 [running]:` header, and then only the frames
of code the user wrote. Lowered helper frames (the machinery
behind `range(...)`, `print`, null-safety and class dispatch) and the
runtime's own panic frame no longer appear, so a zero `range` step or a
repanicked `throw` reads as the user's program, not the toolchain. The
exit code is unchanged (2). `GKTRACEBACK=all` remains the explicit
debug opt-in that shows every frame. A compiler crash is reported the
same way: one `internal compiler error:` line preserving the crash
message with generated names scrubbed, never a goroutine stack or
toolchain paths.

### Version {#version}

`runtime.Version()` returns the Gecko release version, for example
`gecko1.0.0` (the CLI reports `gecko v1.0.0 (<os>/<arch>)`).
