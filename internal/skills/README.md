# skills

Skills are editable TypeScript modules that export many typed functions (PLAN §10.3), stored in a git repository and run in `scripthost`.

## Storage (`Repo`)

A go-git repository (`$POPCAN_DATA/skills`, or in memory for tests) with one folder per skill: `<slug>/index.ts`, helpers (`lib/*.ts`), tests (`*.test.ts`), fixtures (`fixtures/http.json`, `fixtures/ui.json`) and anything else the owner keeps there. Every save, delete and revert is a commit; `History` (newest first, ≤ 200), `Diff` (what one commit changed in a skill, patches ≤ 256 KiB a file) and `Files(slug, rev)` read it back. Slugs are `[a-z][a-z0-9-]`, ≤ 40, not `types`; ≤ 64 files, ≤ 512 KiB each and ≤ 2 MiB a skill; paths are relative with no dot segments. The version of a skill is the git tree hash of its folder.

## Registry

On save the module is described in `scripthost` (host calls refused, clock frozen); a module that fails to compile or describe, declares an unknown need, a function need missing from `meta.needs`, an unknown risk tag, a bad host or an unparsable schema is refused before anything is committed.

Problems: `Problems`/`CheckProblems` turn a refusal into structured problems (`id`, `file`, `line`, `column`, `severity` `error|warning`, `message`). Every `.ts`, `.js` and `.json` file is compiled on its own (`scripthost.Lint`), so compile errors and esbuild warnings come with their file, 1-based line and 1-based UTF-16 column; a describe or validation failure (unknown need, bad meta, a throw at module load, a describe-time host call, a file-set limit) is one error at `index.ts` line 1 column 1. Problems are sorted errors first, then by file, line, column and message, numbered `p1…`, at most 100, messages at most 500 bytes with control characters replaced. A successful check still lists warnings (and errors of files the entry does not import, such as a broken test file). `meta` (`name`, `app`, `version`, `description`, `hosts`, `needs`) and the functions (`why`, `params`, `returns`, `needs`, `mutates`, `risk`, `timeoutMs`) are indexed in the database; `Sync` rebuilds the index from the repository at startup. `Seed` adds the invented example skills `greenleaf` and `weather` to an empty repository.

Needs: `devices`, `devices.control`, `devices.shell`, `web`, `net`, `image`, `db`, `kv`, `artifacts`, `widgets`, `notify`, `sandbox`, `keyboard`, `camera`, `apps:<package>`; `NeedScope` maps each to the API token scope a caller must hold.

## Artifacts

Small files a skill keeps between runs so an agent can see what changed when the skill breaks (`ArtifactStore`; `SQLArtifacts` in the `skill_artifacts` table, `MemoryArtifacts` for tests). The host module `artifacts` (need `artifacts`, scope `data.write`) has `save(name, value)` (JSON), `json(name, fallback)` (the stored JSON, or `fallback` when missing or of another kind), `text(name, text)` to write and `text(name)` to read (`null` when missing), `screenshot(name, device?, display?)` and `list()`.

- Names are `[a-z0-9][a-z0-9._-]{0,63}`; the kind decides the extension (`.json`, `.txt`, `.png`), a trailing extension of the same kind is dropped, and one name holds one artifact per skill (saving again replaces it, whatever the kind). Artifacts are per skill slug; no skill reads another's.
- JSON must be valid JSON, text valid UTF-8 without NUL, PNG must decode as PNG. Each artifact is at most 1 MiB (larger is refused with `ErrTooLarge` in the script); a skill keeps at most 32 artifacts and 8 MiB. Saving past either cap evicts the least recently saved artifacts of that skill (never refuses), so the newest state of a breaking skill survives.
- `screenshot` also needs the run to hold `devices`; it uses the device and display of the run (`Hooks.Device`, `Hooks.Display`, set by `runs`) unless the script names one, and shrinks the frame until the PNG fits 1 MiB.
- Each artifact records `savedAt` from the injected clock and the `runId` that saved it (`Hooks.RunID`). The list's `description` is the first 120 characters of the compact JSON, the first line of a text, or `PNG <w>×<h>`, cleaned of control and bidi characters.
- `Test` gives every run an in-memory store; tests never touch the database. Deleting a skill deletes its artifacts.
- Content is untrusted display data (SEC-2): it is served with `nosniff`, `Content-Security-Policy: default-src 'none'; sandbox` and `no-store`, and never logged.

## Review and permissions

- A function is `approved` only while an owner approval exists for it at the skill's current tree hash; any change to the skill makes every function `pending` again, and a revert to an approved tree makes it approved again. `Approve` records the function's needs and the skill's hosts at that moment; each function reports the needs and hosts that are new since its last approval.
- `Authorize`/`Call`: the owner may run any function; every other caller (tokens, MCP clients, the built-in agent, schedules) only approved functions, and only when the caller holds every need's scope. A run is granted exactly the function's needs (intersected with the approval), and HTTP may reach only the approved hosts. `apps:<pkg>` is checked per call for `launch` and `stop`. Approving, revoking, reverting and deleting are owner-only in the API; model or token output never grants anything (SEC-12).
- Params are validated against the function's schema before a run; a skill changed between authorization and the run is refused.
- `Review` compares the current tree with the last approved tree (the tree of the most recent approval): the commits since that tree (newest first, at most 200, with `authorKind` `person` for the owner and `agent` for everything else), every changed file with its `before` and `after` text (each capped at 256 KiB on a rune boundary, `truncated` set), the pending functions, and the needs (all functions) and hosts as `added`/`removed`/`unchanged` against everything the existing approvals granted. With no approval, `before` is empty and every need and host is added. `Reject` saves the last approved tree as a new commit (so its functions are approved again); with no approval it fails with `ErrNoApproval`.

## Tests

`Test` runs every `*.test.ts` against fakes: HTTP answers from `fixtures/http.json` (`"METHOD url": {status, body}`), the fake device `pixel-1` with the UI tree from `fixtures/ui.json`, in-memory `kv` and `widgets`, every capability granted and the clock frozen at 2026-01-15 09:00 UTC. Results are stored per tree hash.

## Remote mirror (`Remote`)

A push-only mirror of the repository's branch to one git remote the owner names in the panel; nothing is ever fetched or merged from it.

- **SSH only.** `ParseRemoteURL` accepts `user@host:folder/repo.git` and `ssh://user@host[:port]/path`, ≤ 256 printable ASCII bytes. It refuses every other scheme (`https`, `http`, `git`, `file`, `ext::`), local paths, passwords in the URL, users, hosts or path segments starting with `-` (option injection), `..` segments, queries, fragments, percent-escapes, IPv6 zones, scp paths without a folder or starting with digits (go-git would read them as a port; use `ssh://`), and anything go-git does not parse back as the same SSH endpoint. HTTPS is refused because it would need a stored token; a deploy key is narrower. Private and loopback addresses are allowed: the remote is owner-configured and a LAN git server is a normal choice.
- **Branch.** The remote branch defaults to `main`; names are ≤ 100 bytes of `[A-Za-z0-9._/-]` with git's ref rules (no `..`, `//`, `/.`, `@{`, leading `-`, `/` or `.`, trailing `/`, `.` or `.lock`, not `HEAD`).
- **Deploy key.** The first configuration generates an ed25519 pair. The private key is sealed through `secrets.Store` (`Private`, kind `key`) and only handed to the transport at push time; no response, error or log carries it. The public key is returned as an OpenSSH `authorized_keys` line for the owner to add as a deploy key with write access. Rotating replaces the sealed value in place; changing the URL or branch keeps the key; deleting the remote deletes the key.
- **Host key: trust on first use.** The SHA-256 fingerprint of the host key seen during the first successful push is recorded; afterwards any other key is refused (`hostKeyChanged`) until the owner resets it. Changing the URL forgets it. `CheckHostKey` is the pure rule.
- **Push.** Pushes the local branch to `refs/heads/<branch>` and never forces: a remote branch with commits this server lacks fails with `rejected` and nothing changes on either side. A push holds the repository (saves wait) for at most 30 s and follows the caller's context. Pushes are serialized. The pushed commit, the time and the host key are recorded only after the push succeeded; a failure records only its kind: `rejected`, `hostKeyChanged`, `auth`, `notFound`, `timeout`, `unreachable` or `failed`.
- **State.** `ahead` counts commits reachable from the branch head without passing the last pushed commit, capped at 999. A commit is `pushed` when it is the last pushed commit or one of its ancestors. Changing the URL or branch forgets the last pushed commit.
- **Transport.** `Transport` turns the target, the private key and the host-key rule into a go-git endpoint and auth method; `popcan server` uses `SSHTransport` (go-git over `golang.org/x/crypto/ssh`, 30 s dial timeout, no agent, no `known_hosts`). Only `Hostname` and `Port` from the server user's `~/.ssh/config` can apply, as go-git reads them; the image has none. Tests push to a local bare repository through go-git's in-process file server.

## HTTP

`skills-list`, `-get`, `-files`, `-history`, `-diff`, `-types`, `-review`, `-artifacts`, `-artifact-get` (`skills.read`); `-check`, `-save`, `-test` (`skills.write`); `-approve`, `-revoke`, `-revert`, `-reject`, `-delete`, `-artifact-delete` (`skills.write`, owner only). `skills-check` answers `problems` (warnings) on success; `skills-check` and `skills-save` answer 422 with the usual `detail` plus `problems`. `skills-artifact-get` serves the bytes with `application/json`, `text/plain; charset=utf-8` or `image/png`. `skills-reject` answers 409 when nothing was approved yet. `skills-history` marks each commit `pushed`.

Mirror: `skills-status` (`skills.read`: configured, branch, ahead, last push time and error kind; no URL or key); `skills-remote` (`skills.read`, owner only), `skills-remote-put`, `-delete`, `-rotate-key`, `-reset-host-key` and `skills-push` (`skills.write`, owner only). Push failures answer 409 (`rejected`, `hostKeyChanged`, nothing configured or nothing to push), 502 (`auth`, `notFound`, `unreachable`, `failed`) or 504 (`timeout`); 503 when the Stash is unavailable.
