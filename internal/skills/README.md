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

## HTTP

`skills-list`, `-get`, `-files`, `-history`, `-diff`, `-types`, `-review`, `-artifacts`, `-artifact-get` (`skills.read`); `-check`, `-save`, `-test` (`skills.write`); `-approve`, `-revoke`, `-revert`, `-reject`, `-delete`, `-artifact-delete` (`skills.write`, owner only). `skills-check` answers `problems` (warnings) on success; `skills-check` and `skills-save` answer 422 with the usual `detail` plus `problems`. `skills-artifact-get` serves the bytes with `application/json`, `text/plain; charset=utf-8` or `image/png`. `skills-reject` answers 409 when nothing was approved yet.
