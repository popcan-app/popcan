# fromshelf

Writes the server apps of `internal/serverapps/shelf` as packs, for the repository Community and for tests that need them:

    go run ./internal/packs/packfile/fromshelf <folder>

`compose.yaml`, `test.json` and the icon are copied byte for byte; `app.json` and the entry of `facts.json` become `pack.yaml` and `README.md`. The checksums of earlier files are left out, because Popcan records what it installed. The same shelf gives the same bytes. A pack that `packfile.Read` refuses is an error and nothing is written.

It goes away together with `shelf/apps`.
