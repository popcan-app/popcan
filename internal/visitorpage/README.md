# visitorpage

The server's own pages on the port for visitors (DECISIONS 334): the shared look (`Style`), the headers (`Head`) and three notices.

- `Nothing` is 404 and the same bytes for a link that never was, one that ended and one that was taken back.
- `Busy` is 429 with `Retry-After`, `Resting` 503. Both are given without a word about whether the link leads anywhere.
- No script, nothing loaded from elsewhere, and no name of the product. `internal/bookings` draws the page of a booking with the same look.
