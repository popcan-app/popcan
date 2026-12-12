# appupdates

App updates from sources the owner adds: F-Droid index v2 repositories (PLAN D10). Uploads and skills offering an APK install through `devices-packages-install` as before; Play and APK mirrors are not sources (D14 g).

- A source is an `https` folder holding `entry.json` (no credentials, query or fragment; at most 32 sources). Redirects must stay on `https`, at most 5.
- `Check` reads `entry.json` (at most 64 KiB), then the index it names (at most 128 MiB; F-Droid's main index is about 74 MiB) and accepts the index only when its SHA-256 matches the entry; a source that fails keeps no updates and records a code (`bad_index`, `timeout`, `unavailable`), never a message from the server.
- The index is decoded as a stream (`DecodeIndex`, untrusted input, SEC-2): only packages installed on a running device are kept, at most 50000 package keys, 200 versions per package, 8 signers, 300 permissions; versions with a bad file name (not absolute, `..`, control characters), hash, size (up to 1 GiB), version code, or a `minSdkVersion` above the device's 36 are dropped. Labels are display text.
- An update is the highest version above the installed `versionCode` whose signer matches one of the installed app's signers (`signers` in `packages.list`, feature `packageSigners`; SEC-8). A device that does not report signers gets the highest version, and Android's own signature check refuses an install by another signer (`signature`). Equal input gives the same updates in the same order.
- `Open` streams exactly the announced size; `devices-apps-update` uploads it to the device, compares the device's SHA-256 with the index, discards a mismatch and only then installs. Updates are kept in memory and rebuilt every 6 hours and on `apps-updates-check`.
- `Index` and `Fetch` give `internal/extras` the same checked index of a pinned repository and an exact-size download, without adding it as a source.
