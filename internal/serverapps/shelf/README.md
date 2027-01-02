# shelf

Reads a server app out of its pack, and has what Popcan knows of the files of a public list. The list is embedded in the server: nothing is fetched and nothing is signed. The package is pure.

- `pack.go`: `FromPack` makes an `App` and its `Test` of a pack that `packfile` read, `FromPacks` of a folder of packs, where a wrong one is left out and named. It refuses an unknown purpose, a compose file the reader refuses, more than `MaxAsks` questions, a wrong `test.json`, steps in the compose file that ask with a word the sign-in in `test.json` does not keep and own files packfile does not take. The files below `files/` are `App.Files`. In `test.json` a request has `at` for a further page, and `Test.With` leaves out what is about a part that is off.
- `mends/<app>.yaml`: an override for one file of the list. `more.json`: the list with its source, its commit and the checksum of every file.
- `listed.zip`: the files of the offered apps, byte for byte. `Listed` compares each with its checksum in `more.json`.
- `icons/<app>.webp`, 128 by 128, with `icons.json`: where each came from, the licence of that place, size and checksum.
- `facts.json`: who makes an app, its addresses and licence, and at most three pictures with place, size and SHA-256 (`Facts`). The pictures are not here: a server fetches them. Texts and addresses are a stranger's, so `Load` takes only plain names (`PlainName`), `https` addresses without a port or a name (`PlainLink`) and pictures of a repository on GitHub at a commit (`Picture.Address`).
- `shop.json`: the app the shop shows large, chosen with each release, and the first ones for a server without apps.
- `categories.json`: the parts of the shop, the purposes and kinds in each and words that find it. `words` and `replaces` of an app are beside its `text`.

`go run ./scripts/shelf` makes `listed.zip`, the icons and `facts.json` again after `more.json` names another commit or app. It needs `cwebp` 1.6.0 and, for drawings, `rsvg-convert`; a drawing (SVG) is never kept or served as it is.

What it guarantees:

- **A mend belongs to one exact file**, `Mend`. Any other byte, and there is none.
- `Load` refuses the whole shelf when one file of it is wrong, with the name of that file. `FromPack` refuses one app alone. The tests hold the packs in the binary to what the panel promises, and the names in `shop.json` to those packs.
- The zero `Shelf` is an empty one.

`about` in `pack.yaml` is for the page of the app: what it does, what works on a phone, and a sentence for each thing it can reach (`own`, `internet`, `outside`, `shared:<folder>`, `app:<name>`). What is not known is left out. Apps of the maker, for phones and as extensions, are never promised while the door asks for the sign-in of Popcan: they cannot pass it (`TestTheMakersAppsAreNotPromised`).

`text` in `pack.yaml` is one sentence in English of our own, never the text of a maker or a catalogue. `Purpose` is one of `Purposes`; its words are in the panel.

`known.go` names the images with a first password that no setting changes, as it stands in the documentation of the app. An app whose setting does change it gets a file in `mends` instead.

`more.json` names the apps of the list that are offered and, with `why`, those that are only named in a search. What is in neither group is left out: apps that want a graphics card, the engine or a part of the machine, and those known not to start. `processors` are those all images of the app exist for. `kind` is one of photos, films, files, documents, audiobooks, books, music, notes, news, bookmarks, passwords, people, money, downloads, games, ai, home, network, work. `make network` fetches every file, compares it with its checksum and reads it with its mend.

`shelftest` has a pack with one made-up app and a shelf with one app of the list with a mend and one that is not offered.

## Setting up without a model

A setup of an app of the packs in the binary needs no agent as long as everything works (`TestWhichCheckedAppsNeedNoAgent`):

| App                        | Account                                                                                             | Sign-in                                   | Copies                        |
| -------------------------- | --------------------------------------------------------------------------------------------------- | ----------------------------------------- | ----------------------------- |
| audiobookshelf             | made by Popcan at the installation                                                                  | with Popcan, else recipe                  | with its database             |
| immich, karakeep           | the same, as `owner@example.com`                                                                    | with Popcan, else recipe                  | with its database             |
| nextcloud, paperless       | made at the installation with a password of the Stash                                               | with Popcan, else recipe                  | with its database             |
| jellyfin, memos, navidrome | made by Popcan at the installation, one more for each person                                        | recipe                                    | with its database             |
| freshrss                   | made at the installation with a password of the Stash, one more for each person by Popcan           | recipe                                    | with its database             |
| filebrowser                | the same                                                                                            | recipe                                    | folders, no database is named |
| papra                      | made by Popcan at the first start, as `owner@example.com`, one more for each person                 | recipe                                    | with its database             |
| mealie                     | comes with one everybody knows (`enter.old`), which is replaced, one more for each person by Popcan | recipe                                    | with its database             |
| vaultwarden                | the owner makes it                                                                                  | none, the master password is theirs alone | with its database             |
| films-and-series           | has none                                                                                            | the door of Popcan alone                  | with its databases            |

`vaultwarden` needs a secure address first, and its report leaves the account to the owner. `filebrowser` names no database in `copies`. `audiobookshelf`, `immich`, `karakeep`, `nextcloud` and `paperless` ask Popcan who somebody is. In `filebrowser`, `freshrss`, `jellyfin`, `mealie`, `memos`, `navidrome` and `papra` Popcan makes an account when somebody first opens it, and signs them in with it. `films-and-series` has nothing that downloads at first, so its setup begins once the owner chose Torrents or Usenet.

## The list

The licence in `icons.json` is that of the place an icon came from. It says nothing about a mark: names and logos belong to their makers, and an icon only names its app.

Icons whose right to use is unclear, since the program is not free software or the icon is the mark of somebody else: `chatgpt-next-web` (the mark of OpenAI), `dsh-harness` (that of DeepSeek), `emby`, `jdownloader2`, `n8n`, `obsidian`, `playit-agent`, `plex`, `resilio-sync`, `stremio`. For the others the public list names no origin either; their programs are free software, which was not checked one by one.

In `facts.json` the licence is that of the program, read from its repository on the day beside it. What could not be found is left out, not guessed: `fileflows`, `jdownloader2`, `pdfding`, `resilio-sync` and `stremio` have no licence there. Eight apps have no picture the server would take.

## The test of an app

`scripts/it-shelf.sh <app>` runs `it_test.go` on a machine that is made like Popcan's, with the whole server, through the port of the app and with a cookie jar for each visit. An app of ours is published only after it passed:

1. It is installed with the answers of `test.json` alone, and the card says how to get in.
2. `first` once, `signIn`, a copy, `write`, `read`.
3. A restart, then another address of the machine. `signIn` and `read` as a new browser, and then every part of the app has to run for a while, not only the page. The same after the update and the second copy.
4. A second copy, and the update from the version before. The server that ran until then has that pack, and the next one has the new pack. Without `--before` it comes from the history of the copy in the binary; without one this step is left out and said.
5. The first copy comes back, and what was written later is gone. The second comes back, and it is there.
6. It is removed with its data, and no container, network, volume or folder is left.

What ran before the update of an app with parts goes on running. When an image is newer, it also goes the way back and is updated again. It then gets a second machine (`parts_it_test.go`):

1. It is installed with everything off, and used.
2. The parts come on one after another, each once something it needs is on. After each the settings are done, what was written before is there, every program runs, and every page opens for the owner and for no stranger.
3. With everything on: a restart, another address, a copy.
4. Each part goes off and on again, with those that cannot do without it. A folder that is in no copy does not come back with one that was made meanwhile.
5. The first copy brings the least back, the second everything.

`write` and `read` at a page run while its part is on. An app without accounts has no `signIn`, and its keys come from its passwords in Popcan. Nothing is fetched from a search source: the test ends where the programs know each other.

An app with `web.secure` is opened as `<app>.apps.localhost`, and its address changes by the port.

- **A new version** is a pack with a higher `version`, tried with `--packs <folder>` before it is published. `--newer` tries the newest images without a change to the files here.
- `processors` has those the test passed on. The test itself runs on any.
- **The workflow `Shelf`** tests every app each night, and the newest images, and asks whether the images of `more.json` still exist. It only reports: it changes no file, opens no pull request and signs in nowhere. A registry that gives no more images makes an app "not tested", not red.
- **Not covered:** no script of a page runs, so a page that breaks in a browser passes.

`scripts/it-shelf.sh --own <app>...` sets apps up as a press of the owner does and fails when a model is called.

`scripts/it-shelf.sh --packs <folder> --signin <app>...` is for apps that sign everybody in with Popcan (`signin_it_test.go`), on a machine for each part:

- **SignIn**, a new app. It begins without an address for apps, where the first settings are made and the sign-in waits. Then the owner and a second person come by the page of the app and from the panel, one after the other in one browser too, and are the same people after "Try again", a restart of the app and of Popcan, at a name, at home, at another address and after a copy came back. The right is taken away and given back, the way to Popcan is shut and opened, and the owner switches the sign-in off in the app.
- **SignInUpdate**, an app the owner has with an account Popcan does not know. What is there stays. After a copy of the version before it is updated once more, and Popcan is stopped between two settings. A person with the login of the owner gets another one.
- **SignInOwn**, the same with a library and another sign-in of the owner's own, which stay as they are.

Where Popcan makes the accounts (`way: accounts`), two others run in their place (`accounts_it_test.go`):

- **Accounts**, a new app and a family. Each gets one ordinary account, which can use the app and cannot run it. Somebody whose name is taken in the app gets nobody's account and no second one, and their own once the name is free. The password that Popcan made works on the page of the app too, and a wrong one does not. An account the owner deleted is made again. The right is taken away while a connection of the app is open, and given back. All are the same people after a restart of the app and of Popcan, at a name, at home, at another address and after a copy came back, also one of before they came. Then Popcan has a wrong password of the owner: no account is made, and whoever has one still gets in.
- **AccountsUpdate**, an app the owner has, with an account made by hand. What is there stays, and a person can be given that account. After a copy of the version before it is updated once more, and a person with the login of the owner gets another one.

What an app looks like from the inside stands in `inApps`. No browser runs: the test takes the steps of `round` in the file, and asks the door over HTTP. A second person has a passkey made in the program at `localhost`; at a bare address, where no passkey works, the session is carried over.

`scripts/it-shelf.sh --more <app>...` tries apps of the public list: installed from the shop, page through the door, restart, removal. It says nothing about what the app does. On a host with Podman its default network must not be 10.88.0.0/16, which Podman inside uses too.

`scripts/it-shelf.sh --packs <folder> --storage karakeep` lets an app whose pack says how keep its files in a bucket. A second `versitygw` on the machine plays the provider. The files are moved there while the app writes, and back, with the provider cut off once; then come a backup, a restore, putting away, coming back and the removal. It takes most of an hour, since a move away from an outside storage waits ten minutes.
