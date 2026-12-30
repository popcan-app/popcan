# Phone home-screen contract

What a phone app needs to draw Popcan widgets on its home screen and open their pages (DECISIONS 207). There is no
phone app yet: this is the contract one will be built against. The wire types and their checks are the `phone`
package of [contracts](https://github.com/popcan-app/contracts): a phone reads with `phone.Decode`, `phone.ParsePath` and
`phone.DecodeResolved`, and the server checks every snapshot with the strict `phone.Check` before it leaves, since
`Decode` leaves out what it does not know. `internal/widgets/phone_test.go` compares the answer field for field
and draws the widget of the contract's `phone.Example()` to compare places and links; `internal/pages` tests read
every resolve answer with `phone.DecodeResolved`.

## Signing in

The phone app uses the owner's session, as the panel does. A token with `widgets.read` may read snapshots too; it can
never press anything (`widgets-tap` is the owner's session only). Lite tokens get no widgets.

An app that can only ask for an address (KWGT, Scriptable) uses the key of one widget, `pcw_…`, which the owner makes in
the widget's menu on the Overview (DECISIONS 241). It is sent as `Authorization: Bearer pcw_…` or as `key=` in the
address, opens the snapshot and the picture of that widget and nothing else, and ends when nobody uses it for as long as
a new token may live (Settings, Access). A key may ask 30 times at once and then every 2 seconds; more is `429` with
`Retry-After`.

## Snapshot

`GET /api/v1/widgets/{id}/render?platform=android|ios&size=s|m|l` (`widgets-render`, `widgets.read`, `private, no-store`):

```json
{"v":1,"id":"scan-docs","rev":"4f0c2a9d1b7e3c55","version":1766212800,"ttl":1800,"platform":"android","size":"s",
 "frame":{"w":172,"h":234,"tap":48,"pill":40,"paged":false},
 "tree":{"version":1,"title":"Documents","face":{…},"blocks":[…]},
 "taps":{"face.buttons.0":"m3xq5n2k7p4r6s2t"},
 "links":[{"actionId":"m3xq5n2k7p4r6s2t","kind":"page","path":"/pages/scan-docs/scan?mode=document"}]}
```

- `tree` is the widget as the panel draws it (label widget schema version 1): codes encoded, pictures under `/media/`,
  without the secret of a reveal block. Drawing it never runs the skill; a widget a view draws answers what the view
  last stored.
- A widget the Overview leaves out is not drawn: a hidden (removed) widget is `404`, and a widget of a paused skill is
  `409` until the skill runs again; neither keeps its view being drawn. A phone keeps its slot and asks again after
  the last `ttl`.
- `size` is what was drawn. A widget a view draws in fixed sizes answers the nearest size it has (`m`, then `l`, then
  `s` for `m`); one drawn only wide (`w`) is `422`.
- `frame` is the box of that size on that platform, from the kit's `facePlatforms`.
- `rev` is the first 8 bytes of the SHA-256 of the tree in hex: it changes exactly when the tree does.
- Where a value Popcan typed on the phone is hidden from the caller (anyone but the owner's session), `rev` and the
  `ETag` are made of the tree with the value hidden, so they do not change with it, and the ids in `taps` and `links`
  are only numbered (`hidden1`): they still say which place opens which link, and nobody but the owner's session
  presses them.
- `ttl` is 1800 seconds, or 900 for a widget a view draws with the clock or the weather (the shortest period Android
  runs background work at).
- `taps` names the action id of everything that can be pressed, by its place in the tree, as `home-widgets` does:
  a dotted path with list indexes as numbers (`face.buttons.0`, `blocks.3`) and `#<item id>` for an item. A widget
  with more than 256 presses (`phone.MaxTaps`), or whose answer the contract would refuse otherwise, is `422`.

## Picture

`GET /api/v1/widgets/{id}/render.png?platform=android|ios&size=s|m|l&scale=1..4&theme=light|dark`
(`widgets-picture`, `widgets.read`) is the same snapshot as a PNG of `frame` times `scale` pixels (`scale` is 2 and `theme`
is light when absent). An Android picture has round corners, an iPhone one is square. A picture has no presses.
`Cache-Control` is `private, no-cache`. When too many pictures are being drawn the answer is `503` with `Retry-After`.
A picture that lacks a photo the server could not read is `private, no-store` without an `ETag`, so the next request
draws it again.

## Learning of a change

- **While the app is open**: `GET /api/v1/widgets/events` with the owner's session as a bearer token. `changed` has no
  content and means that some widget changed; the app then asks for its snapshots again. The server ends a stream after
  15 minutes, and the app connects again.
- **Otherwise**: ask every `ttl` with `If-None-Match`. Both renders answer `304` without a body when nothing changed.
  The tag of a snapshot covers all of it, so it also changes when only a link or `version` does; `rev` still names the
  tree alone. The tag of a picture of a widget with a timer changes every minute.

## Presses

- **Without a page**: `POST /api/v1/widgets/{id}/tap` with `{action, version, key, size}` and the owner's session
  (DECISIONS 141): `action` from `taps`, `version` and `size` from the snapshot. The answer carries the widget as it
  is now; the phone asks for a new snapshot when it says something changed.
- **On a kept value** (`state:` in the tree, `useState` in a module): pressed the same way, in `taps` like any other and
  never in `links`. The answer is `done` without a run and still carries the older drawing; the view is drawn again
  about a second later, so the phone asks for a new snapshot then and sees a new `rev`. A snapshot is the widget as
  drawn: it carries no kept values, and a phone never works out the next one by itself.
- **With a page**: every press whose action is an `open:` link is in `links` with the panel's path. The phone opens
  `https://<the server it is paired with><path>` as an Android App Link or an iOS Universal Link, never another host.
  A link to a page its skill no longer declares is left out, as a tap on it would be refused. At most 64 links.
  `/.well-known/assetlinks.json` and `apple-app-site-association` are served only once a phone app is registered;
  the `popcan://` scheme is reserved and unused.
- **Opened from outside**: a phone opened by an App Link checks its path with `phone.ParsePath` (one of the panel's 9
  pages, or `/pages/<module>/<page>` with at most 8 sorted params) before it shows anything.
- **What a phone does not know**: only a place in `taps` can be pressed, never an action read from the tree. A place
  whose link the app does not know does nothing. A page that `widgets-tap` answers (`open`) is opened only if
  `phone.ParsePath` takes it.

## Resolve

`GET /api/v1/open/resolve?t=<open: action>` (`open-resolve`, `data.read`) answers `{kind: page|route, path, params}`:
the page found by its function's name and the params apart (DECISIONS 204, 206). A target that is not a link, or a
page or params the skill does not declare, is `422`; a skill or page that does not exist is `404`.

## Not built

- Push: a payload-free "rev changed" through the portal is an open question for the maintainer.
- Presses that open a run (`run:`) are not in `links`; a phone opens them in the panel.
