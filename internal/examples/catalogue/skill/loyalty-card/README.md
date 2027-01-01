# Loyalty card of a shop in the Wallet

Save it as the skill of the app: the slug is the package with dashes, here `com-greenleaf-example`, also in `actions.refresh`.

- `sync.ts` starts the app, waits for the request the app makes for its card and replays that request for the other paths. The app's sign-in goes along and the code never sees it.
- It reads the categories and every offer, not only the personal ones. An offer in a category the shop does not list loses the category and is counted in the answer.
- Rows are stored first and pictures after them, so a run that is cut still shows all offers. A picture is loaded once; one that fails is tried again the next time.
- When personal offers are turned off in the app, it turns on nothing in the profile: it says what and where in `ask`, which also stands on the card.
- `switch.ts` switches on what costs no points by tapping in the app, since a replay only reads, and waits for the answer of the shop to each tap.
- `wallet.ts` draws the card, its categories and offers and the table of purchases from the database. Nothing else writes to the Wallet.
- When the owner approved it, run it by itself: `tasks_schedule` with `skill: "com-greenleaf-example#sync"` and `every: "daily"`.
