# agenttools

The contracts agent tools are built on (MOD-1): no I/O here, only interfaces, their types, errors and pure validators.

- `Devices`: what the agent platform needs from the device fleet (list, screenshot per display, tap, swipe, key, text, UI tree, selector actions, launch and stop apps, list apps, and one closed-catalog `Shell` command). The coordinator wires the fleet to it; until then `DevicesOr(nil)` answers `ErrUnavailable` for every call, so tools say "devices unavailable" instead of failing hard.
- `WebContent`: structured page content from a device's browser or WebView (cleaned HTML, Markdown, links, images), never injected JavaScript. `WebContentOr(nil)` answers `ErrUnavailable`.
- `Sandbox`: one isolated command execution with files in and out. `SandboxOr(nil)` answers `ErrUnavailable`.

What an implementation must do: take a context first, be safe for concurrent use, answer `ErrNotFound` for unknown devices and displays, `ErrUnsupported` for operations it cannot do yet, never run a command outside the catalog in `terminal`, and keep third-party errors out of what it returns (MOD-6). Its tests call `agenttoolstest.Run`.

Subpackages: `fake` (tests), `agenttoolstest` (conformance), `fetch` (HTTP with the SSRF guard), `images` (decode, crop, resize, compare), `terminal` (the closed device command catalog), `sandbox` (request checks in front of a sandbox backend).
