# session

HTTP operations for signing in and out: state, setup and recovery links, password, passkeys (WebAuthn begin/finish pairs) and API tokens. Every write that changes how the owner gets in is owner-only (an API token never can). Starting to add a passkey, making a token and making new recovery codes need a sign-in of the last 10 minutes and answer 428 otherwise. A new password ends every other session. Sessions are set as an HttpOnly, SameSite=Strict cookie, Secure behind HTTPS.

Refusals carry a code for the panel: `link-used` and `link-expired` (400, only to somebody who has a link this server made; every setup link is used once there is an owner, which `session-state` says to everybody anyway), `passkey-refused` and `code-refused` (401), `passkey-expired` (400) and `limited` (429, with the seconds to wait in `retryAfter` and `Retry-After`). `recover-code` says in `expires` until when its token sets a new password.

`setup-check` of a working setup link also says in `server` what the machine has for a phone (`doctor.Fits`). Nobody else gets it before the sign-in.

`tokens-create` makes a `lite` token unless it is asked for `dev`; `tokens-mode` and `tokens-chat-rights` change a token later (DECISIONS 145). All take the owner's session only.
