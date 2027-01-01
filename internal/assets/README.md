# assets

Images that agents and skills store for widgets and Wallet items, content-addressed under `<data>/assets/<sha256>` with a row in `assets` (id, MIME type, size, width, height, owner, created and last used, Unix seconds). Data refers to an image as `asset:<sha256>` (`Ref`, `ParseRef`, `Refs` finds them in any text).

- `Save(owner, bytes)` takes PNG, JPEG, GIF or WebP up to 8 MiB (`MaxBytes`) and 4096 px a side (`MaxSide`): the type is sniffed from the header, the image fully decoded (`agenttools/images`), then re-encoded as PNG, or as JPEG (quality 90) when it was one, so metadata, trailing bytes and polyglots never reach the store and an asset is never served as another type. A JPEG's EXIF orientation (APP1, IFD0 tag 0x0112) is read before re-encoding and applied to the pixels, since the tag itself is dropped and phone photos would otherwise show rotated or mirrored. The id is the SHA-256 of the stored bytes, so saving the same image again returns the same asset and only marks it used. Output over 8 MiB is refused. Errors: `ErrInvalid`, `ErrTooLarge`, `ErrTooMany`.
- `Colors(bytes)` reads an image with the same type and size checks as `Normalize` and answers up to four dominant colours (`Swatch{Color "#rrggbb", Share}`, largest first): k-means over a 64 × 64 sample of the pixels at least half opaque, seeded deterministically from the farthest pixels, so the same image always gives the same answer. `internal/applook` uses it on app icons.
- Owners are caller keys as for widgets (`agent:<id>` for the built-in agent, `token:<id>` for MCP clients, `owner:owner`, `skill:<slug>`; `wallet:apps` for the app icons of Wallet looks). At most 1500 assets per owner, 20000 and 2 GiB in all (`ErrTooMany`), checked before anything is written. An owner at its 1500 first gets back its own assets that no source references and nobody saved or used for a day (`ReclaimAfter`), oldest first, so a daily refresh that crops new pictures does not fill up. The row keeps the first owner.
- Files are written to a temporary name and renamed; a row whose file is gone is treated as not found and dropped by the next sweep.
- `Sweep` asks every `Source` registered with `Used` for the ids in use (the app registers the widgets' blocks, the drawn views, the Wallet items' data and looks, and every value of the skills' and agents' databases that holds `asset:`, read by `agentdata.Store.Find`, so a picture a capture gave a skill stays while its database names it); used assets get `last_used` now, assets unused for 30 days (`KeepUnused`) are removed with their files, and stray files older than an hour are deleted. When any source fails nothing is removed. The app sweeps every 6 hours.
- HTTP: `GET /media/{sha256}` (and `HEAD`) needs `widgets.read` or the owner's session cookie (the panel's `<img>` sends it; same-origin, so the panel's `img-src 'self'` allows it). The answer has the stored `Content-Type`, `X-Content-Type-Options: nosniff`, `Content-Security-Policy: default-src 'none'; sandbox`, `Cross-Origin-Resource-Policy: same-origin` and `Cache-Control: private, max-age=31536000, immutable` with `"<id>"` as `ETag`; anything that is not a stored id is a 404.
- Backups do not hold `<data>/assets` yet (docs/QUESTIONS.md); after a restore the images are missing and the sweep drops their rows.

`Shown(src)` answers the bytes behind `/media/<id>` and `/media/<id>/blur` to code that draws a widget itself (`internal/widgetimage`).

`FuzzNormalize` is the fuzz target.

`OwnerAssets` counts an owner's assets and `DeleteOwner` removes the ones no other owner uses, for Delete integration (DECISIONS 129).

## Glass

Words on a photo stand on a blurred piece of it. A live blur in the browser is slow, differs between platforms and leaves the contrast to chance, so the server makes a second picture: `Frost` scales an image to 96 px, blurs it and answers a JPEG with its lightest, darkest and average colour, and the kit picks the ink from those. `Service.Glass(id)` keeps up to 64 of them in memory, nothing is written to disk. `GET /media/{id}/blur` serves it with the same rights and headers as the picture. `FuzzFrost` is its fuzz target.
