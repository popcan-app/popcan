# widgets

Widgets that skills, MCP clients and the built-in agent make from code, shown on the Overview page (PLAN §10.4.5).

- A widget has an id (`[a-z0-9-]`, ≤ 48), an owner (`skill:<slug>`, `mcp:<token id>`, `agent`) and a `Definition` in the label kit's widget schema version 1 (`internal/widgetdef`): a title (≤ 80, `MaxTitle`, which the schema `widgets_schema` returns states too), an icon and accent from the kit's lists (`cart` and `mail` of the earlier list are taken as `shopping-cart` and `message`), card options (`hideHeader`, `flush`, `mono`; `tone` and `size` only set the first layout) and up to 64 blocks of the kit's 18 types. Codes are given as `{type: "code", format, value, label}` and drawn by the server; images are `asset:<sha256>` saved through `internal/assets` and must exist when the widget is saved (`SetAssets`; any caller's asset, DECISIONS 98); buttons, calls to action and shortcuts run skill functions (`slug#fn`); a gallery item may open a run. A counter is a `stat` with a `delta`, followed by a `spark` chart.
- `Preview` prepares a draft exactly as `Define` does (one function: cleaning, limits, assets, ownership of the id) and returns the stored form and the drawn one without writing anything.
- Errors name a path and a rule (`widgetdef.Error`, wrapping `ErrInvalid`) and reach agents and skills as they are, so a caller can fix the block it sent.
- A widget a skill defines (`skill:<slug>`) may only reference that skill's own functions (`ErrInvalid` otherwise); widgets from MCP clients and the agent may name any skill, and running one still goes through the skill review, also when the owner clicks it (Taps and state, below). A skill's widget links only to its own pages; any widget's `open:page:` link must name a page its skill declares, with params it takes (`SetLinks`, which the app answers with `skills.Skill.PageLink`), and a tap on it answers `open` with the panel's path `/pages/<module>/<page>?k=v`.
- Stored rows keep the definition's blocks as JSON in the stored form; rows of the earlier flat format (`kind` blocks) are converted when read. Card options are columns (migration 00264).
- Only the owner that defined a widget can redefine, update or remove it through code (`ErrForbidden`); the panel owner can remove any. At most 200 widgets in all and 20 per owner (`ErrTooMany`).
- The layout (size, tone, position, hidden) belongs to the panel owner: code never changes it, redefining a widget keeps it.
- HTTP: `widgets-list` (`widgets.read`, stored form), `widgets-layout` and `widgets-delete` (`widgets.write`).
- Overview: `Service.Home()` is a `home.WidgetSource` named `agents`; each visible widget carries its whole definition rendered for the panel (`View`: codes encoded, images under `/media/`; a block that no longer renders is left out, a widget with none is not shown), checked again by `internal/home`; the drawn form is kept per widget until it changes, so polling never redraws codes, and drawing stops at `home.MaxPerSource` widgets or when the source's budget runs out; a skill's widget carries its slug so the Overview can open the skill. `by` is the maker's name from `SetMakers` (the app: the built-in agent's name for `agent:*`, a token's name, a skill's slug), never the owner key; without it only a skill's slug is shown.

With `SetHealth`, Home lists in `failing` the actions whose function's last run failed.

With `SetPaused`, Home leaves out the widgets of paused or held skills and lists in `paused` the actions that call them (DECISIONS 129).

## Faces

A widget may have a `face` (`internal/widgetdef`, DECISIONS 140), stored as JSON next to the blocks (migration 00279); `Update` replaces the face only when one is given. Rows without one keep working as they were.

- A secret of a `reveal` block is written to the database and leaves it only through `Reveal` (`POST /api/v1/widgets/{id}/reveal`, `{block, updatedAt}`): the owner's session, never a token, answered `no-store`. `updatedAt` must be the one the owner looked at (`ErrChanged`, 409), so a widget saved in between cannot answer with another code; a second save within one second moves it one on. `List`, `Get`, `Define`, `Update` and `Home` answer without secrets, also to the caller that wrote them.
- `via` of a prompt is filled in by the server with the skill of its action, so the owner sees who really gets the text whatever `to` says.
- `SetGlass` gives the picture with the words on it its blurred crop and light and dark tones; without it, or when the picture is gone, the kit draws the words on the plain palette.

## Taps and state

`Tap` (`POST /api/v1/widgets/{id}/tap`, the owner's session, never a token) does what the owner pressed (DECISIONS 141): `{action, version, key}` and at most `done`, `undo`, `text` or `fields`. `action` is an id from `taps` of the home widget (`widgetdef.TapIDs`).

- Answers: `done`, `started` (with the run), `confirm` (with the Inbox item), `answered`, `open` (a page or a run), `stale` and `refused` with a reason; always with the widget as it is now, without secrets. `repeated` says the key had come before: nothing was done again.
- `widget_taps` (migration 00282) holds the keys. The tap, its change and the widget's state are written in one transaction (`SetTx`), before the function starts. `RunEnded` settles it when the run is over: a failed function takes its own change back. `Recover` settles what a restart cut off and never starts anything.
- `state.go`: the values of checks, counters and choices, by `widgetdef.StateKeys`, with what the maker last wrote. `Define` and `Update` merge them; `Get`, `List` and `Home` answer with them. `rev` grows with every tap and save, `updatedAt` only with a save. Bounds: one cell for each item or block there is, 8 past values and 8 open taps in a cell, 10 answers.
- A tap on a value a view keeps (`useState`, DECISIONS 234) runs nothing: `Publish` takes the initial values the drawing named, the tap changes the stored one together with its key, and `SetRedraw` has the views of the skill drawn again. It is `done` without a run, `refused` with `limit` at the end of a step, `not_approved` while the view waits for the owner (`SetDrawable`), and `stale` when the last drawing no longer has the value. `States` hands the values to the next drawing. All sizes share them.
- `Runner` runs functions and `Payments` asks the owner before one that pays; both are set by `internal/app`. Without them such a tap is refused, and `ErrDenied` from either refuses it as `denied`: a rule of the owner forbids paying in one of the function's apps. `PaymentAnswered` takes the first answer only and runs the version of the skill the request was made for.
- `GET /api/v1/widgets/events` (`widgets.read`) is server-sent events: `changed` with no content. `CloseStreams` ends them when the server stops.

`FuzzTap` and `FuzzState` are its fuzz targets.

## Drawn by a view

`Publish` stores every declared size a view of a skill drew (DECISIONS 149, `internal/views`), all or none; the size the owner chose is the widget's own row and the others are in `rendered_views`. Taps and `Reveal` carry the size the owner looked at. State is kept for all sizes together, so a counter keeps its value in another size, and a tick stays while one size still shows its item. Such a widget takes only its declared sizes, is not changed by `Define` or `Update` (`ErrInvalid`), and removing it in the panel hides it, because the view would draw it again. `ViewFailed` keeps the last one with the reason in `viewError`. `SetSeen` tells `internal/views` which of them the home page showed, so that those with the clock or the weather are drawn again only while somebody looks. `Stored` is what a card in a chat shows: no secrets and no call of the skill.

## On a phone

`Render` (`GET /api/v1/widgets/{id}/render?platform=android|ios&size=s|m|l`, `widgets.read`) is a widget drawn for a phone's home screen, the contracts `phone.Snapshot` (docs/PHONE.md, DECISIONS 207): the view form without secrets, the size drawn (the nearest one a view drew when the asked one is not among them; a widget drawn only wide is `ErrInvalid`), the kit's frame for that platform, `rev` (a hash of the tree), `ttl` (`PhoneTTL`, or `PhoneTTLLive` with the clock or the weather), `taps` and `links`: the presses whose `open:` link is still declared, with the panel's path. It never runs the skill; a widget a view draws tells `SetSeen` that it was looked at, as the Overview does. A widget the Overview leaves out is not drawn and never told seen: a hidden one is `ErrNotFound`, one of a paused skill `ErrPaused` (409). The answer is checked with `phone.Decode` before it leaves: more than `phone.MaxTaps` presses, or anything else the contract refuses, is `ErrInvalid`.

### As a picture

`GET /api/v1/widgets/{id}/render.png?platform&size&scale&theme&key` (`widgets-picture`, `widgets.read`, DECISIONS 241) is the same snapshot drawn by `internal/widgetimage`, for apps that only show an address. `SetPictures` gives the service what draws and who keeps the keys. The tree goes through `api.Server.Masked` before it is drawn.

- Both renders take the widget's key as a bearer token or as `key` in the address. A key asks 30 times at once and then every 2 seconds (`429` with `Retry-After`). `widgets-key`, `widgets-key-create` (answers the key once) and `widgets-key-revoke` belong to the owner's session.
- Both answer an `ETag` and `304` to `If-None-Match`. The JSON is `no-store`, the picture `private, no-cache`; neither is ever for a shared cache, and both say `Referrer-Policy: no-referrer`; refusals too (`api.Keyed`). For a caller something is hidden from, `rev` and both tags are made after the hiding and the ids of presses are numbered (DECISIONS 243). A picture without a photo that could not be read has no tag and is `no-store`.
- A phone app that holds the owner's session listens to `widgets/events` while it is open and then asks with the last `ETag`.
