# assets

The on-disk cache of popcan.app images (news images, achievement previews, provider logos) under `POPCAN_DATA/link-assets`, one file `<sha256>.asset` per image.

- `Put(sha, data)` stores only data whose SHA-256 is `sha` (lower-case hex, `ErrHash`), non-empty and at most `MaxItem` (default 4 MiB, `ErrTooLarge`), written to a temporary file and renamed.
- Bounded: at most `Cap` bytes (default 64 MiB) and `MaxN` files (default 2048); beyond either, the least recently used files go first (ties by hash), never the one just stored.
- `Get` re-hashes the file and drops it when it no longer matches (`ErrMissing`), so a file changed on disk is never served.
- `Retain(keep)` drops every file `keep` refuses (the link keeps only what the current bundle references); `Clear` empties the cache.
- `Open` rebuilds the index from the directory and deletes anything that is not a well-formed cache file within the limits.
- Safe for concurrent use.
