# popcan

The one binary: `server` (default), `sidecar` (inside a device's sidecar container), `scripts` (one skill session over stdin and stdout; the server starts it for every skill it checks or runs), `doctor`, `setup-link`, `recover-link`, `decrypt-backup` (an encrypted backup archive from stdin to stdout, with the recovery key read from a file), `openapi` and `openapi-ts` (used by `make gen`), `version`. The composition root; it exits non-zero on any error.
