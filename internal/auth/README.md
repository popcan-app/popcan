# auth

The single owner's sign-in: password (argon2id, 10–1024 bytes) and passkeys (WebAuthn through go-webauthn; the relying party is the host the panel is opened on). There is no sign-up: the first owner is created through a one-time setup link (`pcu_…`, hashed at rest, single use, expires), and a lost password is reset through a recovery link minted on the server's console (`popcan recover-link`), which also ends every session.

Guarantees:

- Sessions (`pcs_…`) and API tokens (`pc_…`) are random 256-bit values stored only as SHA-256 hashes; sessions last `security.sessionDays` (30 by default). In its last 15 minutes `ExtendSession` (`session-extend`) gives a session another hour, up to a day past its length (DECISIONS 192).
- `Replace` is for a sign-in in a browser that is signed in already, as every confirmation is: the server apps opened under the old session go to the new one, and the old one ends, so that a sign-out closes them all. Without server apps the old session runs out by itself.
- `pcm_` starts the session of a member (`internal/people`), who is nobody to `Authenticate`. `Principal.Person` is set for them alone.
- `OnEnd` is told when sessions end or a token is revoked, and closes what they keep open (DECISIONS 306).
- API tokens carry scopes (`devices.read`, `devices.*`, `*`); the owner session can do everything. `TokenPrincipal(id)` gives a token's current scopes to code that acts for it later, and fails once the token is revoked or expired.
- `KeepWhileUsed` makes an everyday token last from each use as long as it did from its making; `SetMode` to `dev` ends that (DECISIONS 337).
- `RenamePasskey` renames a passkey; `State.PasswordAt` is when the password was set.
- A widget's key (`pcw_…`, a row of `api_tokens` with `widget`, DECISIONS 241) opens the snapshot and the picture of that widget through `OpenWidget` and is nobody to `Authenticate` and `TokenPrincipal`. A widget has one; a new one replaces it, and it goes with the widget. It ends when unused for as long as a new token may live (`access.tokenMaxDays`).
- At most 20 wrong passwords per visitor, 60 from an IPv6 /56 and 200 from everybody in 10 minutes, then `Login` fails with `ErrRateLimited`. `ChangePassword` counts wrong current passwords the same way, apart from the sign-in (DECISIONS 262). An attempt counts before its password is checked, so parallel ones do not pass the limit; a good password takes its attempt back. The caller names the visitor (`api.Request.Visitor`). The counting is `internal/attempts`.
- `ErrRateLimited` of a visitor is a `Limited` with the time until the next try would be taken.
- A used or expired link is remembered for 30 days by its hash, so that `CheckSetupToken` can tell `ErrLinkUsed` and `ErrLinkExpired` from an unknown one.
- Passkeys and recovery codes are never limited by passwords, so a stranger cannot lock them. A recovery code has 59 random bits and costs one lookup; no attempts are counted (DECISIONS 256).
- At most two password hashes (64 MiB each) are made at once; the others wait. `Setup` and `Recover` check their token before they hash anything.
- A sign-in or a password change that checked the old password fails when another one was set meanwhile, so nothing outlives a recovery. A changed password ends every session but the one that changed it. Once a link's token is taken, `Setup` and `Recover` finish even if the visitor has left.
- Pending WebAuthn ceremonies (`Ceremonies`, which `internal/people` uses for members, apart from the owner's) are kept in memory, at most 1024, for 5 minutes, each usable once. When they are full, the oldest of the visitor with the most makes room.
- The last way in cannot be removed: a passkey cannot be deleted when it is the only one and there is no password.
- Errors carry no content (SEC-3).

A token may be marked autonomous: its client works with nobody watching and never waits for the owner (DECISIONS 138). Only the owner's session sets the mark (`tokens-create`, `tokens-autonomous`).

`MarkCards` (owner only, `tokens-cards`) says that a token's client shows cards, for clients that do not say so. Such a client gets the codes that confirm payments (DECISIONS 139), so it is off for every new token.

A token has a mode (DECISIONS 145): `lite`, the default of a new one, or `dev`. `Principal.Can` is its scopes narrowed by the mode (`liteScopes`); `Principal.Holds` is the scopes alone, for what approved skills and the owner's agent do for it. `SetMode` and `SetChatRights` (`ChatToken` by default, or `ChatAgent`) belong to the owner's session.
