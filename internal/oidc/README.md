# oidc

Popcan as the sign-in of server apps (DECISIONS 512). `oidc.go` is the contract; the provider behind it is not built yet.

- **The question is asked in the browser at the app's own address**, `/.popcan/signin`, where `internal/door` knows the visitor. It calls `Service.Answer`.
- **All else the app asks at `Issuer`** over the way `spec.WaySignIn`. The socket says which app it is, never what the app sends (`Service.Take`).
- `People` answers who somebody is at one app, `Apps` where that app is and whether it may ask now.
- `Place.On` is false until the accounts that were there are joined. Until then only `Arrangement` is answered.
- No app hears a real mail address, and no two apps can compare their people (`Service.Derived`).
