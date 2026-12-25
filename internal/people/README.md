# people

The contract of the people the owner lets into apps of the server (MOD-1): `Service`, what it asks of the apps (`Apps`), and the operations `people-*` for the owner and `me-*` for these people, who are called members. The service itself is still to come. Everything is behind `serverapps.enabled`, as in `internal/serverapps`.

- A member is no user of Popcan: they get a list of apps, their passkeys and nothing else. They have no password.
- Their session is a `pcm_` token in the cookie `popcan_member` and a row of `people_sessions`. `auth.Authenticate` knows neither. Only operations marked with `api.Members` ask `Service.Member`, and `TestAMemberReachesOnlyWhatIsListed` in `internal/app` compares them with a list written by hand.
- When a browser has both cookies, the owner's counts. `me-*` answers the owner 403 with the code `owner`.
- They sign in with ceremonies of their own (`me-sign-in-*`), not through the owner's.

What the service must do:

- Tokens of sessions and invitations are stored as hashes (`auth.HashToken`). An invitation works once and until it ends; a new one ends the one before.
- An unknown, used or ended invitation is `auth.ErrBadToken`, `auth.ErrLinkUsed` or `auth.ErrLinkExpired`, a refused passkey `auth.ErrPasskeyRefused`, an old ceremony `auth.ErrCeremony`. `api.Err` gives them their codes.
- Ceremonies are counted and limited for each visitor, as in `internal/auth`.
- `SetApps`, `SignOut` and `Remove` hold at once, also for connections that are open. `Remove` and `DeleteLogin` delete the password in Stash before the row, which the database insists on.
- The last passkey of a member is not deleted by themselves (`ErrLast`).
- `Login` answers only the login of the person who asks.
