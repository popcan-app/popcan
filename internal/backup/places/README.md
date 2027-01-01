# places

Where backups go, for the engine of [internal/backup/engine](../engine/README.md). [internal/backup](../README.md) uses it.

| Kind                            | Where an area lies                                                   | Secret                                                        |
| ------------------------------- | -------------------------------------------------------------------- | ------------------------------------------------------------- |
| `here`                          | `Options.Areas/<thing>`                                              | none; always in the list, in no file                          |
| `disk`                          | `<disk>/backups/popcan-<server>/<thing>`                             | none                                                          |
| `sftp`                          | `<folder>/popcan-<server>/<thing>`, from the user's home or from `/` | the server's own key pair (one for all), or a password        |
| `s3`                            | `<bucket>/<folder>/popcan-<server>/<thing>`, the bucket in the path  | access key and secret                                         |
| `google`, `dropbox`, `onedrive` | Popcan's folder in the cloud, `popcan-<server>/<thing>`              | refresh token, and the secret of the owner's own registration |
| `webdav`                        | `<address>/<folder>/popcan-<server>/<thing>`                         | password                                                      |
| `machine`                       | the shelf of another machine of this Popcan                          | none; the link between the machines                           |

The last three rows lie behind `Options.Doors`, which speaks to them in this process, so no secret of theirs is in a run. Without doors every call for them is `ErrNotBuilt`.

`<server>` is a random name of 8 characters, so servers can share a disk or a bucket.

## The files

- `places.json` in `Options.Keys` holds the name of the server, its writer id, its key pair and the places with their secrets. It is written whole, with mode 0600, and is on the disk before a call answers. It is first written, and its folder made, when something needs it, never by `Open`.
- `Open` removes what a cut write left beside the lists.
- A list that cannot be read is `ErrFile`: nothing is written over it, and only this server is left as a place.
- Secrets are not in the JSON of a `Place`, print as `[secret]`, and leave only through `Export` and the files of a run.
- Errors carry no address, name or answer of a server.

## Adding and changing

- `Save` checks every field and answers `Wrong` with the field's JSON name. It then calls the test and keeps the place only when that passes. One change runs at a time, the test included.
- An empty password or secret keeps the old one only while address, user, host key and access key stay the same, so a secret never goes to another address unasked.
- A place at a cloud keeps its account and its registration: another one is `Wrong` with `signIn`, because the backups are not there. Without a new sign-in the old one stays.
- `Renew` keeps a refresh token a cloud gave instead of the last, also while a place is tried or changed, and never waits for that. Only whoever has the last one can replace it.
- A place is in the list once. Amazon's names of one region (`s3.`, `s3-`, `s3.dualstack.`) are one address, and `Ends` holds the `dualstack` name too, because restic asks for that one.
- Addresses follow `Options.Allow`, by default `dialguard.Network`: the internet and the home network, not this server. Names are checked again when a connection opens. `http://` has to be typed; the data is encrypted by restic, the names of the files are visible.
- S3 keys with quotes, spaces or one of `` ;#%\` `` are refused, because the credentials file would change them.
- restic makes a bucket that does not exist when the key may do that, so a mistyped name can become a new bucket.
- `Look` gives the host key of an SFTP server for the owner to compare; it signs in nowhere. Certificates of a host are not used, neither shown nor accepted. From then on only that key is accepted, and the same kind of key is asked for.
- `Remove` forgets the place and its secrets, also those in `places.found.json`. What lies there stays.

## Looking at another server's backups

`Browse` lists the folders `popcan-<server>/<thing>` below the folder of a place, for a server that has no list yet. It writes nothing: a disk is read, SFTP has a small client of its own (`browse_sftp.go`) and S3 one signed request (`browse_s3.go`), because restic only opens an area whose name is known. The answers are capped in size and number, and only names of Popcan's form pass. `AreaLeft` is the way to one of them for the engine.

## Disks

A place names a disk by its id (`Place.Disk`), never by a path. `Options.Disks.Ready` is asked before each access and answers the folder where the disk is open now; root made `backups` in it. Any other answer is `ErrPlaceGone`, and nothing is made before it. `Save` writes the marker `popcan-<server>/.popcan-place` with the id of the place, only for a new place or another disk, and without it `Reach` answers `ErrPlaceGone` too, as it does for a link in the way. `Gone` says that the disk is not connected. `OnThisDisk` asks whether the disk shares a drive with the main one, so two partitions of one drive are one disk; when nobody knows, they are. `OnDisk` asks the same about any disk. `Free` is the room on the disk.

## The test of a place

`Try` ends after a minute (`ErrSlow`). It answers `Trouble{Step, Err}`:

| Step    | What it does                                             | Errors besides `ErrPlaceGone`                                                                                                   |
| ------- | -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `reach` | connection, certificate or host key, sign-in; the marker | `ErrAddress`, `ErrProtocol`, `ErrCertificate`, `engine.ErrHostKey`, `ErrSignIn`, `ErrNoSFTP`                                    |
| `make`  | makes the area                                           | `engine.ErrRefused` (also a wrong S3 key), `engine.ErrNoSpace`                                                                  |
| `open`  | reads it with the key                                    | `engine.ErrKey`: an area with another key is there                                                                              |
| `write` | adds a key nobody knows                                  | `engine.ErrRefused`                                                                                                             |
| `clean` | removes that key                                         | `engine.ErrRefused` is no failure but `KeepsAll`: the place lets nothing be removed. A later test then adds no second key there |

A lock in the area ends the test with `engine.ErrLocked`. When this server is the last writer there, or nobody is yet and the folder has the name of this server, the lock was left by a run of its own that was cut: whoever calls `Try` has the turn of the place, so none is alive. It is taken away then, once, and the test begins again. The lock of any other server stays.

A test that was cut can be repeated, with one exception: restic writes the key before the `config` of a new area, and between the two nothing opens the area nor makes it again (`engine.ErrBegun` at `make`). The owner then deletes that folder or takes another one.

The area stays and is the one the backups use. A disk that cannot be marked fails in `Save` before the test, with an error of `engine`.

## One writer

The writer of an area is the last server that took it. That is written into the area as a key with the name `popcan-writer-<n>-<writer>` and a password nobody knows, because this works the same on every kind of place; the highest `n` counts, then the greater id. When `n` is at its end, `Take` answers `ErrTaken`. An area on this server has no writer: `Hold` and `Take` answer nil without asking, also when the list is damaged. For every other one `Hold` comes before each piece of work that writes and answers `ErrTaken` to every other server. It is a look and no lock: work that is already running goes on to its end. These keys are never removed; whoever changes the common key leaves them, and guards them with the others.

## A list out of a backup

`Suggest` takes the `Export` of a restored backup. A server with places of its own ignores it. Else the places are kept in `places.found.json` and shown by `Suggested`; they can be read through `At`, and `Hold` refuses them once the other server held them. `Accept` takes one over in the folder of the other server; its test calls `Take` for every area there, and from then on the other server finds `ErrTaken`. A server that was cut off while it deleted leaves an exclusive lock, and `Take` answers `engine.ErrLocked`. With `OffLost`, the owner's word that the server of the backup is off, the lock goes when that server is the last writer of the area. `OffAll` says it of whichever server wrote there last. Server name, writer id and key pair of the backup are not taken over; an accepted place keeps the key it signs in with. `Dismiss` deletes the rest with its secrets.

## Key files

`GuardKeys` copies the key files of an area in a folder to `Options.Keys/areas/<area>`, exactly those it is given ids of. `MendKeys` puts back what is missing or cut; restic names a key file by the hash of its content, so a broken one shows. Call `GuardKeys` after every change of keys and before the next `MendKeys`, or a removed key comes back. Other places answer `engine.ErrInvalid`: their files are out of reach.

## Tests

`servers_test.go` runs restic against `versitygw`, `rest-server --append-only` and an SSH server in the test with the system's `sftp-server`. A program that is not on `PATH` skips its test, and fails it in CI.

## The note of the main server

`ReadNote` and `WriteNote` keep one small file beside the folders of the servers in a disk, an SFTP server or a bucket, `popcan-main-<32 hex digits>`. They take no lock and no turn of the place. What it says is made and checked by `internal/machines/wire`; here it is only bytes, 4 KiB at most.
