# toolbox

The tools agents use, defined once for MCP (`internal/mcp`) and the built-in agent (`internal/agent`): skills (`skills_list`, `skills_call`), devices (`devices_list`, `device_screenshot`, `device_ui_tree`, `device_tap`, `device_swipe`, `device_key`, `device_text`, `device_act`, `device_apps`, `device_launch_app`, `device_stop_app`), `web_page`, the closed device terminal (`terminal_catalog`, `terminal_run`), `http_fetch`, images (`image_transform`, `image_compare`), widgets (`widgets_list`, `widget_define`, `widget_update`, `widget_remove`), memory (`memory_get`, `memory_list`, `memory_set`, `memory_delete`), `inbox_post` and `sandbox_exec`.

## Guarantees

- A tool runs only when the caller holds its scope (the owner holds all); `List` shows only those tools. Arguments are validated against the tool's schema (no extra properties, types, ranges, lengths) before anything runs, so a rejected call never reaches a device.
- Untrusted output never grants anything: `skills_list` shows only approved functions to tokens and the agent, and `skills_call` goes through `skills.Authorize` with the caller's scopes and through `runs`, so each call is recorded. `terminal_run` runs mutating commands only for callers with `devices.control`.
- Memory and widgets are per caller: memory lives in `agentdata` under owner `agent:<kind>-<id>`, widgets under owner `<kind>:<id>`; one client can neither read nor replace another's.
- Devices, web content and the sandbox may be nil: their tools return `agenttools.ErrUnavailable`.
- Results are bounded: text at 96 KiB (cut on a rune boundary, marked `[truncated]`), at most four images, UI trees at 400 nodes, screenshots at 1600 px on the longest side, image inputs at 6 MiB. A panicking tool returns an error instead of crashing.
- `Message` turns an error into what a client may see: known contract errors pass through, everything else becomes "the tool failed" so storage paths and internals do not leak.
