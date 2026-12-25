# help

Ask for help: a one-time link the owner gives to somebody they trust, who then sees one phone's screen (and, if the owner chose, taps and types on it) without an account (DECISIONS 191).

## Guarantees

- **One link at a time, kept in `help_links`.** `Create` (owner's session only, `help-create`) ends the link before it as `replaced`, or `expired` if its time had passed. A link lasts 15 minutes by default and 60 at most. It outlives a restart: `Load` takes up the newest link still in time, with the helper who opened it, and ends the rest as `expired` or `replaced`. The table keeps the last eleven links and, for a link still running, only the SHA-256 of its token and of the helper's key; an ended link keeps neither.
- **The token is used once.** The link holds 32 random bytes; only their SHA-256 is kept. `help-claim` (public) exchanges it for a helper key in the HttpOnly, `SameSite=Strict` cookie `popcan_help` (`__Host-popcan_help` over https, where no other name is read); a second claim, an ended or an expired link answers 410, the same for all three.
- **The screen, masked.** `GET /api/v1/help/screen` checks the origin and the cookie, then streams JPEG frames of the chosen display at 4 per second and at most 1280 px, with the same masking of secrets as the panel. Input is read only for a link with control. A display the owner marked private (a signed-in Google account) is refused with 409, and checked again every 2 s; `help-visit` says so as `private`, and nothing about why the phone does not answer otherwise.
- **Audited and revocable.** `help-opened`, `help-input` (counted, the first 200 written), `help-revoked`, `help-expired` and `help-replaced` go to the audit log with the actor `helper:<id>`. `help-revoke` ends the stream at once; when the end could not be stored it answers 503, and the next look at the links stores it. The shell's status carries `helper` (`view` or `control`) while somebody watches, and the panel shows a banner.
- **No account.** A helper has no session, no scopes and no API but these three routes.
