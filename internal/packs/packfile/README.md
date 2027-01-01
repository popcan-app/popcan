# packfile

The form of a pack: one folder about one app that people share. This package reads, writes and compares packs and touches no disk, network or clock. It imports nothing of Popcan but `workspace`, `serverapps/compose` with its `spec`, and `textcap`, because `skills` and `serverapps/shelf` import it.

Everything it reads was written by strangers. It never panics on it, and one bad pack says nothing about another.

## Reading

- `Parse` reads `pack.yaml`: at most 32 KiB, one document, no anchors, aliases, tags or merge keys, no field twice or unknown. A field that breaks a rule is empty in the header. Another `format` is answered with `newer-format` alone.
- `Read` reads a whole pack from its files by path, with `community` for the stricter rules of that repository. A pack with a problem is for showing and never for installing. With an empty id the files are those of a repository that is one pack: the id comes from the app, the server app or the only skill, and files beside the pack are left out.
- `ReadWithdrawn` reads `withdrawn.yaml`. A list with any problem is no list, so that the reader keeps the last good one. `[]` is a good list.
- A `Problem` has the file, the line where there is one, a code for programs and a sentence that says what to write instead. At most 50 are named.

## What a pack may bring

One flat folder (`Parts`). Only `pack.yaml` has to be there.

| In the pack                                                                                                                      | Installed as                         |
| -------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------ |
| `apps/<package>/` of the one app the pack is about, `browser/`, `workflows/`, `widgets/`, `services/`, `public/<name>/index.tsx` | the same path                        |
| `compose.yaml`, which makes it a pack of a server app, and `setup.yaml` with `signin` and `settings`                             | `server/<id>/compose.yaml`, one file |
| `files/`, the own files of the server app                                                                                        | `server/<id>/files/`                 |
| `pack.yaml`, `test.json`, `icon.webp`, `README.md`, `takes/`                                                                     | nowhere                              |

Refused are `shared/`, tasks, files that agents follow, the root `package.json`, overrides, answers and tapes, names that some computers cannot tell apart, characters nobody sees, and files that are not text, except the icon and the own files of a server app. `compose` reads the compose file; here every image also needs its tag and its digest. `Choices` tries every choice of its parts, 8 parts at most, and wants a plan without a refusal for each.

`Installed` joins the two files: `compose.yaml` byte for byte, an empty line, and the block `x-popcan-pack` with the name of the pack and `setup.yaml` moved right by four spaces. `Packed` is the way back, `Place` turns a line of the installed file into one of the pack. So that nothing changes its meaning by standing below the other, both files are plain: no tabs before a text, no Windows line ends, no `---`, and the joined file has to read as the two do alone.

| Limit               | Value           |
| ------------------- | --------------- |
| Files, size         | 256, 4 MiB      |
| Each skill          | 64 files, 2 MiB |
| A file, a take      | 512 KiB         |
| Own file of an app  | 256 KiB         |
| Icon, `README.md`   | 100 KiB, 64 KiB |
| Takes of a function | 2               |

`app.tried` has to be what the takes say; `TriedOf` works it out. Whether a take replays, whether functions have takes and tests, what the code may do, secrets and private data, and whether the purpose of a server app exists is for `packs/check`, `takes` and `shelf.FromPack`.

## Versions and names

- `Digest` is the SHA-256 over the sorted paths, the contents and the lengths of both. `README.md` does not count: it is made of the others.
- `Compare` wants a version exactly one higher when any byte changed, and the same app as before. Migrations of databases are compared by `packs/check`, which can read code.
- `Fits` says whether a Popcan is new enough. One without a version number, built from `main`, counts as the newest.
- `Alike` says whether people can take one name for another, `Clashes` refuses such a pack beside others, `Near` finds names one or two letters apart for a person to look at.
- `Alternatives` are the packs that do the same job as one: those it names in `similar`, then those that name it. The shop (`serverapps`) and `packs_find` both ask it.

## Writing

`Write` makes the file from a header, also from an unfinished one, and refuses what would read back as something else. The same header gives the same bytes. `Schema` is the JSON Schema for editors, made of the same table of rules (`rules.go`) that `Parse` uses.

## The README

`Readme` makes the README of a pack from its other files, with every text of the author escaped. `Lists` puts the list of packs into the README of a repository and that of the icons into its `NOTICE`, between marks. A pack without a README can be installed; `packs/check` refuses an old one in Community. The commands are `popcan pack readme [--check] <folder>...` and `popcan pack readme [--check] --lists <repository>`.

## Tests

`testdata/bad/` has a folder for each refusal, named by its code, with the pack in `packs/` and what was there before in `main/packs/`; `testdata/bad.txt` has every sentence. Both are written with `go test ./internal/packs/packfile -run Bad -update`. Limits and names that no file system holds are tested in memory. `testdata/example/` is the example of the repository Community. Fuzz targets: `FuzzParse`, `FuzzRead`, `FuzzInstalled`, `FuzzReadWithdrawn`.
