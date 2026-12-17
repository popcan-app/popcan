# home

The Overview widgets and the owner's layout.

- A widget comes from a `WidgetSource` (`Name`, `Widgets(ctx)`). `Add` registers any source; `AddBuiltin` registers Popcan's own (`InboxSource`, `BackupSource`, `WalletSource`, `NewsSource`), whose title, caption and args are translation keys and values for the panel. Only built-in sources can set `builtin`.
- Every widget is cleaned before it is shown: ids `[a-z0-9][a-z0-9._-]{0,63}` (prefixed with the source as `source:id`), texts cut and stripped of control and bidi characters, icon, accent, size, tone, kind, status and link from closed lists, numbers finite with progress clamped to `0..max`, at most `MaxItems` (8) list items and args, `MaxValues` (48) chart values. A widget without a title is dropped.
- A widget may instead carry a `definition`: a widget of the label kit's schema in the panel's form (`internal/widgetdef`, `View` mode: codes as modules or bars, images only under `/media/<sha256>`, actions only skill functions or run ids). It is checked again here and the widget is dropped when it fails; a built-in widget never carries one. Its `body` is then an empty `text`, its title comes from the definition, and `failing` lists up to 64 of its actions (`ValidRef`) whose function's last run failed. The panel renders it with the kit's `parseWidget` and `WidgetView`, all blocks; the caps above apply to `body` only.
- Caps: `MaxPerSource` (20) per source, `MaxWidgets` (100) in all; a source gets 2 s, and a source that errors or panics contributes nothing (its name is logged, nothing else).
- Order: widgets in the saved layout first, by saved position; the rest by source then id. Duplicate source names and duplicate widget ids keep the first.
- Layout: `SetLayout` replaces the whole layout in one transaction (order, size, tone, hidden; at most 200 entries, unknown ids kept so a widget that comes back keeps its place). `Reset` forgets it.
- Actions: a `shortcuts` body carries up to 8 shortcuts (id, label, icon, accent, `run` as `slug#fn`), a `gallery` body up to 8 shots (id, label, failed, an optional run id `run_…`), a `cta` body an action label and a `run`. Refs follow the skill slug and function grammar (`ValidRef`, `ValidRun` and `ValidSlug` delegate to `internal/widgetdef`, the one copy); a shortcut with a bad ref is dropped, a `cta` without a valid ref and label becomes `text`. No URL, image or link from a source reaches the panel through them: the panel runs a ref through `runs-start` with `source: "widget"`, so only an approved function runs and never with the owner's rights, and opens a shot's run through `runs-get`. `skill` names the skill that made a widget; built-in widgets never carry one.
- Server: `SetServer` plugs a `ServerReader` (`host.Sampler`); `Server` caps CPU samples at `MaxCPUSamples` (12) and answers `available: false` without a reader.
- API: `home-widgets` needs `widgets.read`; `home-layout-put` and `home-layout-reset` need `widgets.write`; `home-server` needs `servers.read`.

- Paused: `paused` lists the actions of a widget whose skill is paused because its app is not installed on the phone (DECISIONS 129); the panel shows them off.

- Faces (DECISIONS 140): a definition with a face is checked in `View` form as any other, so a secret in it, an image outside `/media/` or a map over its caps drops the widget.
- Taps (DECISIONS 141): `taps` names everything that can be pressed on a definition by its place, for `widgets-tap`; `rev` grows with every tap. `Shown` cleans one widget the same way for the answer to a tap.
- A widget with `sizes` can have only those: `BySize` is its definition for each, and a size it does not have falls back to one it has. `table` names its big table and `viewError` says why it is older than its data (DECISIONS 149).
