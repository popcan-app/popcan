# local

The speech that runs on this server and needs no model from outside: which languages Popcan understands and speaks, their voices, and the program behind both.

- `local.go` has the types and `Service`, `api.go` the operations `speech-*`, all for the owner's session alone.
- One voice is in use for each language, and voices that are here but not in use stay until the owner removes them.
- A download is a job that nobody has to watch: leaving the page or the setup does not stop it. Jobs run one after the other.
- Terms of use are data of the list. No voice and no maker of voices is named in code, so taking entries out of the list takes the voices away.
- `Programs` runs the container; `Installed` tells whoever sends it sound or text what it can do now (`seams.go`).
- `offered.go` takes the files for a browser out of the image when a version is installed (`browser/<version>/`), compares each with `browser.json` and offers them with the models of the languages the owner has. An image without them, or with a wrong one, offers nothing, and the server hears as before.
- Which versions are used is the setting `voice.versions`: `newest`, at night and after a trial, or `fixed`.
- `languages.json` is the list of popcan-app/voice, unchanged; it and `Image` belong to the same release and move together.

## Limits

- The list: 4 MB, 500 languages, 1000 models, 100 files a model, 4 GB a file, names without a way out of their folder, https addresses alone.
- Downloads reach the internet and never the home network, follow at most 5 redirects, are given up after 45 s without a byte and tried again until nothing came for an hour. At least 300 MB stay free.
- Files for a browser: 200, 16 MB each and 64 MB together, plain names.
- Samples and terms: 1 MB, 30 s.
- The program: 1 MB an answer, ten minutes of sound a text. It is tried once more when it hangs up, and left alone for 5 minutes when it says that it cannot start.

Tests: `manager_test.go` (no network, a wrong file, a cut and a cancelled download, a restart, a language removed while in use, updates), `FuzzParseList`, `engine/FuzzAnswers`. `TestTheRealProgram` (`make it`) needs `POPCAN_IT_VOICE_IMAGE`, `POPCAN_IT_VOICE_MODELS` (a folder filled by the installer of popcan-app/voice) and `POPCAN_IT_VOICE`.
