# widgets

Widgets that skills, MCP clients and the built-in agent make from code, shown on the Overview page (PLAN §10.4.5).

- A widget has an id (`[a-z0-9-]`, ≤ 48), an owner (`skill:<slug>`, `mcp:<token id>`, `agent`), a definition (title ≤ 80, an icon from a closed list, an accent from the kit's accents) and up to 8 blocks: `stat`, `chart` (`line`, `spark`, `bar`, ≤ 200 values), `list` (≤ 20 items with a kit status), `text` (≤ 2000 runes), `progress`, `shortcuts` (≤ 20, each a label, an icon from `home.Icons()` and a `run` ref `slug#fn`), `gallery` (≤ 20 shots, each a label, a failed flag and an optional run id) and `cta` (text, an action label and a required `run` ref). Blocks are ≤ 64 KiB as JSON; control characters (other than newline), NaN and infinities are refused. `ParseBlocks` decodes untrusted JSON with unknown fields refused and has a fuzz target.
- A widget a skill defines (`skill:<slug>`) may only reference that skill's own functions (`ErrInvalid` otherwise); widgets from MCP clients and the agent may name any skill, and running one still goes through the skill review, also when the owner clicks it (`runs-start` with `source: "widget"`).
- Only the owner that defined a widget can redefine, update or remove it through code (`ErrForbidden`); the panel owner can remove any. At most 200 widgets in all and 20 per owner (`ErrTooMany`).
- The layout (size, tone, position, hidden) belongs to the panel owner: code never changes it, redefining a widget keeps it.
- HTTP: `widgets-list` (`widgets.read`), `widgets-layout` and `widgets-delete` (`widgets.write`).
- Overview: `Service.Home()` is a `home.WidgetSource` named `agents`; each visible widget shows there with its first block, cleaned again by `internal/home`; a skill's widget carries its slug so the Overview can open the skill. Order, size, tone and hiding on the Overview follow the home layout.

With `SetHealth`, Home marks shortcuts (`failing`) and actions (`runFailing`) whose function's last run failed.
