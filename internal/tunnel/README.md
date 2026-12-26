# tunnel

Opens Popcan to the internet under a domain the owner has at Cloudflare, through a tunnel in the owner's own account (DECISIONS 296). [docs/ACCESS.md](../../docs/ACCESS.md) is the owner's guide.

## At Cloudflare

- `Zones` lists the domains a token reaches and keeps nothing. `TokenURL` opens Cloudflare's form for a token with three rights: Cloudflare Tunnel edit, DNS edit, Zone read.
- `Connect` looks whether either name has a record already and stops if so (`ErrTaken`). Then it makes the tunnel, its two routes and the two records, keeps the tunnel's key, and sets `server.origin` and `server.pagesOrigin`. Every id is stored as soon as it is known. When a step fails, what was made is taken back.
- `Disconnect` first asks Cloudflare with the token, so one that has expired, or belongs to another account, leaves the tunnel up: "not found" means gone only in the right account. Then it stops the helper, deletes the records and the tunnel, puts the earlier addresses back where they are still the tunnel's, and deletes both secrets. A record goes only when it has the id Popcan stored or the tunnel's name as its comment, is a `CNAME` and still leads to this tunnel. When Cloudflare refuses, the state is `unfinished` and the owner tries again, with a new token if need be, or forgets it here (`leave`).
- `Status` says what is going on (`doing`), since when Popcan is connecting (`since`), which addresses come back (`earlierPanel`, `earlierPages`) and why the last try failed (`failed`, kept in `tunnel_try` until one works). `ErrTaken` from `Connect` is a `TakenError` that names the host; the API points at `body.panel` or `body.pages`.
- `OpenApps` gives the apps on the server names below the same domain: one more route, `*.<domain>` to the apps' port, and `server.appsOrigin`. `RunNames` then keeps one record for each app that `Deps.Names` answers, made after the app ran for the first time and deleted when it is removed, and asks Cloudflare only when something changed. `tunnel_names` has them; a row is written before its record is made, so that a record whose id was lost is found by its comment. A name the owner has a record for is `taken` and never touched. What fails is said by its code in `AppNames` and tried again after 1 to 30 minutes, or at once after `LookAgain`, which also takes a new token and compares every name with Cloudflare; a name that works goes on meanwhile. When `server.appsOrigin` is no longer the tunnel's, the records go. While the part is off nothing is asked or changed there; `Disconnect` takes the records back all the same.
- `NameLeads` keeps the door from answering under a name without a record, `NameTaken` lets it give the app another one; the names of the panel and the pages in the tunnel are always taken.
- The API token and the tunnel's key are private entries of the Stash. Cloudflare's own words reach neither an error nor a log: an answer becomes one of the errors in `cloudflare.go`. Answers are capped at 1 MiB, ids and names must have the form Cloudflare documents before they enter a path, and the client reaches public addresses only and follows no redirect.

## The helper and its fence

`Run` keeps `cloudflared` (`Image`, pinned by digest) up through a `Runtime`, in production `docker.Tunnel`, and starts it again after 5 s, doubling to 5 min. `fence` is the wall around it:

- One container of Popcan's own image runs `popcan sidecar fence` with no network at all. The helper shares its network, so it sees one loopback and nothing else: no route to the home network, the host or the internet, on Docker and Podman alike.
- On that loopback the fence listens for the panel's port, the pages' port, two servers of Cloudflare's edge, and the two questions the helper asks `api.cftunnel.com` before it connects. Each connection becomes a stream of HTTP/2 over the container's standard input and output.
- The server's side (`Outside`) decides where a stream goes. The helper can only name an end, never an address. Cloudflare's names are fixed in the code and must resolve to public addresses.

A tunnel's routes can be changed in Cloudflare's dashboard. Because of the fence, whoever does that still reaches nothing but Popcan's three ports. The TLS between the helper and Cloudflare is checked by the helper; Popcan passes bytes on.

`HTTPS` answers a visitor who came to one of the names over plain http with a redirect, since Cloudflare passes both on.

Tests use a fake of the API and run both sides of the fence in one process; nothing here talks to Cloudflare.
