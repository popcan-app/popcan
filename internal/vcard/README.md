# vcard

Reads, changes and writes vCards (2.1, 3.0 and 4.0). Untrusted input boundary for contact imports and device contact sync.

- **An object is one card as it was written.** `Read` takes a file apart into `Object`s; pictures, dates, `X-` lines, groups, parameters and folds stay byte for byte, only line ends become CRLF. `Bytes` writes it, `Open` reads one back, `New` makes one (vCard 4.0) and `Call` gives a UID to a card without one.
- **`Card` is what Popcan understands of it**: UID, FN, N (family, given), ORG (first unit), TITLE, NOTE, BDAY, TEL, EMAIL (must contain `@`) and ADR (non-empty parts joined), with the label from `TYPE` or `X-ABLabel`. vCard 2.1 is read with quoted-printable text and Windows-1252. Text is unescaped and cleaned with `textcap` (control and bidi override characters dropped, lengths capped; the panel also isolates user text). A card without any name falls back to given and family name, organisation, first email, first phone.
- **`Set` changes only what differs between the old and the new card.** A number, address or place that stays keeps its line with all parameters; a corrected one keeps the parameters of the line it replaces. `N` changes only when the given or the family name does. `REV` is touched when it was there.
- **`Join` takes over from another card what only that one has**, for two contacts that become one.
- **Caps**: 16 MiB and 5000 cards for a file, 1 MiB for a card, 20 phones, emails and addresses in `Card`. Past a cap of the file the whole input fails with `ErrTooLarge`; an input with no card fails with `ErrEmpty`. `Skipped` counts the cards that were not taken: without any name, cut off, or too large. Never panics (`FuzzRead`: what is written reads again, and one change alters no other line).
- `Parse` gives the cards of a file without their objects.
