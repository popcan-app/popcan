# app

The composition root of `popcan server`: opens the store, builds every service, registers every API operation and serves the panel. The only package that picks implementations (MOD-4). `Build` against `:memory:` is what `popcan openapi` uses to print the spec without a data directory.

On the first start with no owner, `EnsureSetupLink` writes a one-time setup link to the console (stdout, never the log, SEC-3).

Devices: `wireDevices` reads `devices.provider` once at start (`docker` by default, `fake` for development) and builds the Docker provider from the settings `docker.socket`, `devices.image`, `devices.sidecarImage` (empty means the server's own image) and `devices.network`. When the server runs in a container (`/.dockerenv` exists) its hostname is passed as `Self`, so the provider can join it to the device network and reuse its image for sidecars. The fleet's `Run` starts in the background and stops on `Close`; the shell gets `devices`, `running` and `counts["devices"]`.
