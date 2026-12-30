# packs

A pack is one folder about one app that people share: its header, the files it puts into the workspace and the takes that test them. This package is what the owner sees of packs and does with them.

Built so far is the contract alone: `types.go` has what the panel gets. Nothing adds, updates or shares a pack yet.

- What the owner says yes to is `View.CardHash`. `Yes` carries it back, and another one means that the card has to be shown again.
- `Sharing` is the seam to whatever makes a pack of the owner's own code. `Share.Finds` and `Share.Stayed` hold private texts and are for the owner's session only.
- The packages below: `packfile` reads and writes packs, `sources` reads the repositories they come from, `check` checks one.
