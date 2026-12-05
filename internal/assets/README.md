# Embedded CloudRedirect assets

`cloud_redirect_64.so.gz` is intentionally tracked and embedded in the stm
binary.

Trade-off:

- Keeping it makes `stm system install` work offline and keeps the installed hook
  byte-identical to the reviewed build.
- Removing it would shrink the repository and binary, but installation would
  need a network download and a second verification path.

The current product requirement is offline, deterministic installation, so the
embedded asset stays. Revisit this only if offline installation stops being a
requirement.
