# Questions

What only the maintainer can decide, each with a recommended answer. An answered question moves to docs/DECISIONS.md.

## 1. Strings the panel needs that translations lacks

Answered: DECISIONS 72.

## 2. The sidecar listens on every interface of the device's network namespace

The sidecar shares the Android container's network namespace, so its port (7300) is reachable from apps on the device too; only the bearer token keeps them out. Recommended: when the device repository adds a way to pin the listener (D-10), bind it to the `popcan-devices` interface only, and keep the token check regardless.

## 3. Reaching sidecars on the internal network

`popcan-devices` is created `Internal`; the server joins it when it runs in a container (it finds itself by hostname when `/.dockerenv` exists). A server running directly on the host has no route into an internal bridge on every host. Recommended: support only the containerised server in production and keep `OpenNetwork` for the `it` tests.

## 4. Screen transport

The display stream polls `display.screenshot` and transcodes PNG to JPEG on the server, which costs CPU at 15 fps. The device repository is adding an `@popcan.screen` H.264 socket and JPEG screenshots with `quality`/`maxSize` (D-11). Recommended: switch the stream to H.264 over WebCodecs when the feature flag appears in hello and keep the screenshot path as the fallback.

## 5. Choosing the provider

`devices.provider` is read once when the server starts (`docker` by default, `fake` for development). Recommended: keep it that way and show "restart required" in the panel when it changes.

## 8. Support checkout parameters

The Support page opens the bundle's `siteUrl` with `amount`, `currency` and `period` (`month` or `once`). Recommended: the portal accepts exactly these three query parameters on that page and nothing else. With an ID, `link-support-pay` returns `siteUrl#t=<paytoken>` (scope `checkout` by default; `history` and `cancel` on request; the token's audience is the host of `siteUrl`), so the pay site at `siteUrl` must be the host that verifies tokens.

## 9. Agent platform

- **Type checking skills on save.** Skills are checked by describing them, not by the TypeScript compiler. Recommended: run `tsgo --noEmit` against `skills-types` in a background job after each save and show its errors as problems, without blocking the save.
- **Anthropic's terms for Claude Code in a product.** Anthropic's legal page asks products that run Claude Code to accept its Commercial Terms, to leave the binary and its sign-in methods unmodified, and not to put its name into a feature's name. The same page forbids third parties to offer claude.ai login in their applications or to intermediate its credentials. Popcan installs the published CLI on the owner's server; the panel shows the page the CLI prints and hands the owner's one-time code to it (DECISIONS 92 and 93), which may or may not count as that. Recommended: the maintainer reads the page before the feature stops being experimental and asks Anthropic if in doubt; the name appears only as the name of the CLI.
- **Two widget layouts.** Agent widgets keep their own size, tone and order (`widgets-layout`), while the Overview orders them with the home layout. Recommended: drop `widgets-layout` once the Overview page edits agent widgets through `home-layout-put`.
- **Flat widget blocks from agents.** Skills may still send the earlier flat blocks (`kind`), which the server converts; agent tools take only the kit's blocks (`type`), since their parameter schema names the block types (DECISIONS 98). Recommended: drop the flat format from skill calls once no installed skill uses it, and keep converting stored rows.
- **Migration order on existing databases.** The agent tables are migrations 00020–00026, below main's 00040+; goose's provider refuses to apply lower versions to a database that already has higher ones. Recommended: before the first real install, either renumber into one sequence or open the provider with `goose.WithAllowOutofOrder(true)`.

- **Device logs and web content scopes.** `device_logs`, `web_pages` and `web_page` need only `devices.read`, like screenshots; Android logs and form values can hold what apps leak (tokens in URLs, user names). Recommended: keep `devices.read` for now, and add a separate `devices.logs` scope if the owner hands `devices.read` to clients they trust less than the agent.

## 10. Device API client

- **The device repository's Go client.** `popcan-app/device` now ships `proto` and `proto/prototest`, which overlap `internal/deviceapi` and `deviceapitest` (MOD-10). The device repository is public, so CI fetches the module without a token or `GOPRIVATE`. Recommended: replace `internal/deviceapi` with it in one change; until then Popcan keeps its own client, checked against the real image by `make it`.

## 15. Support page figures and achievement levels

The Support design shows where the money goes (percentages), a monthly goal with supporters and days left, and a short project timeline; the Achievements design shows a named level. The bundle carries none of these, so the panel leaves the first three out and derives levels from the catalog's maximum points (DECISIONS 44). Recommended: add to `contracts/bundle` an optional `support.spending` (closed list of slugs with integer percentages summing to 100), `support.goal` (per-locale title, goal and current in minor units, supporters, end date) and per-locale `support.story` entries, and a `levels` list (points threshold and per-locale title) next to the catalog, all filled by the portal admin.

## 16. Mail extras that need another component

- **DavMail gateway.** Should Popcan run DavMail (Exchange and Microsoft 365 as plain IMAP, SMTP and CalDAV) as a managed container on the owner's Docker host, on an internal network, with its sign-in token in Stash? Recommended: yes, as separate work with its own image pinned by digest, the GPL licence recorded in NOTICE, and a provider through the existing docker.sock mount. Until then the Mail page shows no DavMail group, and its COVERAGE rows stay todo-external. Status (DECISIONS 82): the maintainer postponed DavMail for later.

## 17. Contacts access defaults

- **Default level for tokens.** `contacts.access.token` ships as `all`, so tokens that already hold a contacts scope keep reading the whole book. Recommended: keep `all`, since the scope is already the owner's explicit choice.
- **Per-token levels.** The story lists individual tokens in the access matrix. Recommended: add a contacts level per token (a column owned by the auth stream), with the per-kind level as the default.
- **Stars and groups from the phone.** Should they be accepted after an owner approval, for example through a "trust stars and groups" switch? Recommended: no for now; favourites and shared labels are set in Popcan only.

## 18. SMS money limit on a service with no price yet

While a money limit is set, a newly connected service sends nothing until Popcan has seen one real price for it, because SMS prices depend on the destination and Popcan invents none. The owner has to send one message with the money limit off; Zadarma and Vonage then learn the price at once, and Twilio, Plivo and Telnyx after the next price lookup. Recommended: keep this conservative rule, and later let the owner enter a per-service price ceiling in the Spending group to be used until a real price is known.

## 19. Stored images and codes

- **Images in backups.** Server backups hold the database and skills but not `<data>/assets`, so after a restore widget and Wallet images are missing (the sweep drops their rows). Recommended: add `assets/` as a backup part, regular files only and capped like `skills/`, with `Extract` accepting only 64-hex names below it.
- **Wide PDF417 codes.** The label kit draws at most 177 modules a side, and the PDF417 encoder picks its own column count, so boarding passes and other long PDF417 payloads are refused. Recommended: let the kit's code block take PDF417 rows up to 600 modules wide (they are drawn three times as tall as wide), and raise `barcode.MaxModules` for `pdf417` width only.
- **Reading PDF417.** gozxing, the only pure-Go reader in use, has no PDF417 decoder, so `image_codes` cannot read boarding passes. Recommended: leave it until a maintained Go PDF417 reader exists rather than porting ZXing's decoder.

## 20. Wallet writes by agents

- **Ending offers of other callers.** `wallet_offers_set` ends only the offers the same caller added, so when the owner switches a card from the built-in agent to a skill, the agent's old offers stay until they expire or the owner archives them. Recommended: keep it; a card's offers belong to whoever keeps them, and the owner sees the writer on every offer.
- **Offers in one transaction.** A failure half way through `wallet_offers_set` leaves the offers written before it. Recommended: keep it; every offer, its images and its key are checked first, so only a database error, a Stash failure or the 5000 item cap stops a call half way, and the next refresh repairs it.

## 21. More agent CLIs

- **Kimi Code.** Its guidelines limit a subscription to interactive use (DECISIONS 152). Recommended: ask Moonshot in writing whether chats the owner starts in Popcan's panel count as interactive. If they do, add it with a capability that keeps it out of tasks and repairs; until then leave it out.
- **Cursor and Grok Build.** Cursor's documentation now leads to Grok Build's CLI, which documents a device-code sign-in and a managed policy file. Recommended: do not add Cursor Agent; measure Grok Build as separate work once the move is finished and its terms are settled.
- **Copilot with a narrower sign-in.** GitHub gives the CLI's own sign-in access to the owner's repositories. The CLI also takes a fine-grained token with the one permission "Copilot Requests", but the owner would have to paste it, which DECISIONS 92 rules out for vendors' credentials. Recommended: keep the CLI's own sign-in with the note in the panel, and revisit if GitHub offers a device code with fewer scopes.
- **OpenAI's plan in scheduled tasks.** OpenAI documents a plan's sign-in for automation on trusted private machines, wants one machine or one line of jobs per sign-in and recommends API keys; its general terms forbid programmatic extraction of output. Recommended: keep tasks on Codex allowed, since it is the owner's own server, and keep the feature experimental.
- **Antigravity's hosts.** It is the one agent that may reach any public host. Recommended: record the hosts of a signed-in session through the gateway once the maintainer has an account to test with, then list them.

## 22. Words of the agreements

- **Legal wording.** The texts `microgV1` and `storeV1` were written by the developers of Popcan, not by a lawyer. Recommended: have them read before the first release that carries the services, and change them while nobody has accepted them; after that a change is a new version.

## 23. Users of the phone and users of the host

Android's processes run under the host's own uids, so a login on the host with uid and gid 1000 can reach into the phone (DECISIONS 239). Remapping the phone's users to a range of their own would close this, but Android then needs changes in the device image for its mounts, loop devices and binder, and existing data volumes would have to be handed to the new ids. Recommended: leave it, since the host has one owner, and look at it again if somebody runs Popcan on a host with other people's logins.
