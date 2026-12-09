# e2e

Tests that drive a running Popcan server over its public API, the way an owner does after an install. They need a Linux host with Docker and binder and are never part of `make check`.

- `make e2e` (`-tags e2e`): the panel answers, a phone on `ghcr.io/popcan-app/device:16` is created, boots and becomes ready, display 0 gives a JPEG screenshot and a video stream with a keyframe, and the device is deleted again.
- `make load` (`-tags load`): for `POPCAN_LOAD_SECONDS` (30), `POPCAN_LOAD_WORKERS` (32) clients read the session, the device list, one device and its displays in a loop while one client takes screenshots, `POPCAN_LOAD_STREAMS` (4) video streams of display 0 run and a swipe every second keeps the screen changing. It fails on more than 1 % errors, an API p99 over 1 s or a stream without frames, and logs the rates and percentiles.

Both read `POPCAN_E2E_URL` (`http://127.0.0.1:8080`) and either `POPCAN_E2E_SETUP`, the one-time setup link a fresh server prints (the test creates the owner and an API token with `devices.read` and `devices.write`), or `POPCAN_E2E_TOKEN`, such a token. `POPCAN_E2E_DEVICE` reuses a running device instead of creating one. A setup link works once, so run both suites in one process after a fresh install: `go test -tags 'e2e load' -count=1 -v ./internal/e2e`.
