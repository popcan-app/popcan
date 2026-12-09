# sharedfiles

The shared folder of the server: plain files under `$POPCAN_DATA/shared`, reached through `filesapi` as the volume `shared`. It answers with the types and error codes of `deviceapi` (`not_found`, `conflict`, `rejected`, `storage`), so a device and the shared folder behave the same.

Guarantees:

- Paths pass `deviceapi.CleanPath` first, then every operation goes through `os.Root`: neither `..` nor a symbolic link reaches a file outside the folder. Links are listed as `link` and never copied.
- A write streams into `.popcan-parts` and is renamed over the target when every byte arrived and was synced, so a failed or cut-off upload leaves the old file as it was. The parts folder is hidden, cannot be addressed and is emptied at start.
- A write that would leave less than 512 MiB free is refused with `storage`. A file is at most `MaxSize` bytes (default `deviceapi.MaxFileSize`).
- Listings are sorted by name, at most 1000 entries a page and 100 000 a folder; unsafe names are counted in `skipped`.
- `Usage` sums at most 200 000 entries; the total is what is used plus the free space of the disk.

The folder is not mirrored onto devices: files are copied to and from them. Server backups do not include it; back up `$POPCAN_DATA/shared` with the host.
