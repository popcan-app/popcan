# scripts/shelf

`go run ./scripts/shelf [-archive list.tgz]` fetches the public list of `internal/serverapps/shelf/more.json` at its commit as one archive and writes `listed.zip`, `icons` and `icons.json` there. A person runs it; neither a build nor a server does.

- A picture is known by its bytes and not by its name, its size is looked at before it is decoded, and 24 MiB, 10000 pixels a side and 40 million pixels are the most.
- Everything is drawn again and written as WebP, without what else the file held. An SVG becomes a drawing of 256 pixels first, by `rsvg-convert` from its standard input.
- An icon the list has not comes from the addresses in `main.go`, each at a commit.
