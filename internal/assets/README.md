# assets

Images that agents and skills store for widgets and Wallet items, content-addressed under `<data>/assets/<sha256>` with a row in `assets` (id, MIME type, size, width, height, owner, created and last used, Unix seconds). Data refers to an image as `asset:<sha256>` (`Ref`, `ParseRef`, `Refs` finds them in any text).

- `Save(owner, bytes)` takes PNG, JPEG, GIF or WebP up to 8 MiB (`MaxBytes`) and 4096 px a side (`MaxSide`): the type is sniffed from the header, the image fully decoded (`agenttools/images`), then re-encoded as PNG, or as JPEG (quality 90) when it was one, so metadata, trailing bytes and polyglots never reach the store and an asset is never served as another type. The id is the SHA-256 of the stored bytes, so saving the same image again returns the same asset and only marks it used. Output over 8 MiB is refused. Errors: `ErrInvalid`, `ErrTooLarge`, `ErrTooMany`.
- Owners are caller keys as for widgets (`agent:<id>` for the built-in agent, `token:<id>` for MCP clients, `owner:owner`, `skill:<slug>`). At most 500 assets per owner, 5000 and 2 GiB in all (`ErrTooMany`), checked before anything is written. The row keeps the first owner.
- Files are written to a temporary name and renamed; a row whose file is gone is treated as not found and dropped by the next sweep.
- `Sweep` asks every `Source` registered with `Used` for the ids in use (the app registers the widgets' blocks and the Wallet items' data); used assets get `last_used` now, assets unused for 30 days (`KeepUnused`) are removed with their files, and stray files older than an hour are deleted. When any source fails nothing is removed. The app sweeps every 6 hours.
- HTTP: `GET /media/{sha256}` (and `HEAD`) needs `widgets.read` or the owner's session cookie (the panel's `<img>` sends it; same-origin, so the panel's `img-src 'self'` allows it). The answer has the stored `Content-Type`, `X-Content-Type-Options: nosniff`, `Content-Security-Policy: default-src 'none'; sandbox`, `Cross-Origin-Resource-Policy: same-origin` and `Cache-Control: private, max-age=31536000, immutable` with the id as `ETag`; anything that is not a stored id is a 404.
- Backups do not hold `<data>/assets` yet (docs/QUESTIONS.md); after a restore the images are missing and the sweep drops their rows.

`FuzzNormalize` is the fuzz target.
