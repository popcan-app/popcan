# Loyalty card of a shop in the Wallet

Save it as the skill of the app: the slug is the package with dashes, here `com-greenleaf-example`, also in `actions.refresh`.

- `sync.ts` starts the app, waits for the request the app makes for its card and replays that request for the other paths. The app's sign-in goes along and the code never sees it.
- It switches on what costs no points by tapping in the app, since a replay only reads, and waits for the answer of the shop to each tap.
- `wallet.ts` draws the card, its offers and the table of purchases from the database. Nothing else writes to the Wallet.
- When the owner approved it, run it by itself: `tasks_schedule` with `skill: "com-greenleaf-example#sync"` and `every: "daily"`.
