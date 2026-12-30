# local

The speech that runs on this server and needs no model from outside: which languages Popcan understands and speaks, their voices, and the program behind both.

- `local.go` has the types and `Service`, `api.go` the operations `speech-*`, all for the owner's session alone.
- `NotBuilt` answers every operation with 501 and the code `not-built`.
- One voice is in use for each language, and voices that are here but not in use stay until the owner removes them.
- A download is a job that nobody has to watch: leaving the page or the setup does not stop it. Jobs run one after the other.
- Terms of use are data of the list. No voice and no maker of voices is named in code, so taking entries out of the list takes the voices away.
- `Programs` runs the container; `Installed` tells whoever sends it sound or text what it can do now (`seams.go`).
- Which versions are used is the setting `voice.versions`: `newest`, at night and after a trial, or `fixed`.
