# skills

Skills are editable TypeScript modules that export many typed functions (PLAN §10.3), stored in a git repository and run in `scripthost`.

## Storage (`Repo`)

A go-git repository (`$POPCAN_DATA/skills`, or in memory for tests) with one folder per skill: `<slug>/index.ts`, helpers (`lib/*.ts`), tests (`*.test.ts`), fixtures (`fixtures/http.json`, `fixtures/ui.json`) and anything else the owner keeps there. Every save, delete and revert is a commit; `History` (newest first, ≤ 200), `Diff` (what one commit changed in a skill, patches ≤ 256 KiB a file) and `Files(slug, rev)` read it back. Slugs are `[a-z][a-z0-9-]`, ≤ 40, not `types`; ≤ 64 files, ≤ 512 KiB each and ≤ 2 MiB a skill; paths are relative with no dot segments. The version of a skill is the git tree hash of its folder.

## Registry

On save the module is described in `scripthost` (host calls refused, clock frozen); a module that fails to compile or describe, declares an unknown need, a function need missing from `meta.needs`, an unknown risk tag, a bad host or an unparsable schema is refused before anything is committed. `meta` (`name`, `app`, `version`, `description`, `hosts`, `needs`) and the functions (`why`, `params`, `returns`, `needs`, `mutates`, `risk`, `timeoutMs`) are indexed in the database; `Sync` rebuilds the index from the repository at startup. `Seed` adds the invented example skills `greenleaf` and `weather` to an empty repository.

Needs: `devices`, `devices.control`, `devices.shell`, `web`, `net`, `image`, `db`, `kv`, `widgets`, `notify`, `sandbox`, `keyboard`, `camera`, `apps:<package>`; `NeedScope` maps each to the API token scope a caller must hold.

## Review and permissions

- A function is `approved` only while an owner approval exists for it at the skill's current tree hash; any change to the skill makes every function `pending` again, and a revert to an approved tree makes it approved again. `Approve` records the function's needs and the skill's hosts at that moment; each function reports the needs and hosts that are new since its last approval.
- `Authorize`/`Call`: the owner may run any function; every other caller (tokens, MCP clients, the built-in agent, schedules) only approved functions, and only when the caller holds every need's scope. A run is granted exactly the function's needs (intersected with the approval), and HTTP may reach only the approved hosts. `apps:<pkg>` is checked per call for `launch` and `stop`. Approving, revoking, reverting and deleting are owner-only in the API; model or token output never grants anything (SEC-12).
- Params are validated against the function's schema before a run; a skill changed between authorization and the run is refused.

## Tests

`Test` runs every `*.test.ts` against fakes: HTTP answers from `fixtures/http.json` (`"METHOD url": {status, body}`), the fake device `pixel-1` with the UI tree from `fixtures/ui.json`, in-memory `kv` and `widgets`, every capability granted and the clock frozen at 2026-01-15 09:00 UTC. Results are stored per tree hash.

## HTTP

`skills-list`, `-get`, `-files`, `-history`, `-diff`, `-types` (`skills.read`); `-check`, `-save`, `-test` (`skills.write`); `-approve`, `-revoke`, `-revert`, `-delete` (`skills.write`, owner only).
