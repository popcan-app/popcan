# shelf

The server apps Popcan checked itself, in files of its own, and what it knows of the files of a public list. Everything is embedded in the server: nothing is fetched and nothing is signed. The package is pure.

- `apps/<app>/`: `compose.yaml` with `x-popcan` and images by version and digest, `app.json` (`App`), `test.json` (`Test`).
- `mends/<app>.yaml`: an override for one file of the list. `more.json`: the list with its source, its commit and the checksum of every file.

What it guarantees:

- **Checked is worked out from the bytes of a file**, `Of`, and never read from it. An earlier file of ours is known by its checksum in `App.Earlier`, so a new `compose.yaml` puts the checksum of the one before there.
- **A mend belongs to one exact file**, `Mend`. Any other byte, and there is none.
- `Load` refuses the whole shelf when one file of it is wrong, with the name of that file. `TestTheShelf` holds each app to what the panel promises: it is read without a refused line, its name is that of its folder, every image has a version and a digest, and it asks at most `MaxAsks` questions.
- The zero `Shelf` is an empty one.

`app.json` holds one sentence in English of our own, never the text of a maker or a catalogue. `Purpose` is one of `Purposes`; its words are in the panel.

`shelftest` has a shelf with one made-up app, one app of the list with a mend and one that is not offered.
