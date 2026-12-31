# oidc

Popcan as the sign-in of server apps (DECISIONS 515 to 517). `oidc.go` is the contract, `Provider` (`New`) the service behind it.

- **The question is asked in the browser at the app's own address**, `/.popcan/signin`, where `internal/door` knows the visitor. It calls `Service.Answer` (`answer.go`). `Refused` is an error that names the app's own form for a password.
- **All else the app asks at `Issuer`** over the way `spec.WaySignIn` (`inward.go`, `serve.go`): the document, `/keys`, `/token`, `/userinfo`. The socket says which app it is, never what the app sends (`Service.Take`). One app has 64 connections at most.
- `People` answers who somebody is at one app, `Apps` where that app is and whether it may ask now. `internal/app/signinapps.go` is both. Both are asked again at the token and at userinfo.
- `Place.On` is false until the accounts that were there are joined. Until then only `Arrangement` is answered.
- No app hears a real mail address, and no two apps can compare their people (`Service.Derived`).

## What is taken

Only `response_type=code` with `openid`. PKCE is checked when the app sends a challenge, with S256 alone; a verifier without one is refused. The way back is put together from an address Popcan knows and a path the pack names, so what the app sent is compared and never followed.

## Codes and tokens

In memory only (`grants.go`), kept as hashes, each for one app: a code once and for 60 seconds, an access token for 10 minutes, an ID token for 5. A person has 16 of each at one app; the oldest goes. A try that fails does not spend a code, and a code that comes twice ends the token it gave. `End` drops all of an app, also what a question on its way would still get.

The third question of a browser for one person and app within a minute is `ErrCircle`, and so is one that comes when the app has left the last code alone for 3 seconds. After it the count begins again.

## The key

One RSA key, one secret for the values of `Derived` and `Client`, and an id for the owner, made at the first use (`keys.go`, table `oidc_keys`) and never again. While they cannot be read, both answer nothing and no question is answered.
