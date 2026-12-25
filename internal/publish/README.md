# publish

Pages for visitors made public (DECISIONS 290): what of the workspace's `public/<name>/index.tsx` is published, the links that open it, and the handler behind the port for pages. `internal/publicpage` builds the pages, `internal/reach` owns the port, `internal/app/reach.go` puts them together.

- **Only the owner's session publishes**, withdraws, makes links and previews. No operation has a scope, and there is no tool for it.
- **A published version is a copy.** It stays what visitors get, whatever happens to the file, until the owner publishes again: an edit, a revert and a build that fails change nothing. `Publish` names the version the owner saw and answers `ErrChanged` when the workspace holds another one.
- **A deleted page is withdrawn** with its links, in the same statement that forgets it (`ON DELETE CASCADE`). When a revert brings the file back, the page is private.
- **Links**: a secret one is `/s/<key>/` and ends after 7 days unless the owner says otherwise; the key is 32 random bytes, shown once and kept as a hash. A readable one is `/<name>/`, open to everybody and without an end by default. 20 for each page. An ended link gives its name free when the next link is made.
- **Preview** is a link of its own, `/p/<key>/`, to what the workspace holds. It lives an hour, in memory only, and ends when the page is withdrawn.
- **`Handler`** knows no session, reads no cookie, no key in a header and no body, sets no cookie, and has only `GET` and `HEAD`. A link that never was, one that ended and one that was withdrawn get the same 404. It answers only under the host name of the pages address, because a browser gives every port of one host the same cookies. The script is stored compressed, and the browser asks for each use whether its copy still counts, so stopping works at once. A script for a service worker is refused: it would go on after the page is withdrawn.
- **In the browser a page is an ordinary web page** and may load from other sites. Those learn the address of the site (`Referrer-Policy: strict-origin`), which embedded videos and maps ask for, and never the key in a secret link. All published pages of a server share one origin, so they can read what another one keeps in the browser.
- **Server functions do not answer visitors yet.** `call/<name>` is a 404, and the dialog that publishes says so.
- An export of the server holds neither published pages nor links, so a restored server shows nothing to strangers.
