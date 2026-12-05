# Questions

What only the maintainer can decide, each with a recommended answer. An answered question moves to docs/DECISIONS.md.

## 1. Strings the panel needs that translations lacks

The sign-in, setup and command palette strings are in `web/src/i18n/pending/`. Recommended: move them into `popcan-app/translations` as namespaces `auth`, `commands` and `app`, then delete the pending files.

## 2. The sidecar listens on every interface of the device's network namespace

The sidecar shares the Android container's network namespace, so its port (7300) is reachable from apps on the device too; only the bearer token keeps them out. Recommended: when the device repository adds a way to pin the listener (D-10), bind it to the `popcan-devices` interface only, and keep the token check regardless.

## 3. Reaching sidecars on the internal network

`popcan-devices` is created `Internal`; the server joins it when it runs in a container (it finds itself by hostname when `/.dockerenv` exists). A server running directly on the host has no route into an internal bridge on every host. Recommended: support only the containerised server in production and keep `OpenNetwork` for the `it` tests.

## 4. Screen transport

The display stream polls `display.screenshot` and transcodes PNG to JPEG on the server, which costs CPU at 15 fps. The device repository is adding an `@popcan.screen` H.264 socket and JPEG screenshots with `quality`/`maxSize` (D-11). Recommended: switch the stream to H.264 over WebCodecs when the feature flag appears in hello and keep the screenshot path as the fallback.

## 5. Choosing the provider

`devices.provider` is read once when the server starts (`docker` by default, `fake` for development). Recommended: keep it that way and show "restart required" in the panel when it changes.

## 6. Traffic interception in the sidecar

`internal/mitm` is ready but the sidecar does not start it yet: it needs the server's `network.Service` decisions and per-device CA over the sidecar link. Recommended: add a server-to-sidecar control channel (pushed policy and CA leaf material) in the next devices change rather than having the sidecar call the server.

## 7. The popcan.app root key and the server's popcan.app ID

`internal/link` needs the root public key it pins and an identity (`pop1…`) to sign state requests. Neither exists yet, so news, achievements and support stay empty. Recommended: compile the root public key into the binary as a constant once the portal has generated it offline, and let the owner create or restore an ID (24-word phrase) from Settings → popcan.app, kept sealed in the Stash.

## 8. Support checkout parameters

The Support page opens the bundle's `siteUrl` with `amount`, `currency` and `period` (`month` or `once`). Recommended: the portal accepts exactly these three query parameters on that page and nothing else. With an ID, `link-support-pay` returns `siteUrl#t=<paytoken>` (scope `checkout` by default; `history` and `cancel` on request; the token's audience is the host of `siteUrl`), so the pay site at `siteUrl` must be the host that verifies tokens.

## 9. Agent platform

- **Type checking skills on save.** Skills are checked by describing them, not by the TypeScript compiler. Recommended: run `tsgo --noEmit` against `skills-types` in a background job after each save and show its errors as problems, without blocking the save.
- **Draft branches and a remote mirror for skills.** Every save goes to one branch and makes the skill pending. Recommended: keep that until two people edit skills; add a push-only mirror to a remote the owner names when asked.
- **Other model providers.** The setting offers `openai-compatible`, but only Anthropic is implemented. Recommended: add an OpenAI-compatible provider on the same `agent.Provider` interface when a local model is wanted, and keep consent required for any non-local base URL.
- **Agent page strings.** `web/src/i18n/pending/{agentp,agentdata,skillsp,tasks,usage}.json` hold the new strings. Recommended: move them into translations, folding `agentp` into `agent` and `skillsp` into `skills`.
- **Two widget layouts.** Agent widgets keep their own size, tone and order (`widgets-layout`), while the Overview orders them with the home layout. Recommended: drop `widgets-layout` once the Overview page edits agent widgets through `home-layout-put`.
- **Migration order on existing databases.** The agent tables are migrations 00020–00026, below main's 00040+; goose's provider refuses to apply lower versions to a database that already has higher ones. Recommended: before the first real install, either renumber into one sequence or open the provider with `goose.WithAllowOutofOrder(true)`.

- **Device logs and web content scopes.** `device_logs`, `web_pages` and `web_page` need only `devices.read`, like screenshots; Android logs and form values can hold what apps leak (tokens in URLs, user names). Recommended: keep `devices.read` for now, and add a separate `devices.logs` scope if the owner hands `devices.read` to clients they trust less than the agent.

## 10. Device API client and the host network

- **The device repository's Go client.** `popcan-app/device` now ships `proto` and `proto/prototest`, which overlap `internal/deviceapi` and `deviceapitest` (MOD-10). The device repository is public under Apache-2.0, so CI fetches the module without a token or `GOPRIVATE`. Recommended: replace `internal/deviceapi` with it in one change; until then Popcan keeps its own client, checked against the real image by `make it`.
- **Host addresses apps must not reach.** `net.isolation.set` also takes `subnets`: the Docker host's other addresses and the owner's LAN, where the panel and other devices' published ports listen. Popcan sets only the sidecar port today. Recommended: a panel setting listing those subnets (prefilled from the host's interfaces by `popcan doctor`), sent with the port on every connection.

## 11. The iroh link client

Relay, DDNS and joins over the relay need an iroh client, and iroh is Rust while Popcan is one Go binary. The portal's relay interop test expects a client binary with `--key`, `--socket`, `--bind`, `--relay` and `--relay-token`, which reports over a unix socket (`STATUS`). Recommended: a small Rust helper `popcan-link`, built from a crate in this repository and shipped in `ghcr.io/popcan-app/popcan`, driven by the server over a unix socket, following the CLI and control socket v1 frozen in `contracts/docs/LINK.md` (flags, key and ticket files, `STATUS`, exit codes), so the portal's interop test runs the same binary; connection requests over the socket are still to be designed and added there.

## 12. DNS of apps routed through a VPN exit

On Android 16 netd sends every resolver lookup itself (uid 1051), so a route carries only an app's own DNS sockets and its ordinary lookups go out directly, outside the app's VPN location. The device can send every resolver lookup to a DNS listener in the sidecar (`net.dns.set` with `all:true`), but it cannot tell which app asked. Recommended: turn on `all:true` with Popcan's DNS listener on every device that has a routed app, and have the listener resolve through the device's default exit (or one exit chosen per device in the Internet page); per-app DNS location stays out of reach until Android tells lookups apart.

## 13. Hosting and news fields the bundle lacks

The Hosting design shows a provider name, plan names and a promo title and text; the bundle's `Provider` has a slug, per-locale description, logo, badges and a bare promo code, and `Plan` has an id but no name. News has a severity but no category tag, so the design's Releases/Images/Tips/Product filter cannot be built; the panel filters by `all`, `unread` and severity instead. Recommended: add an optional per-locale `name` to `Provider` and `Plan`, a per-locale promo `title`/`text`, and an optional `tag` (closed list: `release`, `image`, `tip`, `product`) to `News` in `contracts/bundle`, filled by the portal admin; until then the panel shows the slug and plan id.

## 14. Where the server's popcan.app ID lives

Identity actions (pay link, merge, delete, export) and the state read all need `Options.Identity`, which nothing implements yet, so they answer 409 "no popcan.app ID". Recommended (as in 7): the owner creates or restores the 12-word phrase in Settings → popcan.app, stored sealed in Stash; merge takes the other ID's phrase once and never stores it.

## 15. Support page figures and achievement levels

The Support design shows where the money goes (percentages), a monthly goal with supporters and days left, and a short project timeline; the Achievements design shows a named level. The bundle carries none of these, so the panel leaves the first three out and derives levels from the catalog's maximum points (DECISIONS 44). Recommended: add to `contracts/bundle` an optional `support.spending` (closed list of slugs with integer percentages summing to 100), `support.goal` (per-locale title, goal and current in minor units, supporters, end date) and per-locale `support.story` entries, and a `levels` list (points threshold and per-locale title) next to the catalog, all filled by the portal admin.

## 16. Mail extras that need another component

- **DavMail gateway.** Should Popcan run DavMail (Exchange and Microsoft 365 as plain IMAP, SMTP and CalDAV) as a managed container on the owner's Docker host, on an internal network, with its sign-in token in Stash? Recommended: yes, as separate work with its own image pinned by digest, the GPL licence recorded in NOTICE, and a provider through the existing docker.sock mount. Until then the Mail page shows no DavMail group, and its COVERAGE rows stay todo-external.
- **Parcels in the mail reader.** Should parcel detection (carrier, tracking number, steps) live in Wallet, with Mail showing a ParcelCard and linking to /wallet? Recommended: yes. Wallet owns parcels, and Mail shows the card once Wallet offers a parcel-by-message lookup.

## 17. Contacts access defaults

- **Default level for tokens.** `contacts.access.token` ships as `all`, so tokens that already hold a contacts scope keep reading the whole book. Recommended: keep `all`, since the scope is already the owner's explicit choice.
- **Per-token levels.** The story lists individual tokens in the access matrix. Recommended: add a contacts level per token (a column owned by the auth stream), with the per-kind level as the default.
- **Stars and groups from devices.** Should they be accepted after an owner approval, for example through a per-device "trust stars and groups" switch? Recommended: no for now; favourites and shared labels are set in Popcan only.
