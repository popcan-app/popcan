# packs

A pack is one folder about one app that people share: its header, the files it puts into the workspace and the takes that test them. This package is what the owner sees of packs and does with them: add, update, go back, take away, keep as their own, and what happens when a source takes a version back. `internal/app/packs.go` builds it and `packparts.go` has its ways to the phone, the server apps, runs and chats.

- **One yes.** What the owner says yes to is `View.CardHash`: the bytes, what the code can do, the wishes of the compose file and the answers to conflicts. `Yes` carries it back; another one is 409 `changed` and the card is shown again. Only the owner's own session changes anything. Agents have `packs_find` and `packs_offer` (`Find`, `Offer`), which put a card before the owner.
- **Steps** (`steps.go`). A yes becomes a `job` in `pack_work` with all of its files, so a source that changes meanwhile changes nothing. The row in `packs` has the step. A restart goes on from it (`Resume`), so every step looks first whether it was done. A step that waits for the owner is `asks`, one that failed can be tried again; only keys, sign-in and the first run can be left out. No step calls a model. When both halves are here, the version counts as installed, whatever sign-in and first run say.
- **An update** (`merge.go`) compares three sides by file: the untouched pack that is installed (`Code.PackBase`), what is on main, and the new version. A file only one side changed comes from that side. Everything else is a conflict with a reason and the answers it can take. Migrations that ran stay the beginning of the list. Tests and takes run over the result: when they fail with the owner's changes, nothing lands. Notes for agents and what the owner put beside a compose file belong to no pack and stay.
- **A server app** goes first in an update, with its copy; the code lands when that ended well. `server.go` answers `serverapps.Packs` from memory of the sources and the database. `Alone` says whether a version may come at night as far as the pack goes.
- **Going back** once: `before` keeps the files and the row an update replaced.
- **Withdrawn** (`withdraw.go`): code is paused at once and after every start until the owner lets it run, takes it away or a new version comes. A server app goes on, because a stolen source could lock everybody out. The list of a source counts for its own packs alone.
- **A break** of a module of a pack looks at its source first (`Breaks`); a newer version is offered in place of a repair.
- `Sharing` is the seam to whatever makes a pack of the owner's own code; without one its routes answer 501. `Share.Finds` and `Share.Stayed` hold private texts and are for the owner's session only.

Texts of a pack are those of strangers. An agent gets them between `<from-pack>` tags (`Framed`), the panel as plain text, and the icon only as a PNG drawn anew (`Icon`).

The packages below: `packfile` reads and writes packs, `sources` reads the repositories they come from, `check` checks one, `first` is the copy of Community in the binary.

In the tests code is made of words (`rig_test.go`); nothing there reaches a network, an engine or a model. `update_test.go` has a test for each case an update can meet.
