# telephony/fritzbox/fritzboxtest

A FRITZ!Box in memory for tests: the sign-in with its block time, the pages with SMS, the second confirmation and the telephony part of TR-064 behind digest and a certificate of its own making. `New(t)` starts it on loopback; `Dial` goes into `fritzbox.Options.Dial` and sends the ports of the box there: the pages with and without TLS, and TR-064, both with one certificate, whatever address is asked for.

It answers as a real box was seen to answer: HTML with status 200 without a session, the page `overview` for a page it does not know, error 866 for a telephone without a confirmation, and no confirmation for an hour after three that failed. What sending an SMS answers is taken from the script of the box's page and was not tried on a real one.

- `Press`, `DialCode` and the authenticator secret `TOTP` are the three ways to confirm.
- `Set(func(*Faults))` makes it slow to understand: `NoGSM`, `NoTFA`, `NoCountry`, `Redirect`, `Garbage`, `Huge`, `CutSend`, `LockAfterSend`, `SendState`, `NoMethods`, `NoTLS`, `OtherTLS`.
- `Expire` ends the sessions, `Plain` counts connections without TLS, `Failed` and `Started` count confirmations, `Clock` is its time, and `Wait` moves that on.
