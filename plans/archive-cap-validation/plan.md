# Archive size validation

Require a representable positive byte count for enabled archives. Preserve CLI precedence and disabled mode.

- [x] Reproduce nonfinite, sub-byte and overflowing inputs.
- [x] Validate before converting GiB to signed bytes.
- [x] Verify valid boundaries, CLI and config handling, disabled mode, existing load and fault tests and mutation coverage.

Omitted limits inherit defaults. An explicit zero or negative value now fails validation when archiving is enabled, unless an explicit CLI flag overrides it.
