# people

The people the owner lets into apps of the server (MOD-1): `Service`, its one implementation `People`, what it asks of the apps (`Apps`), and the operations `people-*` for the owner and `me-*` for these people, who are called members. Everything is behind `serverapps.enabled`, as in `internal/serverapps`.

- A member is no user of Popcan: they get a list of apps, their passkeys and nothing else. They have no password.
- Their session is a `pcm_` token in the cookie `popcan_member` and a row of `people_sessions`. `auth.Authenticate` knows neither. Only operations marked with `api.Members` ask `Service.Member`, and `TestAMemberReachesOnlyWhatIsListed` in `internal/app` compares them with a list written by hand.
- When a browser has both cookies, the owner's counts. `me-*` answers the owner 403 with the code `owner`.
- They sign in with ceremonies of their own (`me-sign-in-*`), not through the owner's.

What it guarantees:

- Tokens of sessions and invitations are stored as hashes. An invitation works once, for seven days. `InviteAgain` is for a lost link or a lost passkey: the link before it, every passkey and every session of the person end, their apps and logins stay.
- An unknown, used or ended invitation is `auth.ErrBadToken`, `auth.ErrLinkUsed` or `auth.ErrLinkExpired`, a passkey that was not accepted at the sign-in `auth.ErrPasskeyRefused`, one that was not made `auth.ErrPasskey`, an old ceremony `auth.ErrCeremony`.
- A ceremony serves the one thing and the one person it was begun for, once. Members' ceremonies are counted apart from the owner's.
- A passkey must ask who holds it and name its person. The sign-in names nobody's passkeys.
- `SetApps`, `SignOut`, `InviteAgain`, `Remove`, `DeletePasskey`, `SignOutOthers` and `SignOutMe` hold for the next request. Then `Deps.Ended` is told, which has to look at every connection that is still open; door sessions are gone with the session already. One lock keeps a passkey or a session that was on its way from landing afterwards, and `FinishPasskey` and `DeletePasskey` ask for the session again: a request is let in by its head, and its body can come much later.
- The keys of a person's devices (`internal/devicekeys`) end with `SignOut`, `InviteAgain` and `Remove`, and with `SetApps` for the apps taken away. `SignOutOthers`, `SignOutMe` and a new sign-in leave them: they are no browsers, and the person ends each one in the list.
- `Remove` closes everything first and then deletes the passwords in Stash, so a Stash that fails leaves somebody who cannot come in and whom the owner can remove again.
- A sign-in or an invitation accepted in a browser that is signed in already ends the sign-in it replaces, with its door sessions. Otherwise "Sign out here" would leave the apps open, and the next person at that browser would open them as the one before.
- A passkey is added only within `stash.revealMinutes` of a sign-in, as for the owner; later the operation answers 428.
- The last passkey of a member is not deleted by themselves (`ErrLast`). Removing another one signs out every other browser.
- `Login` answers the login of the person who asks, for an app that is open to them now. Every look is in the history of the entry.
- `LoginOf` is the login name of a person for apps that ask Popcan who somebody is. It is made once from the name, is never given to somebody else and stays when the name changes.
- `Person.Accounts` says what account somebody has in an app (DECISIONS 561): `itself` comes without the owner, `joined`, `apart` and `given` have a sign-in the owner gave. `apart` is one the app and Popcan could not put together, so only an opening from Popcan gets in. `taken` is a name somebody else has in an app where Popcan makes the accounts, and nobody gets in by it. How an app comes to accounts is asked of `Apps.Accounts`.
- The sign-in of an account Popcan made is not deleted (`ErrMade`, DECISIONS 562), since nobody else knows its password; it goes with the person. Until the account is there, the person sees no password of it.
- `LastSeen` is exact to a minute. Nothing here knows which app somebody opened.

`peopletest` has a passkey in software and a fake of `Apps`.
