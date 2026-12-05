# devicesapi

HTTP operations for devices, under `/api/v1/devices`. Reads need the scope `devices.read`, everything that changes a device or sends it input needs `devices.write`.

## Operations

- Devices: list, get, create (optionally started), update (name, resources), start, stop, restart, delete.
- Snapshots: list, create, restore, delete; the provider allows them only on stopped devices (409 otherwise).
- State and settings: `GET state`, `PATCH settings` (rotation, locales, timezone, 24-hour clock, theme, airplane, Wi-Fi, battery, location, resets), `GET health` (events connection and hello features).
- Displays: list, create a Popcan display, remove (display 0 cannot be removed), screenshot as PNG or JPEG (`format`, `maxSize`, `quality`). When the device cannot capture the main screen the screenshot answers 501.
- Input: tap, swipe, key per display; text into the focused field.
- UI: tree, find, act. Selectors are validated (depth, one positional relation) before they reach the device.
- Apps: list, icon (PNG checked before it is served), launch.
- Packages: list, uninstall, and install in two steps: `PUT /api/v1/devices/{id}/packages/uploads/{upload}?name=` streams the body (Content-Length required, at most 4 GiB, at most 2 uploads at once) to the sidecar, then `POST /api/v1/devices/{id}/packages` installs the uploads and waits up to 5 minutes for `packages.installed` or `packages.failed`.
- Notifications: list, open, action, dismiss, clear all.

## Display stream

`GET /api/v1/devices/{id}/displays/{display}/stream` is a WebSocket. It needs `devices.write` and is authenticated like every raw handler (`api.Server.Raw`): a bearer token, or the session cookie plus a same-origin `Origin`. Query: `fps` 1–15 (default 5), `maxSize` 0–4096 (default 1280), `quality` 10–95 (default 70).

The server polls `display.screenshot` at that rate and sends each frame as a binary JPEG message. A text message `{"type":"size","width","height"}` precedes the first frame and every size change; the width and height are display pixels, the coordinates input uses. The client sends text messages: `{"type":"tap","x","y"}`, `{"type":"swipe","x","y","x2","y2","ms"}`, `{"type":"key","code","meta"}`, `{"type":"text","text"}`, `{"type":"touch","touch":[...]}`; each is decoded by `DecodeInput` with caps (coordinates 0–100000, 64 touch events, 10 pointers, 64 KiB text) and a bad one answers `{"type":"error","code":"bad_input"}` without closing. A display the device cannot capture ends the stream with `{"type":"error","code":"unsupported"}`. At most 4 streams run at once; each holds one pooled device connection.

## Errors

Device error codes map to statuses: `not_found` 404, `bad_params` 400, `unsupported` 501, `busy` and install conflicts 409, `not_ready` 503, `timeout` 504, anything else 502. A stopped device answers 409, a full pool 503. Error bodies carry codes, never device content.
