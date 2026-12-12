# agenttools

The contracts agent tools are built on (MOD-1): no I/O here, only interfaces, their types, errors and pure validators.

- `Switcher` (optional, asserted on `Devices`): the app on top of a display, `Open` (an app, or an intent with a URI, action and MIME type; `Target` is the app it lands in: the package, else `org.chromium.chrome` for a web link, else none, which callers refuse), `Paste` (a sensitive clip, the paste key, the clip cleared) and `Atomic` sections of the caller's lease. `Open.Valid` caps a URI at 2048 bytes without spaces or controls.
- `Devices`: what the agent platform needs from the device fleet (list, screenshot per display, tap, swipe, key, text, UI tree, selector actions, launch and stop apps, list apps, and one closed-catalog `Shell` command). The coordinator wires the fleet to it; until then `DevicesOr(nil)` answers `ErrUnavailable` for every call, so tools say what is not wired instead of failing hard. Each unwired service says its own name (`no sandbox backend is set up`, `no device logs are wired …`); `ErrUnavailable` itself names no service. `UINode.Truncated` on the root marks a tree the device cut. Screenshots are in display pixels (the size taps and tree bounds use).
- `WebContent`: structured page content from a device's browser or WebView, never injected JavaScript: `Pages` lists pages, `Page` reads one as Markdown, text, cleaned HTML, links, images or forms (the visible page of the display when no page id is given), `Navigate` loads a URL that passes `ValidNavigateURL` (`http`/`https` with a host and no user info, or `about:blank`, printable ASCII up to 2048 characters). `WebContentOr(nil)` answers `ErrUnavailable`.
- `Logs`: recent Android log entries of a device by package, lowest level, tags and start time. `LogsOr(nil)` answers `ErrUnavailable`.
- `Sandbox`: one isolated command execution with files in and out. `SandboxOr(nil)` answers `ErrUnavailable`.
- `AppData`: live reads of an app's SQLite databases (`Query`, `Summary`, `Grep`, `Diff`), implemented by `internal/applive` behind the caller's lease. `AppDataOr(nil)` answers `ErrUnavailable`.

`ErrLease` marks a call refused or queued for want of a lease; the wrapped error says why (`internal/work`). `ErrRejected` is the device refusing an action: nothing on the display took a gesture, or the element refused it ("the element refused click").

What an implementation must do: take a context first, be safe for concurrent use, answer `ErrNotFound` for unknown devices and displays, `ErrUnsupported` for operations it cannot do yet, never run a command outside the catalog in `terminal`, and keep third-party errors out of what it returns (MOD-6). Its tests call `agenttoolstest.Run`, and a `WebContent` implementation's tests call `agenttoolstest.RunWeb`. Page and log text is untrusted display text: implementations return it without control or bidi characters and never let it change a decision.

Subpackages: `fake` (tests), `agenttoolstest` (conformance), `fetch` (HTTP with the SSRF guard), `images` (decode, crop, resize, compare), `terminal` (the closed device command catalog), `sandbox` (request checks in front of a sandbox backend).
