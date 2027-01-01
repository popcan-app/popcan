# Wallet: loyalty card of a shop, coupons, offers, points, balance, purchases, receipts

`sync` reads the app's own responses into the database, `wallet.ts` draws the Wallet from it. Look for five requests: card, points, coupons, personal offers, purchases. Look at each tab once, then save the code below with your paths and fields; skills_check and skills_test say the rest. Its types, tests and fixtures: examples_get `loyalty-card`.

## Card and balance

- Kinds: card, order, ticket, subscription, receipt, giftcard, pass, promo; an offer only inside `offers` of a card.
- Needed: `key` (stable), `kind`, `title`. `package` gives icon and colour.
- `number` is printed, `codeValue` is what the code holds when that differs, `codeFormat`: qr, aztec, pdf417, datamatrix, code128, code39, code93, ean13, ean8, upca, upce, itf, codabar, none.
- `balance: "1240"`, `unit: "points"`, `balanceValue: "€12.40"`; `data`: `tier`, `tierNext`, `stamps: [3, 10]`, `note`, `fields`.
- `actions: { refresh: "<slug>#sync" }` is a button.

## Coupons and personal offers

- `offers` of the card, at most 100, each with its own `key`; one you leave out ends.
- `deadline` in seconds. Leave `status` out also when it is switched on and say so in `badge`: `done` means used, and such an offer stays in the Wallet.
- `data`: `offerKind` (info; coupon or code with a `number`; activate with `actions.activate`), `badge` (12 characters), `terms`, `details`, `image` (assets.save).
- `traffic.replay` sends only GET, so to switch one on tap in the app and wait for the shop's answer. Never one that costs points or whose price is missing.

## Purchase history and receipts

Rows of the database that `table` of the card names, not an item each: the server pages and searches them, `child` opens the lines of one.

## Schedule

After the owner approved it: tasks_schedule with `skill: "<slug>#sync"`, `every: "daily"`.

## The code

{{loyalty-card: index.ts db.ts parse.ts sync.ts wallet.ts}}
