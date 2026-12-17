# fdroid

F-Droid index v2 repositories as an `internal/catalogue` source. One `Source` is one repository; `Main` is f-droid.org.

- Nothing is fetched until somebody searches or opens a page (or `Refresh`). The first use answers `loading` and reads the index in the background; after that an index older than 6 hours, as often as updates are looked for, is read again while the old one keeps answering. A failure is tried again after a minute at the earliest (`unreachable`, or `broken` for an index that is malformed or does not match its checksum).
- The index comes through `appupdates.ReadIndex`: `https` only, at most 128 MiB, SHA-256 checked against `entry.json`, one package of at most 8 MiB in memory at a time. Each package is reduced to a capped record and written gzipped to a file in `Dir`; memory keeps name, summary, icon and place of each app. The new file replaces the old one only when the whole index was right. On 2026-12-17 the real index (75 MB, 5151 apps) took 4 seconds, 15 MiB of heap at the peak, 4.5 MiB kept and 9 MiB on disk (`go test -tags network -v -run RealIndex`).
- Search puts the exact package or name first, then names that start with the words, names, texts and package names that hold all of them; ties go to the latest update. An empty search lists the latest updates.
- Texts are English, else the first language of the entry. Screenshots are the phone's, else a tablet's.
- The suggested version is the newest one that runs on this processor, is no beta and has the signer the repository prefers.
- Several builds can share a version code; the suggested one is opened first, then one that fits. An entry with fields of the wrong kind is left out and does not take the others away.
- Decoders of the index have fuzz targets; paths with `..`, a host, a query or `%` are dropped.
