# filesapi

HTTP operations on a device's shared storage (`/sdcard`), under `/api/v1/devices/{id}/files`. Reads need the scope `files.read`, everything that changes storage needs `files.write`; the device scopes (`devices.read`, `devices.write`) do not reach files. The owner session can do everything. Paths are query or body strings relative to the storage root and always start with `/`.

## Operations

- `files-list` `GET …/files?path=&offset=&limit=`: one page of a folder (limit up to 1000, device default 500), `total` entries and `skipped`, the entries left out because their names are unsafe or restricted.
- `files-stat` `GET …/files/stat?path=`, `files-mkdir` `POST …/files/folders` (with parents), `files-rename` `POST …/files/rename` (a new name in the same folder, never overwrites), `files-move` `POST …/files/move` (same device, `overwrite` opt-in), `files-delete` `DELETE …/files?path=&recursive=`.
- `files-transfer` `POST …/files/transfer`: copy or move up to 100 paths into a folder on this or another device (`toDevice`), with a conflict policy: `keep-both` (default, the new item becomes `name (2).ext`, up to 100 tries), `replace` (the existing item is deleted first) or `skip`. A move on one device is a device-side rename; anything else is streamed over `@popcan.files` and, for a move, the source is deleted after the copy finished. Each path succeeds, is skipped or fails on its own (`failed[].code`: a device code, `invalid`, `limit`, `conflict`). One request copies at most 2000 items, 16 folders deep and 8 GiB; a failure leaves what was already copied in place.
- `files-download` `GET …/files/content?path=&size=`: the file's bytes, streamed from the device. Always `application/octet-stream` with `Content-Disposition: attachment` (an ASCII fallback name plus RFC 5987 `filename*`), `X-Content-Type-Options: nosniff`, `Content-Security-Policy: sandbox` and `Cache-Control: no-store`, so nothing a device stores is ever rendered by the browser as a page. `size` reads only the first bytes (previews).
- `files-upload` `PUT …/files/content?path=&overwrite=`: the raw body is streamed to the device. `Content-Length` is required (411 without), at most 2 GiB by default (413 above), never more bytes than it says; an existing file needs `overwrite=true` and a folder is never replaced (409). The device's SHA-256 of what it wrote must match what was sent. It is a raw handler authenticated like every other (`api.Server.Raw`), documented in the OpenAPI document.

## Guarantees

- Every path is validated here before it reaches a device (`deviceapi.CleanPath`): absolute, at most 4096 bytes, valid UTF-8, no empty, `.` or `..` segment, no backslash, control or bidirectional control character, segments of at most 255 bytes, and never `Android/data` or `Android/obb` in any letter case. A refused path answers 422 and sends nothing to the device.
- At most 4 uploads, downloads and transfers run at once (503 above); each holds sockets from the device's side-socket pool.
- Device codes map to statuses: `not_found` 404, `rejected` 403, `conflict` 409, `storage` 507, a device without the `files` feature 501; the rest as in `devicesapi`. Bodies carry codes, never names or content, and nothing here logs a path.
