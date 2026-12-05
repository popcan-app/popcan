# session

HTTP operations for signing in and out: state, setup and recovery links, password, passkeys (WebAuthn begin/finish pairs) and API tokens. Every write that changes how the owner gets in is owner-only (an API token never can). Sessions are set as an HttpOnly, SameSite=Strict cookie, Secure behind HTTPS.
