# widgets

Widgets that skills, MCP clients and the built-in agent make from code, shown on the Overview page (PLAN §10.4.5).

- A widget has an id (`[a-z0-9-]`, ≤ 48), an owner (`skill:<slug>`, `mcp:<token id>`, `agent`), a definition (title ≤ 80, an icon from a closed list, an accent from the kit's accents) and up to 8 blocks: `stat`, `chart` (`line`, `spark`, `bar`, ≤ 200 values), `list` (≤ 20 items with a kit status), `text` (≤ 2000 runes), `progress`. Blocks are ≤ 64 KiB as JSON; control characters (other than newline), NaN and infinities are refused. `ParseBlocks` decodes untrusted JSON with unknown fields refused and has a fuzz target.
- Only the owner that defined a widget can redefine, update or remove it through code (`ErrForbidden`); the panel owner can remove any. At most 200 widgets in all and 20 per owner (`ErrTooMany`).
- The layout (size, tone, position, hidden) belongs to the panel owner: code never changes it, redefining a widget keeps it.
- HTTP: `widgets-list` (`widgets.read`), `widgets-layout` and `widgets-delete` (`widgets.write`).
- Overview: `Service.Home()` is a `home.WidgetSource` named `agents`; each visible widget shows there with its first block, cleaned again by `internal/home`. Order, size, tone and hiding on the Overview follow the home layout.
