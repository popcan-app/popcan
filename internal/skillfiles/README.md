# skillfiles

The files a skill keeps outside git: `<data>/storage/<slug>/`. Receipts, exports and other binaries go here, not into the workspace.

- `Write`, `Read`, `Stat`, `Remove`, `Files` and `Matching` take paths inside the skill's folder. Absolute paths, `..`, hidden names and links are refused; everything opens through `os.Root`.
- A skill has 256 MiB and 4096 files, all skills together 4 GiB (`DefaultLimits`).
- A file is written beside the old one and moved over it; `Sweep` removes what an interrupted write left.
- `Delete` goes with the integration. `internal/backup` takes the files that `defineBackup` names. `Swap` lets it put a folder in place while no file is written. `Rename` gives the files to a name that has none.
