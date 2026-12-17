# googleaccounts

The Google accounts of the phone, for the owner's own session alone (DECISIONS 163). It works while Google services are agreed to and run (`agreements.Keeper.Running`).

- `List` and `Remove` go through `accounts.google.*`. An address is only in answers to the owner and in the body of a removal, never in a URL, the log or the audit.
- `Start` makes a display of its own and opens microG's sign-in there. The owner types on the live screen: the server passes the keys on as for any screen and neither keeps nor logs them. One sign-in is open at a time; it ends when the account is there, whether or not the panel is open, when the owner closes it, after 10 minutes, when the service is switched off and when Popcan stops.
- `Private(display)` and `Open()` are for the guards in `internal/app/services.go`: while a sign-in is open nobody else gets its display (screenshots, streams, trees, pages, input, leases), types text or reads the tree of all displays. From the moment the display is made every new number counts as private. A display that could not be removed stays private until it is gone.
- After a start of Popcan the first look closes a sign-in an earlier run left behind, found by the name of its display. A phone that started again has new displays, so what was private is forgotten (`Event`, `Check`).

API: `google-accounts-list`, `google-accounts-remove`, `google-accounts-sign-in`, `google-accounts-sign-in-end` under `/api/v1/device/google-accounts`.

**How Popcan Store talks to Google** (`store.go`, DECISIONS 164): not at all, anonymously, with a Google account of the phone, or with the store's own sign-in.

- What needs the owner's eyes, microG's question or the store's sign-in page, opens on the same kind of private display, made before the store is asked. `Private`, `Open`, the 10 minutes and the cleaning at the start hold for it too, and one of the two sign-ins is open at a time.
- Agreement and running service are asked before the store is asked and again after it answered. A choice with an account needs Google services too.
- A sign-in that fails leaves its code in `failed`; the answer is no error of the API.

API: `store-access-get`, `store-access-set`, `store-access-sign-in-end` under `/api/v1/device/store-access`, the owner's session only.
