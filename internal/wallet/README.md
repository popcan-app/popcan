# wallet

The Wallet: typed items agents and the owner collect — `card` (loyalty and payment-like cards with a barcode or QR number), `order`, `ticket`, `subscription`, `receipt`, `giftcard`, `pass`, `promo` and `offer` (an offer belongs to a card through `parentId` and is deleted with it). Stored in `wallet_items` with a transaction list per item in `wallet_tx`.

- Common fields (title, app, colour, number and code format, balance, status, deadline, action) plus a bounded `data` object for what a kind shows (fields, steps, receipt lines, stamps, tier, price and period, terms). Barcodes and QR codes are rendered in the panel from `number`; a barcode number must be printable ASCII. A secret code is kept in Stash and referenced by `stashSlug`, never stored here.
- "Needs action" (`wallet-summary`): active items with a deadline and an action label, soonest first, at most 20; the sidebar count is their number.
- Actions: `actionRef` names a skill function (`slug#fn`); `wallet-act` (owner session only) hands it to the `ActionRunner` interface, which the agent platform provides. While none is set it answers 503. `FakeRunner` records runs for tests.
- Limits: 5000 items, `data` at most 16 KiB after cleaning (24 fields, 12 steps, 100 lines), 200 transactions per item (oldest pruned). Text is cleaned of control characters and cut to its field cap.
- Lists are per kind, newest first (created time, then id) with keyset cursors; transactions are newest first.
