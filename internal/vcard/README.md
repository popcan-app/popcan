# vcard

Reads and writes vCards (3.0 and 4.0; 2.1 files parse where they use the same syntax). Untrusted input boundary for contact imports and device contact sync.

- `Parse` keeps UID, FN, N (family, given), ORG (first unit), TITLE, NOTE, BDAY, TEL, EMAIL (must contain `@`) and ADR (non-empty parts joined). Text is unescaped and cleaned with `textcap` (control characters dropped, lengths capped; bidi controls are left to the panel, which isolates user text). A card without any name falls back to given and family name, organisation, first email, first phone; a card with none of them is skipped.
- Caps: 2 MiB input, 5000 cards, 200 properties per card, 20 phones/emails/addresses per card. Past a cap the whole input fails with `ErrTooLarge`; an input with no card fails with `ErrEmpty`. Never panics (fuzzed); `Encode` output always parses again.
- `Encode` writes vCard 4.0 with CRLF and folded lines, in the order given.
