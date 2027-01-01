# check

Checks a pack, on the owner's server and in a repository alike. `packfile` has judged its form before; this is what needs more than one file or has to run.

- **Without running anything** (`Pack` with no `Skills`): private things in any file, hosts that are too wide, code that is minified or fetched while it runs, names beside the other packs, what changed since the version before.
- **With `Skills`**, which `skills.Service` fulfils: types, tests, every take replayed, a take or test for each function, the setup, the migrations from the version before, and what the pack can do. The code runs in the container for scripts, without a network.
- **For Community** (`Community`): the packs of `goes_with` and `similar` are there, and `README.md` is the one Popcan makes.
- A take without a call of a function that needs the phone or the network tests nothing and is refused, and so is a test file in which no test ran. Code can still tell a replay from a run by its clock: a person reads the code.
- `Report.Problems` refuse a pack. `Report.Look` is for a person: things that are often fine. A server app whose `setup.yaml` has no `signin` or no `settings` is named there.
- `Report.Untested` names the functions without a take or test, for whoever makes a pack.
- `MakeTake` cleans a recorded run and replays it at once, with up to 60 sets of stand-ins in 30 seconds. `ErrMattered` comes with the texts that had to stay.

`testdata/bad` has a pack for each refusal, `testdata/bad-run` those only a run of the code finds, and `testdata/bad.txt` what is said about it; `testdata/good` is a pack without one. `go test ./internal/packs/check -run Bad -update` writes them all. Community has copies of the three: `scripts/community.sh testdata ../community` brings them there.

`popcan pack check` in `cmd/popcan` is this for a folder.
