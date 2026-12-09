# ddns

This server's name under `cans.page`: the client side of `github.com/popcan-app/contracts/dns`. It claims a name, gets a certificate for it, keeps the name's records up to date, serves the panel on it and answers popcan.app's probes.

Nothing runs unless both `link.enabled` and `link.ddns` are on (off by default).

- **Key.** `Options.Key` is `link.Keeper.DNSKey`: `dns.DeriveKey` of the server's popcan.app ID phrase, kept in memory only. Without an ID nothing is sent. Another ID drops the stored names and their certificate files.
- **Claim.** `POST /v2/dns/claims` with no name; popcan.app assigns a generated one, learnt by claiming again after 1, 2, 5, 15 and 60 minutes, then every 6 hours. `Choose` sends a chosen name with a voucher once (the voucher is never stored) and stores the name in `link.ddnsName`; the generated name stays in use until the chosen one is assigned, then it is withdrawn.
- **Status.** Answers are opened with `dns.OpenStatus` against the pinned root key and kept only when they are for this key and have a higher revision. Anything else is `ErrDocument` and changes nothing.
- **Updates.** `PUT /v2/dns/records`. `seq` is the larger of the last one plus one and the Unix time, saved before the request, so a restored backup never reuses one; a `409` reads the name's status and tries once more. `ddns` mode declares the addresses every 5 minutes (each minute for 5 rounds after a change), `cert` mode sends a daily keepalive. `429` and `503` hold every request back for at least the asked time; three refusals in a row forget the name and claim again.
- **Addresses.** `link.ddnsAddresses` (comma separated), or `https://ip4.cans.page/` and `https://ip6.cans.page/`, one per family. Only `dns.Public` addresses are declared. A family whose echo fails is left out of the update, so its lease lapses after 20 minutes.
- **Certificate.** ACME DNS-01 with `golang.org/x/crypto/acme` against `link.ddnsAcme` (Let's Encrypt by default): the challenge value goes into the name's TXT through a signed update, is removed afterwards, and a new certificate is ordered when a third of the lifetime is left. `$POPCAN_DATA/ddns/` (mode `0700`) holds `account.key` and `<name>.pem` (key and chain), each `0600` and replaced atomically; backups and the export leave them out. A refusal waits an hour and doubles up to a day; "Check now" shortens that to 15 minutes unless the authority asked for a longer wait.
- **Order.** Addresses are declared only once the certificate exists and the listener is open, so a probe never sees a server that cannot answer (that would count against the name). Until then the name is in `cert` mode.
- **Listener.** `link.ddnsListen` (`:443`) serves TLS 1.2+ for this name only (another server name gets no certificate, another `Host` gets `421`), at most 512 connections. With an empty setting a reverse proxy on the owner's side answers for the name and forwards to the normal listener.
- **Probe.** `Wrap` answers `GET /.well-known/popcan/dns` on both listeners with `dns.SignProbe`, only in `ddns` mode, only for this name and only for addresses declared within the last 20 minutes; everything else is an empty `404`.
- **Switching off.** `link.ddns` off sends one signed `off` update (retried for a day) and closes the listener with every open connection. `link.enabled` off sends nothing at all; published addresses lapse within 20 minutes. Every request, the certificate authority's included, passes a transport that checks the switches again, so switching off also stops an order that is under way.
- **Logs** carry an error code only: no name, address, key, voucher or body.

Two servers with the same popcan.app ID share one DNS key and overwrite each other's records; the panel shows that as another server updating the name.

## Tests

`ddns_test.go` runs against `contractstest.Edge` and an in-process ACME server through a recording transport. Attack tests: every switch off sends nothing, switching off in the middle of an order, forged, foreign, oversized and older statuses, private addresses, probes for undeclared addresses, names, ports and expired leases, foreign server names and hosts. Fuzz targets: `FuzzParseEcho`, `FuzzParseAddresses`, `FuzzRequestName`.

`TestITPebble` (`make it`) orders from a local [pebble](https://github.com/letsencrypt/pebble) started with `PEBBLE_VA_ALWAYS_VALID=1`; set `POPCAN_IT_ACME` to its directory (`https://localhost:14000/dir`). It skips without it and refuses an address that is not loopback.
