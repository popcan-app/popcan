# call

What the ways to places over HTTP share: requests that wait out a limit, access tokens, and uploads in pieces.

- `Caller.Do` sends a request again when that is safe: after a limit of speed, for 2 minutes at most, after a server that failed, three times, and once with a new access token after a 401. `Judge` says what an answer of the cloud means.
- `Tokens` renews one at a time, 5 minutes before the end. A new refresh token is kept before the access token that came with it is used; when it cannot be kept, nothing uses that access token, and the next call tries to keep it again. After `engine.ErrSignedOut` nobody asks the cloud again with this grant.
- `Pieces` cuts an upload into pieces that are held in memory, so that each can be sent again.
- Answers are capped, and no error carries one, an address or a token.
