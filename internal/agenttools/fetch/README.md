# agenttools/fetch

HTTP requests for skills, MCP clients and the built-in agent, run in the server (never inside a script).

- The policy comes from a callback per request (settings, skill host list): `Allow` host patterns (`host`, `*.suffix`, `*`), `Deny` patterns that always win, `HTTPSOnly`, `AllowPrivate`, `MaxBytes` (default 4 MiB, at most 16 MiB; a caller in code may set its own with `Request.MaxBytes`, which is never read from JSON), `Timeout` (default 20 s, at most 2 min), `MaxRedirects` (default 5). An empty allow list allows nothing.
- SSRF guard: the dialer checks the IP it actually connects to after DNS resolution, so DNS rebinding cannot reach loopback, RFC 1918, link-local (including the metadata address), CGNAT, ULA, multicast, documentation or reserved ranges unless `AllowPrivate` is set. Every redirect is checked against the policy again. No proxy from the environment is used.
- Requests: GET, HEAD, POST, PUT, PATCH, DELETE; URL ≤ 4096 bytes, body ≤ 1 MiB, ≤ 32 headers; `Host`, `Cookie`, hop-by-hop and proxy headers are dropped; URLs with credentials are refused.
- Responses keep a short list of headers (never `Set-Cookie`), the body as text when it is valid UTF-8 and base64 otherwise, cut at `MaxBytes` with `Truncated`. The body is untrusted content.
- Errors are `agenttools.ErrDenied`, `ErrInvalid` or `ErrTooLarge` and carry no URL or content.
