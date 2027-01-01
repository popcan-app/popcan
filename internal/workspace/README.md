# workspace

The rules of the one git repository that holds everything agents write (DECISIONS 142). Pure code: no git, no database. `internal/skills` stores the repository and uses these rules.

## Layout (`paths.go`)

| Path                                                      | What                                                      |
| --------------------------------------------------------- | --------------------------------------------------------- |
| `apps/<package>/`, `browser/<slug>/`, `workflows/<slug>/` | modules (skills), one folder each                         |
| `shared/`                                                 | code several modules import                               |
| `tasks/<slug>/TASK.md`                                    | prompt tasks, in step with the Tasks page (DECISIONS 151) |
| `widgets/<slug>/`                                         | widget modules, `index.tsx` as entry (DECISIONS 210)      |
| `pages/`                                                  | reserved, kept but unused                                 |
| `public/<name>/index.tsx`                                 | pages for visitors, one file each (DECISIONS 283)         |
| `server/<app>/`                                           | apps on the server, while they are on (DECISIONS 393)     |
| `.agents/`                                                | `rules/`, `skills/`, `workflows/`, `decisions.md`         |
| `AGENTS.local.md`, `package.json`                         | the owner's notes; the manifest                           |
| `AGENTS.md`, `tsconfig.json`, `.popcan/`                  | written by Popcan when read, never committed              |
| `runs/`, `node_modules/`, `.popcan/`                      | ignored through the committed `.gitignore`                |
| `bunfig.toml` in any folder, `.npmrc`                     | refused: Popcan has its own settings for Bun              |

A service is `Module{Kind: Service}`, `services/<name>/index.ts` with the files it loads and its tests.

A widget module is `Module{Kind: Widget}`; `EntryFile` is `index.tsx` for it and `index.ts` for the rest, and `Tree.Modules` finds a module by its entry. A file loose in `widgets/` is refused: a widget is a folder.

A page for visitors is a `Program` (`program.go`), not a `Module`: whatever lists, approves or calls skills never sees it. Another kind of program is a row in `programFolders` and its folder in `CheckPath` and `Folders`.

An app on the server is `server/<app>/` with the files of `server.go`: `compose.yaml`, `compose.override.yaml` and `answers.json`, which its plan is made from (`PlanFiles`), and `GUIDE.md` and `NOTES.md`, which are instructions and wait for the owner. `answers.json` is an object of texts, read by `ParseAnswers` (fuzzed). Nothing else may be there.

Outside git a module keeps its slug (`com-vinted`). `AppSlug` turns a package into one, so `com.vinted#watch` and `com-vinted#watch` are the same function. No path may hold a symlink, a `.git` entry or a dot segment; `.agents` at the root is the one exception.

## Parts

- `imports.go`: which files of `shared/` a module loads. The scan reads string literals, so it finds at least what Bun would load by a literal path; what it cannot read (a computed or escaped path, another module's folder, `.agents`) is reported and never reaches the runner, so it fails there.
- `merge.go`: three-way merge by whole files. A path both sides changed differently is a conflict, and so is a file of a module that main deleted or keeps in another folder.
- `lease.go`: `Leases`, who edits a module now. In memory, 15 idle minutes, renewed by activity; reading alone renews it for at most an hour after the last change, so a client that polls cannot hold a module forever. A background editor yields to a live one and is told (`OnYield`); a live editor is never replaced except by the owner.
- `task.go`: `ParseTask`, a strict header (`title`, `enabled`, `model`, `profile`, `leave-open` and at most one of `cron`, `every` with its `around` or `window` (at least `15m`), `event` and `hook` with its `app`, `from` and `words`) and a prompt of at most 4000 characters, at most 32 KiB in all. `Encode` writes what `ParseTask` reads back.

- `archive.go`: a checkout as tar. `Pack` gives the root, `.agents/` and `.popcan/` to root and the rest to the agent; `Unpack` reads an untrusted archive back, with its entries under `workspace/`, or under `/` as Podman names them for a paused or stopped container (the first entry decides, a mix is refused): cut short, over 40,000 entries or 256 MiB, or with a path outside, it fails as a whole; links, devices and files over 512 KiB are refused one by one. `Clash` finds names that cannot stand beside each other.

Fuzz targets: `FuzzUnpack`, `FuzzCheckPath`, `FuzzClosure`, `FuzzMerge`, `FuzzParseTask`.
