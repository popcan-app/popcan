# app

The composition root of `popcan server`: opens the store, builds every service, registers every API operation and serves the panel. The only package that picks implementations (MOD-4). `Build` against `:memory:` is what `popcan openapi` uses to print the spec without a data directory.

On the first start with no owner, `EnsureSetupLink` writes a one-time setup link to the console (stdout, never the log, SEC-3).

popcan.app: the link service gets the pinned root key (`link.RootKey()`) and a `link.Keeper` over the Stash as its identity. Its refresh loop starts in `Serve`, not in `Build`, so `popcan openapi`, `setup-link`, `recover-link` and tests that build the app never contact popcan.app. `wireRelay` builds `link/iroh` on the endpoint key of `peers`; it too runs only from `Serve`, and joins do not use it yet.

DDNS: `wireDDNS` builds `internal/ddns` from the `link.ddns*` settings and kicks it when one changes; its loop starts in `Serve` too, and `Handler` answers the probe path.

Devices: `wireDevices` reads `devices.provider` once at start (`docker` by default, `fake` for development) and builds the Docker provider from the settings `docker.socket`, `devices.image`, `devices.sidecarImage` (empty means the server's own image) and `devices.network`. When the server runs in a container (`/.dockerenv` exists) its hostname is passed as `Self`, so the provider can join it to the device network and reuse its image for sidecars. The fleet's `Run` starts in the background and stops on `Close`; the shell gets `devices`, `running` and `counts["devices"]`.

Agents: `wire` hands the fleet to the agent platform as `agenttools.Devices` (`agentDevices`), `agenttools.WebContent` (`webcontent.Service`) and `agenttools.Logs` (`agentLogs`: `logs.read` on devices with the `logs` feature, at most 1000 entries, package names checked, tags and messages cleaned to single lines with `textcap`); `wireAgent` builds skills, runs, tasks, usage, the toolbox, MCP and the built-in agent on them; skills reach mail and SMS through `skillMail` and `skillSMS`, which put the skill caller in the context as the owner or as an agent principal so every mail and Numbers agent policy applies. Wallet actions run through `walletRunner` as caller `wallet`, never as the owner. The sandbox stays unwired.
