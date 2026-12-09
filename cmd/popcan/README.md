# popcan

The one binary: `server` (default), `sidecar` (inside a device's sidecar container), `doctor`, `setup-link`, `recover-link`, `decrypt-backup` (an encrypted backup archive from stdin to stdout, with the recovery key read from a file), `openapi` and `openapi-ts` (used by `make gen`), `version`. The composition root; it exits non-zero on any error.
