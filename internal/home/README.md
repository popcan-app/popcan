# home

The Overview widgets and the owner's layout.

- A widget comes from a `WidgetSource` (`Name`, `Widgets(ctx)`). `Add` registers any source; `AddBuiltin` registers Popcan's own (`InboxSource`, `BackupSource`, `WalletSource`, `NewsSource`), whose title, caption and args are translation keys and values for the panel. Only built-in sources can set `builtin`.
- Every widget is cleaned before it is shown: ids `[a-z0-9][a-z0-9._-]{0,63}` (prefixed with the source as `source:id`), texts cut and stripped of control and bidi characters, icon, accent, size, tone, kind, status and link from closed lists, numbers finite with progress clamped to `0..max`, at most `MaxItems` (8) list items and args, `MaxValues` (48) chart values. A widget without a title is dropped.
- Caps: `MaxPerSource` (20) per source, `MaxWidgets` (100) in all; a source gets 2 s, and a source that errors or panics contributes nothing (its name is logged, nothing else).
- Order: widgets in the saved layout first, by saved position; the rest by source then id. Duplicate source names and duplicate widget ids keep the first.
- Layout: `SetLayout` replaces the whole layout in one transaction (order, size, tone, hidden; at most 200 entries, unknown ids kept so a widget that comes back keeps its place). `Reset` forgets it.
- Actions: a `shortcuts` body carries up to 8 shortcuts (id, label, icon, accent, `run` as `slug#fn`), a `gallery` body up to 8 shots (id, label, failed, an optional run id `run_…`), a `cta` body an action label and a `run`. Refs follow the skill slug and function grammar (`ValidRef`, `ValidRun`, `ValidSlug` are the one copy `internal/widgets` uses too); a shortcut with a bad ref is dropped, a `cta` without a valid ref and label becomes `text`. No URL, image or link from a source reaches the panel through them: the panel runs a ref through `runs-start` with `source: "widget"`, so only an approved function runs and never with the owner's rights, and opens a shot's run through `runs-get`. `skill` names the skill that made a widget; built-in widgets never carry one.
- Server: `SetServer` plugs a `ServerReader` (`host.Sampler`); `Server` caps CPU samples at `MaxCPUSamples` (12) and answers `available: false` without a reader.
- API: `home-widgets` needs `widgets.read`; `home-layout-put` and `home-layout-reset` need `widgets.write`; `home-server` needs `servers.read`.
