# visitorpage

The server's own pages on the port for visitors (DECISIONS 334): the shared look (`Style`), the headers (`Head`) and the notices.

- `Nothing` is 404 and the same bytes for a link that never was, one that ended and one that was taken back.
- `Busy` is 429 with `Retry-After`, `Resting` 503. Both are given without a word about whether the link leads anywhere.
- `Say` draws a notice of the caller's words with one button or none; `internal/door` says with it why an app cannot be opened.
- No script, nothing loaded from elsewhere, and no name of the product. `internal/bookings` draws the page of a booking with the same look.
