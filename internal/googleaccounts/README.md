# googleaccounts

The Google accounts of the phone, for the owner's own session alone (DECISIONS 163). It works while Google services are agreed to and run (`agreements.Keeper.Running`).

- `List` and `Remove` go through `accounts.google.*`. An address is only in answers to the owner and in the body of a removal, never in a URL, the log or the audit.
- `Start` makes a display of its own and opens microG's sign-in there. The owner types on the live screen: the server passes the keys on as for any screen and neither keeps nor logs them. One sign-in is open at a time; it ends when the account is there, whether or not the panel is open, when the owner closes it, after 10 minutes, when the service is switched off and when Popcan stops.
- `Private(display)` and `Open()` are for the guards in `internal/app/services.go`: while a sign-in is open nobody else gets its display (screenshots, streams, trees, pages, input, leases), types text or reads the tree of all displays. From the moment the display is made every new number counts as private. A display that could not be removed stays private until it is gone.
- After a start of Popcan the first look closes a sign-in an earlier run left behind, found by the name of its display. A phone that started again has new displays, so what was private is forgotten (`Event`, `Check`).

API: `google-accounts-list`, `google-accounts-remove`, `google-accounts-sign-in`, `google-accounts-sign-in-end` under `/api/v1/device/google-accounts`.
