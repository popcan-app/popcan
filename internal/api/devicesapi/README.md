# devicesapi

HTTP operations for the single phone, under `/api/v1/device`. Reads need the scope `devices.read`, everything that changes the phone or sends it input needs `devices.write`.

## Operations

- Device: `GET /api/v1/device`, `PATCH /api/v1/device` (name, resources), `POST /api/v1/device/start`, `stop`, `restart`.
- Snapshots: list, create, restore, delete under `/api/v1/device/snapshots`; the provider allows them only on a stopped phone (409 otherwise).
- State and settings: `GET state`, `PATCH settings` (rotation, locales, timezone, 24-hour clock, theme, airplane, Wi-Fi, battery, location, resets), `GET health` (events connection and hello features).
- Displays: list, create a Popcan display, remove (display 0 cannot be removed), screenshot as PNG or JPEG (`format`, `maxSize`, `quality`). When the device cannot capture the main screen the screenshot answers 501. Anyone but the owner's own session gets the screen with typed secrets blacked out or hidden (`Options.Secrets`, DECISIONS 138), in `/ui` and `/ui/find` too; 409 when a picture cannot be made safe.
- Input: tap, swipe, key per display; text into the focused field.
- UI: tree, find, act. Selectors are validated (depth, one positional relation) before they reach the device.
- Apps: list (with `running`), icon (PNG checked before it is served), launch (optional `user` 0–999), force stop (optional `user` query param 0–999), freeze (`POST apps/{package}/freeze`, feature `appFreeze`, optional `user` query param 0–999, body `{frozen}`), clear data and clear cache.
- Profiles (device feature `profiles`; without it 501): `GET /api/v1/device/profiles`, `POST /api/v1/device/profiles`, `DELETE /api/v1/device/profiles/{user}`, and `POST /api/v1/device/profiles/{user}/apps` (`{package}`).
- App settings (device features `appPermissions`, `appEnabled`, `appSizes`, `appAccess`; without them the device answers `unknown_method`, a 400): `GET apps/{package}/permissions` and `PUT apps/{package}/permissions/{group}` (`{level}`; a level the group does not allow is 400, a fixed group or the system app 409), `PUT apps/{package}/enabled`, `GET apps/{package}/size`, `GET` and `PATCH apps/{package}/access` (battery, background data, overlay and unknown sources only for apps that asked, supported links; an empty change is 422). Replies are cleaned in `deviceapi` before they are served.
- Contacts an app can see (`apps/{package}/contacts`, feature `contactsVisibility`): `everyone`, `none`, `favorites` (the device rule `some` with the group label `Favorites`, which the contacts sync gives favourite contacts) or `pick` (Popcan contact ids, at most 1000, `[A-Za-z0-9_-]{1,64}`, deduplicated and sorted; an empty pick is `none`). The device keeps the rule across reinstalls and restarts.
- App rules (`apps/{package}/policy`, where `{package}` accepts `com.pkg` or `com.pkg@<user>`): `agents` (stored in `internal/apppolicy`, enforced in the agent device layer with profile inheritance) and `forward` (the base package's notifications go to Inbox; a mute of `app:<package>` in `internal/inbox`). Both need `Options.Policy` and `Options.AppForwarding`; without them the operations answer 501.
- Packages: list, uninstall, and install in two steps: `PUT /api/v1/device/packages/uploads/{upload}?name=` streams the body (ids starting with `popcan-apk-` are Popcan's own and refused here and in installs; Content-Length required, at most 4 GiB, at most 2 uploads at once) to the sidecar, then `POST /api/v1/device/packages` installs the uploads and waits up to 5 minutes for `packages.installed` or `packages.failed`. `InstallResult` omits any unused upload/device ID and returns `{installed, package, versionCode, versionName, code}`.
- Notifications: list, open, action, dismiss, clear all.
- Browser windows (`POST` and `DELETE displays/{display}/browser`, `devices.write`, need `Options.Browsers`, else 501): open `{url, newWindow}` in the display's Chromium window, or close it. Only `http` and `https` URLs up to 2048 bytes (422 otherwise). The answer says whether the window is `watched`: `internal/browsers` reopens a watched window at the same URL when it goes by itself.
- Logs (`GET logs`, device feature `logs`; without it 501): the newest entries of the Android log, filtered by `package`, `level` (the lowest kept), `tags` (repeated, at most 32), `buffers` (repeated; main, system and crash when empty), `since` (ms) and `max` (1–2000, default 500; `truncated` when more matched). A filter `deviceapi.LogQuery.Validate` refuses is 422, an unknown package 404. Entries are capped in `deviceapi` (tag 128 bytes, message 4 KiB, unknown levels `?`) and are untrusted display text.
- Updates: `POST image/update` (snapshot, pull, recreate, roll back). When `Options.BeforeUpdate` is set it runs first with `image`; an error answers 409 and nothing is updated. Apps are updated by `internal/appinstall`.

## Display stream

`GET /api/v1/device/displays/{display}/stream` is a WebSocket. It needs `devices.write` and is authenticated like every raw handler (`api.Server.Raw`): a bearer token, or the session cookie plus a same-origin `Origin`. Query: `fps` 1–15 (default 5), `maxSize` 0–4096 (default 1280), `quality` 10–95 (default 70), `use` empty or `agent` (see Frame rates).

The server polls `display.screenshot` at that rate and sends each frame as a binary JPEG message. A text message `{"type":"size","width","height"}` precedes the first frame and every size change; the width and height are display pixels, the coordinates input uses. The client sends text messages: `{"type":"tap","x","y"}`, `{"type":"swipe","x","y","x2","y2","ms"}`, `{"type":"key","code","meta"}`, `{"type":"text","text"}`, `{"type":"touch","touch":[...]}`; each is decoded by `DecodeInput` with caps (coordinates 0–100000, 64 touch events, 10 pointers, 64 KiB text) and a bad one answers `{"type":"error","code":"bad_input"}` without closing. A display the device cannot capture ends the stream with `{"type":"error","code":"unsupported"}`. At most 4 streams run at once; each holds one pooled device connection.

## Frame rates

Both streams are capped when they open by `Options.FrameRates`, which the server reads from the settings `screen.viewerFps` (15, 24 or 30, default 30) and `screen.agentFps` (5, 10 or 15, default 10). A stream with `use=agent`, the panel's small screen beside an agent's chat, gets the agent rate; every other stream gets the viewer rate. A lower `fps` or `maxFps` in the query is kept, a higher one is lowered, and nothing goes above 30, the most the phone's compositor draws (device DECISIONS 108). A lower cap means fewer frames encoded on the phone and sent to the client; apps on the phone draw at the same pace whatever the cap, so it saves little of the phone's processor (DECISIONS 182). A changed setting applies to streams opened after it. Screenshots, which agents act on, have no rate: each is taken when asked (DECISIONS 180).

## Video stream

`GET /api/v1/device/displays/{display}/video` is a WebSocket carrying the device's H.264 screen stream (`@popcan.screen`), authenticated and limited like the display stream (the two share the 4-stream cap). Query: `maxSize` 0–4096 (default 1280), `maxFps` 1–60 (default and ceiling: the frame rate below), `bitRate` 100000–20000000 (default 4000000), `use` empty or `agent`; keyframes every 10 s.

A device without the `screen` feature, or a display it refuses to mirror, ends the stream with `{"type":"error","code":"unsupported"}`; clients then use the display stream above. Otherwise the server sends two text messages, `{"type":"video","width","height","codec":"h264"}` (the encoded size from the device) and `{"type":"size","width","height"}` (display pixels, the coordinates input uses), then one binary message per access unit:

| Bytes |                                                                                                                                                                                                                  |
| ----- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 0     | flags: bit 0 set for a keyframe; a keyframe always starts with SPS and PPS (the server prepends the last ones the device sent when an IDR comes without them), so a decoder can start or restart at any keyframe |
| 1–8   | timestamp, microseconds since the stream opened, big-endian unsigned                                                                                                                                             |
| 9–    | the access unit, H.264 Annex B with 4-byte start codes, Constrained Baseline                                                                                                                                     |

A new `size` message follows when a new SPS arrives and the display's size changed (rotation, resize); sizes inside the video come from the SPS. A still screen sends almost nothing and a fresh virtual display may send nothing at all: silence is not a stall. A keyframe asked for (by the client or after dropped units) comes with the next frame the phone draws, so on a still screen the client keeps its last picture until something changes. Input messages are those of the display stream, plus `{"type":"keyframe"}`, forwarded to the device as `{"keyframe":true}` at most every 250 ms. The stream ends with `{"type":"error","code"}`: `not_found`, `busy`, `failed`, `disconnected` or `ended` (the display went away).

Memory per connection is bounded: one access unit at most 4 MiB (`deviceapi.Splitter`), and the outgoing queue at most 16 units and 8 MiB. When a client reads too slowly, or the splitter reports a gap, the server drops units until the next keyframe and asks the device for one, instead of buffering.

## Errors

Device error codes map to statuses: `not_found` 404, `bad_params` 400, `unsupported` 501, `busy` and install conflicts 409, `not_ready` 503, `timeout` 504, anything else 502. A stopped phone answers 409, a full pool 503. Error bodies carry codes, never device content.

## Sound

`GET /api/v1/device/audio` is a WebSocket with the same authentication and `devices.write`. A device without `audioOut` gets `{"type":"error","code":"unsupported"}`. Otherwise the server opens `@popcan.audio` for Opus at 48 kHz stereo and 96 kbit/s, sends `{"type":"audio","codec":"opus","sampleRate","channels","preSkip","opusHead"}` (base64), then one binary message per packet: 8 bytes of big-endian timestamp in µs, then the Opus packet. Up to 50 packets wait for a slow listener; later ones are dropped, and a write that takes more than 2 s ends the stream. It counts against the 4 streams and uses a side socket of the device; the device allows 4 listeners.
