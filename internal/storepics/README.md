# storepics

Icons and screenshots of app stores, fetched by Popcan so that a store never sees the owner's browser.

- `Ref` gives an opaque reference for an address a catalogue named (`internal/appstore` calls it); `Get` takes only such a reference. A client can never name an address. References are made with a key of this process, at most 20000 are known, and after a restart the panel gets new ones with the page.
- `https` only, without credentials; every connection, also after at most 3 redirects, refuses private, loopback, link-local and reserved addresses at dial time. No cookies, no referrer, the user agent is `Popcan`.
- At most 8 MiB, PNG, JPEG or WebP by content, at most 8192 pixels a side and 16 million in all, checked before decoding (SEC-2, `FuzzRender`). The picture is scaled to 192 or 1440 pixels and encoded again as JPEG, or PNG when it has transparency, so nothing but pixels is served.
- `Pinned` is for the pictures of the shop of server apps (`internal/serverapps/shelf`): their addresses and SHA-256 are in this repository, no redirect is followed and another file is refused. They have a `Service` and a folder of their own, `shelfpics`, which holds all of them at once.
- The cache on disk holds at most 128 MiB and 5000 files and drops the ones not used the longest; it is not part of a backup. A failure is remembered for a minute. At most 3 pictures are fetched at a time, and equal requests share one fetch.
