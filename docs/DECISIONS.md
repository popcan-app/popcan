# Decisions

Numbered and dated; a later decision supersedes an earlier one by number, never by silent edit (docs/RULES.md WORK-6).

## 1. A fresh repository, PLAN.md with its overrides (2026-12-05)

Popcan is written fresh in `popcan-app/popcan` (public since 2026-12-05, decision 38). The workspace `PLAN.md` "Overrides 2026-12-05" beat the rest of that plan; this repository's `docs/PLAN.md` is the living plan for it. Nothing is migrated from earlier projects.

## 2. The device is reached through a sidecar in its network namespace, never adb (2026-12-05)

The system app serves its protocol on abstract unix sockets (`@popcan.device`, `@popcan.packages`, …), which are scoped to the network namespace and admit uid 0. A sidecar container started with `NetworkMode: container:<android>` runs `popcan sidecar` as root (all capabilities dropped) and connects to them directly; the server talks to the sidecar over the internal Docker network with a per-device bearer token. No adb, no Frida, no scrcpy. Screen frames come from `display.screenshot` until the device image offers a stream (requested from the device session).

## 3. Popcan owns its device protocol client for now (2026-12-05)

The device repository has no importable Go package yet, and private Go modules between repositories need a decision of their own (RULES REL-3). `internal/deviceapi` implements the client against `device/docs/PROTOCOL.md`. When the device repository publishes a `proto` package, Popcan switches to it and deletes its own (MOD-10).

## 4. Web panel in `web/`, vendored siblings in `web/vendor/` (2026-12-05)

The panel is the Bun workspace member `web/` (not `apps/web`, as the task asked for `web/`). label and translations are vendored under `web/vendor/` so a root `vendor/` directory never switches Go into vendor mode. CI therefore needs no checkout of label or translations, only formula.

## 5. Own OpenAPI → TypeScript generator (2026-12-05)

`openapi-typescript` needs the TypeScript compiler API, which TypeScript 7 (the native compiler pinned here) does not ship. `internal/apigen` turns huma's OpenAPI 3.1 document into `web/src/api/api.gen.ts`: types plus one function per operation. No `openapi-fetch` either; `web/src/api/request.ts` is the only fetch wrapper.

## 6. Coverage manifest generated from the label Pages stories (2026-12-05)

`scripts/label.sh` also writes `web/vendor/label/pages.json`: every `Pages/*` story and every interactive control (a JSX element with an `on…` handler, named by its tag, handler and visible label). `docs/COVERAGE.md` has one row per entry; the bun test fails on a missing row. The control list is heuristic but deterministic.

## 7. The setup link goes to stdout, not the log (2026-12-05)

The first start without an owner prints a one-time setup link (24 h) to stdout. Logs never carry tokens (SEC-3). `popcan setup-link` and `popcan recover-link` print new links from the server's console; a recovery link also ends every session.

## 8. JSX in props allowed in the panel (2026-12-05)

`react-perf/jsx-no-jsx-as-prop` is off for `web/src/**/*.tsx` only (an `overrides` entry). The kit's API takes icons and slots as JSX props everywhere; memoizing each one by hand in an app adds noise the React Compiler era does not need.

## 9. Traffic core is pure; the sidecar owns the sockets (2026-12-05)

`internal/traffic` holds the per-device CA (ECDSA P-256, ten years, leaves for 90 days from a bounded LRU), the ClientHello reader, decrypt policies and the flow ring, with no I/O. The transparent listener runs inside each device's sidecar (it shares the Android network namespace and reads `SO_ORIGINAL_DST`) and asks the server for a decision per connection. Decryption needs both a policy (`always`, or `task` with an open window tied to a slot lease, at most 30 minutes) and the owner's consent for that app. Pinning is inferred only from client TLS alerts (two within ten minutes), never from resets; a pinned host passes through. Flow headers that carry credentials are redacted before they are stored, bodies are capped at 256 KiB, and the ring keeps 2000 flows in memory only.

## 10. Server joins over direct TLS 1.3 until the relay lands (2026-12-05)

`contracts/join` assumes a transport that authenticates both Ed25519 endpoint keys. Until the relay exists, `internal/peers` uses a plain TLS 1.3 connection: each server presents a self-signed certificate for its endpoint key (kept in the database), the main server requires a client certificate, and the joiner pins the token's main key. The listener (`link.joinListen`, default `:7443`) is open only while a sync token or a pending join is live. Address hints come from `link.joinAddress`; the joiner may also type an address. The maintainer chose iroh for the relay (hole punching, hosted iroh-relay with tickets from an edge), so the same frames later move to an iroh connection on ALPN `popcan/join/1`; the TLS path stays for servers on one network.

## 11. coder/websocket for WebSockets (2026-12-05)

The sidecar tunnels (`/v1/proto`) and the panel's screen stream need WebSockets, which the standard library lacks. `github.com/coder/websocket` (ISC, no dependencies, maintained, context-aware, `NetConn` for byte tunnels) is used instead of writing a frame parser for untrusted input ourselves or `gorilla/websocket`, which needs more glue for contexts and read limits.

## 12. Sidecar token in a per-device volume, devices on an internal network (2026-12-05)

Each device gets a random token at creation (`pcs_` prefix, stored in the `devices` table). The Docker provider writes it into the volume `popcan-<id>-run` through the archive API and mounts it read-only at `/run/popcan` in the sidecar, so it never appears in `docker inspect`, environment variables or labels, and a recreated sidecar finds it again. Sidecars sit on the network `popcan-devices`, which the server joins.

## 13. Snapshots copy volumes through a helper container (2026-12-05)

A snapshot is a copy of the stopped device's data volume into `popcan-<id>-snap-<s>`, made by a short-lived `popcan sidecar copy` container (owners, modes, times, hard links, xattrs kept). The Engine API has no volume copy, and a helper keeps the server free of root and of host paths.

## 14. The fleet keeps a dedicated events connection and a request pool per device (2026-12-05)

Replies on one device connection come in request order, so a slow call would block every later one; the fleet therefore opens up to 8 request connections per device (4 kept idle) and a separate connection only for events, which reconnects with backoff. Event subscribers get bounded buffers and lose events when full instead of slowing the device reader.

## 15. The display stream polls screenshots until the H.264 socket lands (2026-12-05)

`GET /api/v1/devices/{id}/displays/{n}/stream` sends JPEG frames from `display.screenshot` at up to 15 fps and takes input on the same socket. A display the device cannot capture ends the stream with `unsupported`; the panel then offers to create a Popcan display, which the device captures itself. Schemas of the device protocol are prefixed `Device` in the OpenAPI document (`api.Server.PrefixSchemas`) so their names cannot clash with other areas.

## 16. Product surfaces use the vendored kit as it is (2026-12-05)

The surfaces are built on `web/vendor/label` at `3608812`. Where a story uses a component that commit does not export (`LevelCard`, `NeedsYouItem`, `MoreMenu`, `SectionHeading`, `GoalMeter` data, the Wallet face variants), the page composes the closest exported parts (`LevelRing`, plain list buttons, `DropdownMenu`, headings) instead of growing its own copy of the component (RULES MOD-10). Re-vendoring label replaces the substitutes.

## 17. Stash: XChaCha20-Poly1305 under a key file created on first use (2026-12-05)

Stash values are sealed with XChaCha20-Poly1305 (random 24-byte nonce, the entry id as associated data, a version byte) under a random 32-byte key in `$POPCAN_DATA/stash.key` (mode 0600). The key is created lazily on the first seal, so `popcan openapi` and tests write nothing to disk. The key is in backups (so a restore can open the Stash) and never in an export. Losing the key loses the values; that is the documented trade-off of not deriving it from the owner's password, which can be reset by a recovery link.

## 18. A recent sign-in gates secrets, set by `stash.revealMinutes` (2026-12-05)

Revealing a Stash value, downloading or restoring a backup, exporting and resetting need an owner session (never an API token) whose sign-in is newer than `stash.revealMinutes` (default 5). Otherwise the API answers `428 Precondition Required` and the panel asks for the password or a passkey again (`web/src/shell/reauth.tsx`). Sessions carry their sign-in time; a bearer session token is handled like the cookie.

## 19. What an export holds (2026-12-05)

Settings → Export writes a gzip tar with `popcan.db` and `manifest.json`. The database is a `VACUUM INTO` copy scrubbed of sessions, setup links, API tokens, passkeys, the password hash and every secret setting, then vacuumed again. Stash values stay sealed and the Stash key is left out, so an export is safe to hand over; moving secrets is what backups are for. Device data is not exported.

## 20. Inbox approvals are bound to a nonce and decided once (2026-12-05)

Every approval or question carries a random nonce shown to the panel. Deciding checks status, nonce and expiry in one conditional `UPDATE` (RULES SEC-6) and runs the asker's callback only after the commit; a replayed or stale decision changes nothing. Only owner sessions decide; API tokens and agents can ask but never answer (SEC-12).

## 21. popcan.app link reads the `contracts/bundle` documents, with no pinned root yet (2026-12-05)

`internal/link` uses `github.com/popcan-app/contracts/bundle` as it is: the signed bundle (news, catalog, support amounts, banner) and the per-ID state (unlocks, progress, rarity, support status), opened with `OpenBundle`/`OpenState` against a pinned root key, with rollback refused. The packages fit, so no local interface was needed for the documents; fetching sits behind `link.Fetcher` (`link/portal` over HTTPS). No production root key exists yet, so `Options.Root` is empty and the link fetches nothing (`ErrUnpinned`) until one is compiled in (docs/QUESTIONS.md). Achievement points (bronze 10, silver 25, gold 50, platinum 100) are a display rule of this server; the contract has none. The support button opens the bundle's `siteUrl` with `amount`, `currency` and `period` query parameters; payment never happens inside Popcan.

## 22. Overview widgets come from sources with a closed vocabulary (2026-12-05)

`internal/home` collects widgets from registered `WidgetSource`s and cleans each one: closed lists for icon, accent, size, tone, body kind, list status and link; capped text without control or bidi characters; finite numbers. Built-in sources (Inbox, Backups, Wallet, popcan.app news) carry translation keys; only sources registered with `AddBuiltin` may. Agent-made widgets will plug in as another source and go through the same cleaning. The owner's layout (order, size, tone, hidden) is one table replaced as a whole. The story's camera, gallery and shortcut widgets need the skills platform and are not built.

## 23. Contacts and calendars: Popcan is the store, devices sync through an interface (2026-12-05)

The address book and calendars live in Popcan's database; vCard 3/4 and iCalendar import are parsed in `internal/vcard`, `internal/ical` and `internal/contentline` with caps and fuzz targets, and recurring events expand with a bounded RRULE subset. Devices are a sync source (`contacts.Sync`, `calendar.Sync`), wired by the coordinator; until then the pages say device sync is not available. Mail and Numbers need an external integration and show that, nothing more.

## 24. One network per device until Android brings up a second interface (2026-12-05, superseded by 34)

The first end-to-end run showed Android inside `device:16` configures only `eth0`; a second interface on the internal `popcan-devices` network never comes up, so the sidecar was unreachable there. Devices now attach only to `popcan-devices`, a plain bridge with a route out. The sidecar still requires its per-device bearer token, so a neighbour device on the same bridge reaches the port but not the API. The device image's D-10 firewall rejects app uids on loopback, the container's local subnets and a configurable port list (the sidecar's 7300 goes there), so apps on the device cannot reach the sidecar or the server either. A second internal interface for the sidecar is on the device repo's list.

## 25. Scripts run in goja, transpiled by esbuild's Go API (2026-12-05)

Skills and their tests are TypeScript run inside the server. `github.com/dop251/goja` (pure Go, ES2017+ with async functions, interruptible, no cgo) runs them; `github.com/evanw/esbuild` (`pkg/api.Transform`, pure Go, no binary download) strips types file by file to CommonJS. A fresh runtime per call keeps runs isolated. goja has no heap limit, so `scripthost.HeapGuard` interrupts every running script when the process heap passes a cap; values crossing the host boundary are JSON with byte caps. Type checking on save (`tsgo`) is not done yet: TypeScript 7 ships no in-process API, and running a binary per save is left for later (QUESTIONS).

## 26. Agent tools sit on consumer-side contracts; the sandbox is a container behind an interface (2026-12-05)

The agent platform is built while the device fleet is built elsewhere, so `internal/agenttools` holds the contracts it consumes: `Devices`, `WebContent` and `Sandbox`, with nil-safe fallbacks that answer `ErrUnavailable` and a conformance suite in `agenttoolstest`. The coordinator wires the fleet, the web content API and the sandbox backend to them.

The device terminal is a closed catalog (`agenttools/terminal`): typed parameters, positional arguments, the device API maps each command id to its own operation; no shell string ever reaches a device (SEC-13). The sandbox is a separate container (PLAN §10.4.4): non-root uid, read-only rootfs with a tmpfs workspace (≤ 512 MiB), `CapDrop ALL`, no `docker.sock`, not on `popcan-devices`, egress only through the server's fetch policy, image from the `sandbox.image` setting, off unless `sandbox.enabled`. Its commands are free-form but reach neither devices nor hosts, which is how SEC-13 holds. `agenttools/sandbox.Runner` enforces the request limits; the Docker backend that creates the container is left for the devices provider work, which owns the Docker client (one Docker client, MOD-10).

HTTP requests go through `agenttools/fetch`, whose dialer checks the address it actually connects to (DNS rebinding cannot reach private ranges) and re-checks every redirect. `golang.org/x/image` adds WebP decoding and good resampling for the image tools; it is the Go project's own module.

## 27. Skills declare their functions at runtime with `fn()` and `s.*` schemas (2026-12-05)

A skill's registry comes from a describe pass (PLAN §8.8.1): goja evaluates the module with every host call refused and the clock frozen, and collects the exports wrapped in `fn(spec, impl)`, whose `params` and `returns` are built with `s.*` helpers that produce plain JSON Schema. That gives MCP its input schemas, runtime validation of params (`scripthost.Validate`) and an exact list of needs without parsing TypeScript; a scan of TypeScript declarations was rejected because it cannot see runtime values and would need the TypeScript compiler, which TypeScript 7 does not ship as a library.

## 28. One branch; an approval is bound to the skill's tree hash (2026-12-05)

Skills live in a go-git repository (`github.com/go-git/go-git/v5`, pure Go; it brings go-billy and SSH helpers it needs for remotes, which are not used yet). Instead of draft branches, every save goes to the single branch and every function of a changed skill becomes pending: agents and tokens can save, but only the owner approves, and unapproved versions never run for anyone but the owner. Binding approval to the whole skill tree rather than one function's text is the precise choice: a helper change can change any function. Draft branches, a remote mirror and cross-skill imports are left for later (QUESTIONS).

## 29. One toolbox serves MCP and the built-in agent; MCP is stateless with bearer auth (2026-12-05)

`internal/toolbox` holds every agent tool once: a name, a JSON Schema checked by `scripthost.Validate` before the call, the scope it needs and whether it changes anything. `internal/mcp` and `internal/agent` both list it filtered by the caller's scopes, so a token, the agent and the owner see exactly the tools their scopes allow and a tool outside them cannot be called even by name. MCP uses the official SDK (`github.com/modelcontextprotocol/go-sdk`, MIT/Apache-2.0; it brings `google/jsonschema-go`, `segmentio/encoding`, `yosida95/uritemplate`, `x/oauth2` and `x/time`, all MIT or BSD) in stateless streamable HTTP mode: each POST is authenticated with its own bearer token (`pc_…` with scope `mcp.use`, or the owner's session as a bearer), so a session id can never carry one client's rights to another. Cookies are never read at `/mcp`, which is why the SDK's localhost DNS-rebinding guard is turned off: it would reject the panel behind a local reverse proxy and protects nothing a browser could exploit without the token. The built-in agent never gets more than the scopes the owner turned on for it (decision 30).

## 30. The built-in agent talks to Anthropic over net/http and holds only owner-chosen scopes (2026-12-05)

The agent's Anthropic client is about 250 lines over `net/http` instead of the official Go SDK: the server needs one endpoint, must control retries, size caps and error text (no provider body or key may reach a log or an error), and the tool loop works on a provider-neutral block type so other providers can follow. Requests use API version `2026-10-21`, automatic prompt caching and, where the model supports it, server-side refusal fallbacks; no sampling parameters, since that version rejects them. Unknown response blocks (thinking, fallback markers) are stored and replayed byte for byte, and tool results keep their images in the stored history, because the provider rejects or drops reasoning when earlier turns are edited; chats are capped in size instead. The agent's tools are the toolbox filtered by scopes the owner turns on in settings (`agent.deviceControl`, `agent.httpFetch`, and the sandbox switch); the base set is read-only devices, approved skills, widgets, memory and Inbox notes. Consent to an external model is the owner-only setting `agent.consent`, checked before every message and task run (SEC-12).

## 31. Agent pages follow the vendored kit and show tokens rather than money (2026-12-05)

The Skills, Tasks, Agent, Agent data and Usage pages are built on the label commit vendored in `web/vendor/label`, which is older than some of the stories (no `Callout`, `CodeEditor`, `SkillReview` or schedule events yet); where a story uses a newer component the page uses the vendored one (`CodeView` for the editor, a trigger select beside `ScheduleEditor`) and catches up when label is re-vendored. Usage reports tokens, requests, cache reads and seconds, not dollars: Popcan keeps no price table, and a guessed cost would be shown as a decision the owner relies on. The Agent page's MCP section lists, creates and revokes tokens that carry `mcp.use` (always added) through the auth area's `tokens-*` operations; Settings › Tokens lists the agent scopes too. Pending strings live in `web/src/i18n/pending/{agentp,agentdata,skillsp,tasks,usage}.json`; the `agentp` and `skillsp` namespaces avoid clashing with the vendored `agent.*` and `skills.*` keys of the same names.

## 32. Kit labels come from the `ui` namespace through a generated module (2026-12-05)

Translations are vendored as its typed `gen/ts` target (`scripts/translations.sh` is its reference `vendor.sh`). `scripts/kit-labels.ts` (run by `make gen`, checked fresh by `make check`) reads every `<component>Labels` const of the vendored kit and writes `web/src/i18n/kit.gen.ts`: `kit.<component>` rebuilds each label set from `ui.<component>.*` (function labels map their parameters to the message's arguments; selects with `none` get `"none"` for a missing value; shared value maps are reused), and `kitProps.<component>` holds the props through which that component takes them (`labels`, `text`, or single label props), found from the kit source and checked by `satisfies Partial<ComponentProps<…>>`. A kit label without a `ui` message yet keeps the kit's own default (referenced, not copied) and `make gen` lists it. Pages spread `{...kitProps.<component>}` first on every kit element, so their own props still win. `kit.test.ts` renders every English label through translations and compares it with the kit default; three kit defaults lower-case an argument, which messages never do (case changes do not translate), so pages pass those arguments already cased for mid-sentence use and the test compares with lower-cased input. The generator is the one place that knows the mapping rules, instead of each page writing them by hand.

## 33. The server pins each device's system app uid and registers the sidecar port with app isolation (2026-12-05)

Abstract socket names have no owner, so an app could bind `@popcan.device` while the system app restarts. The sidecar reads the serving uid with SO_PEERCRED and refuses a socket whose uid differs from the `peer` the server sends; the server pins that uid in `devices.peer_uid` on the first connection where `hello.uid` matches what the sidecar saw (a fresh device has no user apps), and never replaces it. The pin lives in the server rather than the sidecar so the sidecar stays stateless. The server also registers the sidecar's port with `net.isolation.set` on every connection, after the device answers; the device keeps that list across boots, so only the first boot has a short window before it is set, and the sidecar's bearer token still guards the port.

## 34. Devices get an internal management network and a separate uplink (2026-12-05)

Device image ad357a8 (`managementNetworks`) brings up every container network: the one holding the default route is the uplink, NATed for Android's Wi-Fi, and every other carries the sidecar's port, guarded from app uids. The provider now creates `popcan-devices` as an internal bridge for the server-to-sidecar link and `popcan-uplink` as the routable one, connected before the first start, so devices no longer share a routable bridge with the server's API traffic and apps cannot reach the server through it. Existing installs keep a plain `popcan-devices` (Docker cannot change a network to internal in place) and still work; older devices join the uplink on their next start. The fake engine refuses to start an Android container with no routable network, the regression that decision 24 recorded.

## 35. The panel shows the device's H.264 stream, cut into access units on the server (2026-12-05)

The Devices page decodes the device's own H.264 (`@popcan.screen`) in the browser with WebCodecs instead of polling PNG screenshots and transcoding them to JPEG: one encoder per stream on the device, no decoding or re-encoding on the server, and frames only when the screen changes. The server does not pass the raw byte stream through: `internal/deviceapi` (the SEC-2 boundary) cuts it into access units, because `EncodedVideoChunk` needs whole frames with a key flag and the server must know keyframes to drop frames safely. Annex B has no lengths, so the end of a unit is known only when the next begins; a still screen would then hold the last frame back until the next change, so the reader flushes the pending unit after 15 ms without bytes. A NAL split across a longer pause is cut short and the bytes that follow are dropped as a gap, after which the server waits for a keyframe and asks for one: a stall costs a brief glitch, never a frozen screen. Slow clients are handled the same way, by dropping to the next keyframe once 16 units or 8 MiB are queued, not by buffering. Keyframes leave the server with the last SPS and PPS prepended, so the panel can restart a decoder at any keyframe after an error. Frames go out as binary WebSocket messages with a 9-byte header (flags, microsecond timestamp) and the Annex B payload; the codec string `avc1.PPCCLL` comes from the SPS and the decoder is configured without a description. The screenshot stream stays for devices without the `screen` feature, browsers without `VideoDecoder`, and as the panel's fallback after the server answers `unsupported` or decoding fails three times.

## 36. Shared storage has its own scopes, server-side transfers and attachment-only downloads (2026-12-05)

The Files page reaches each device's `/sdcard` through `files.*` and `@popcan.files` (`internal/deviceapi`, `internal/api/filesapi`). Paths are checked on the server too (`deviceapi.CleanPath`: no `..`, empty or dot segments, control or bidirectional characters, `Android/data` and `Android/obb` in any case), so a refused path never reaches a device even if a device build gets its own check wrong; listings drop names that would fail the same check and count them, because a device can hold any name an app wrote. Reading and writing files are guarded by `files.read` and `files.write`, not the device scopes: the agent's base scopes include `devices.read`, and the owner's photos and downloads should need an explicit grant. Downloads are always `application/octet-stream` attachments with `nosniff` and a sandbox CSP, and previews fetch the first bytes and render them as text or as a typed blob image (never SVG), so nothing on a device is rendered as a page in the panel's origin. The protocol has no copy, so copy and cross-device move run in the server, streaming between two side sockets with caps (2000 items, 16 levels, 8 GiB, 100 paths a request, 4 transfers at once) and per-item results; a move on one device stays a device-side rename. Uploads stream with `Content-Length` required and a 2 GiB cap rather than buffering, and the device's SHA-256 must match what was sent. The copy/move dialog offers device roots and their top-level folders, the depth the kit's `StorageTree` shows; deeper destinations wait for a tree that loads children. Storage used and free is not shown: the protocol has no call for it yet.

## 37. Agents read device pages as structured content through the device API, never by running scripts (2026-12-05)

The maintainer's rule is structured APIs instead of custom JavaScript in pages. The device's `web.*` methods already render one `DOMSnapshot.captureSnapshot` into Markdown, text, cleaned HTML, links, images and forms without injecting anything, so `internal/webcontent` implements `agenttools.WebContent` on top of them through `fleet.Manager.Do` and `popcan server` wires it, and the device logs (`logs.read`) behind a new `agenttools.Logs`, instead of the unwired stubs. `web.eval`, `web.eval.enable`, `web.dom` and the raw `web.html` are never called: nothing in the server can turn evaluation on, and the client has no method for it. Typed methods and their decoders (with caps and fuzz targets) live in `internal/deviceapi`; page text is cleaned in `internal/webcontent` with `textcap` and treated as untrusted display text: it never reaches a scope check or approval (SEC-12).

Scopes follow the device tools: `web_pages`, `web_page` and `device_logs` need `devices.read` (as screenshots and the UI tree do), `web_navigate` needs `devices.control` and counts as a mutating call. Navigation accepts only `http`/`https` URLs with a host and without user info, or `about:blank`, in printable ASCII up to 2048 characters (`agenttools.ValidNavigateURL`), checked in the tool and again in `webcontent` before the device is reached; the device enforces its own scheme list as well. Without a page id the visible page of the display is used, because agents work per display. Text formats come back as a JSON header line followed by the content rather than as one JSON string, so Markdown is not escaped and fits the toolbox's 96 KiB text cap (64 KiB of content at most per call). Device log following over `@popcan.logs` is not exposed to agents: a tool call is bounded, and `logs.read` with `since` covers polling.

## 38. Public under Apache-2.0 (2026-12-05)

The maintainer made every popcan-app repository except portal public (formula DECISIONS.md 28). Popcan carries the official Apache-2.0 `LICENSE`; its own and the vendored `package.json` files say `"license": "Apache-2.0"` and stay `"private": true`, since nothing is published (RULES LIC-3). `NOTICE` credits shadcn/ui (MIT), whose generated primitives the vendored kit components started from, and names the bundled fonts' licence. The vendored label copy is re-vendored at label's licensed commit, so its manifests come from upstream unchanged.

## 39. Credentials typed into the panel live in Stash, behind a small secrets contract (2026-12-05)

Mailbox passwords, SMTP passwords, webhook signing keys and telephony API secrets are entered in the panel and must survive restarts without a new environment variable. Rather than a second sealed store, `internal/secrets` is a contract (`Put`, `Value`, `Delete`) whose `stash` implementation keeps each credential as an ordinary Stash item, sealed by `stash.key` like the owner's own passwords, and names the reader in Stash's history. The owner sees and can audit these items in Stash; the features keep only the item id in SQLite. Failed creates delete the item they made, and removing a mailbox or a numbers service removes its items. Values never come back through the API: responses carry `hasPassword`, `hasSecret` or `hasKey` instead.

## 40. Mail arrives by IMAP pull or a signed webhook and leaves by SMTP submission (2026-12-05)

Most mailboxes speak IMAP, and a home server usually cannot receive SMTP on port 25, so `internal/mail` pulls over IMAP (`internal/mailbox/imap`, go-imap v2) every five minutes, incrementally by UID with UIDVALIDITY checked, and caps what one pass takes. IMAP IDLE is not used yet: one long-lived connection per mailbox is more state than a five-minute poll is worth now. For addresses that have no IMAP (forwarding services, catch-all domains, a Cloudflare email worker) a mailbox can instead receive through a per-mailbox webhook at `/api/v1/hooks/mail/<random 43-char id>`: a raw RFC 5322 body, or Mailgun (HMAC-SHA256 over timestamp and token, fifteen-minute window), SendGrid Inbound Parse or Postmark JSON. The random path is the authentication where the provider signs nothing, so it is never logged and is shown only in the panel. Replies go through SMTP submission (`internal/mailbox/smtp`, implicit TLS, STARTTLS, or none for loopback tests) with `In-Reply-To` and `References` built from the stored message, so threads stay intact in other clients; recipients are checked as plain addresses so no header can be injected, and the sent copy is stored in the Sent folder. MIME parsing, charset decoding, HTML-to-text and phishing hints live in `internal/mailparse`, the SEC-2 boundary for mail, with size caps; HTML is never rendered in the panel, only its text. Sending is an owner action: tokens get `mail.read`/`mail.write` for reading and filing, never send or account changes.

## 41. Numbers use provider HTTP APIs directly: Zadarma, Twilio and Telnyx, with voice left for later (2026-12-05)

No Go library covers several SMS providers well, and each provider's API for what Popcan needs (list numbers, send an SMS, verify an inbound webhook, list recent messages) is a few hundred lines, so `internal/telephony` is a contract with one implementation per provider over plain `net/http` and no SDKs (MOD-6). Zadarma signs its webhooks with HMAC-SHA1 of the `result` field under the API secret and checks the URL with `zd_echo`; it has no inbound-SMS history API, so it is webhook only. Twilio signs over the full public URL plus sorted form fields, so the server rebuilds that URL from the `server.origin` setting and refuses the request when it does not match; Twilio is also polled every two minutes through `Messages.json`, so SMS arrive even when the webhook cannot reach the server, and messages from both paths are deduplicated by the provider's id. Telnyx signs webhooks with Ed25519 over timestamp and body, so the owner pastes the account's public key. Every webhook path carries a random per-account id, signatures are checked before anything is stored (SEC-6), and senders the owner blocked are dropped. The contract already names calls (`Call`, call events and a `Calls` list on the service) so voice can be added per provider without changing the panel or the store; no provider places or answers calls yet. Webhooks need the server to be reachable from the internet, which is what the optional popcan.app relay is for; the panel shows each webhook address and says so.

## 42. Usage estimates cost from a built-in price table the owner can override, and owners may add SQLite files to Agent data (2026-12-05)

Answers the open question on prices. Cost is computed when tokens are recorded, from Anthropic's list prices built into `internal/usage` and overridden line by line by the `usage.prices` setting, so a price change never rewrites history and cache writes are priced at the lifetime the request actually used (`agent.cacheTtl`, five minutes or an hour, defaulting to an hour as the design shows). Costs are labelled as estimates; the monthly dollar budget only warns, while the daily token budget keeps pausing the built-in agent. Provider limit windows (the five-hour and weekly subscription windows in the design) are not shown: the agent signs in with an API key, which has no such windows. Agent data accepts SQLite files the owner uploads into a separate `upload:owner` owner; uploads are untrusted, so `internal/agentdata` checks the header, runs `quick_check` on a read-only immutable copy and refuses triggers and virtual tables, which would otherwise run or load code when agents later write to the file.

## 43. popcan.app link: hosting switch, assets cache, identity actions and backoff (2026-12-05)

Hosting offers get their own switch `link.hosting` (default on, under the master `link.enabled`) because they are commercial content some owners want gone while keeping news; support keeps following the master switch. The bundle is fetched when any of news, achievements or hosting is on, with `?since=<held version>` (304 keeps the stored copy). Images the bundle references (news images, achievement and variant previews, provider logos; never full can or lettering textures) are downloaded on first request from their signed `https` URL, checked for size and SHA-256, sniffed as PNG, JPEG, WebP or GIF (SVG refused), and kept in `POPCAN_DATA/link-assets`: 64 MiB, 2048 files, 4 MiB per file, least recently used evicted, and every file the new bundle no longer references dropped on refresh. Outbound hosting links are built from the portal origin and `bundle.PathRedirect`, never from the provider's `referralUrl`. Price sort compares the cheapest plan's minor units without currency conversion (one region's providers share a currency). Export requests use a fresh HPKE recipient derived from 32 random bytes kept in `link_exports` (at most 4, deleted after 24 h); the seed sits unencrypted in the database for that day because it opens only that one export. Any 429/503 (`retryAfter` or `Retry-After`, at least a minute, at most 7 days) closes every outbound call until it passes; the schedule waits `every` after success, 5 min doubling up to `every` after failures, and at least `retryAfter` (at most a day) when told to wait. Pay links, merge, delete and the export need a recent owner sign-in (the Stash reveal window), like other sensitive operations.
