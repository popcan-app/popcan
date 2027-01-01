# wire

What the machines of one Popcan say to each other: messages, codes, limits, ports and the interfaces they meet at. Pure: no socket, file or clock. The main machine has panel and database, a helper is any other one.

## Rules

- `Decode` reads every message: at most `MaxMessage` (`MaxAnswer` for answers), no unknown field, nothing behind it, and `Check` afterwards. What comes from another machine is untrusted, also after `Check`: a device, an app or a line of a log is checked again by whoever uses it.
- `Protocol` goes up with every change here, and with every field of a type of `devices` that crosses the line (`Spec`, `Device` and the other results): an older reader refuses a field it does not know. When the numbers differ, only `Facts`, `machine.update` and `machine.leave` are answered; everything else is `ErrProtocol`.
- `Decode` answers `ErrProtocol` for a message it cannot read that names another version. So that those three still work then, the fields of `Order`, `Term`, `Report`, `Answer`, `Update` and `Leave` never change.
- `Term` is a number and a proof that whoever made it holds the main key (`PrivateKey.Prove`, `Proves`). A machine that helps cannot check it and hands the newest one on in its `Facts`; the main machine believes a number only with its proof.
- `Key` is public. `PrivateKey` and `Code` print `[secret]` however they are printed; `Open` gives the text.

## Tunnel

`Net` is one end. `Main` is `10.77.0.1`, helpers are `10.77.0.2` to `10.77.0.254` (`Helper`), at most `MaxMachines` with the main one. Whoever joins has an address from `10.77.128.0/17` (`Joining`), made from the code. WireGuard binds an address to a key, so the source address says who calls: compare it with `Desk.Peers` before the first byte.

| Port | At     | What                                 | Who may call                       |
| ---- | ------ | ------------------------------------ | ---------------------------------- |
| 7400 | both   | orders, questions, facts; joining    | the main machine; every helper     |
| 7300 | helper | the phone's sidecar                  | the main machine                   |
| 7410 | helper | ports of apps                        | the main machine                   |
| 7330 | helper | public addresses, when it is an exit | the main machine                   |
| 7320 | main   | ways out for the phone               | the machine that has the phone     |
| 7420 | main   | backups of the phone, during a run   | the machine that has the phone     |
| 7430 | main   | copies between machines              | the two machines of a running move |
| 7440 | main   | the data of the main machine         | the machine that takes its place   |

At 7330 a connection begins with one line that names a public address (`internal/machines/public`). `Names` (`10.77.1.53:53`) is no machine: named there, it is the resolver of the machine that is asked.

The packets of the tunnel go over UDP or over a WebSocket at `LinkPath` of the panel's address (`internal/machines/link`).

## Joining

1. The panel makes a `Code` (`NewCode`), shows `Open` once, keeps `Hash` and the sealed `Key(main)`. It lives `CodeLives`.
2. The helper reads `Hello` at `HelloPath` of the panel's address and stops unless `Code.Fits(hello.Main)`.
3. Both sides know `Code.Key(main)` and `Code.Address(main)`. The helper opens the tunnel with them. The main machine has the same peer from `Desk.Peers`, with an empty `Machine`; it reaches `JoinPath` and nothing else.
4. The helper posts `Join` with its own key and gets an `Answer` with `Joined`. It writes that down, drops the temporary key and comes back with its own.

`Desk` is the main machine's side: the service implements it over the database, the end of the tunnel asks it. `Join` stores the machine and uses up the code in one transaction, answers the same key again until the code runs out or the machine is removed, and any other `ErrClosed`. It refuses the main key and the temporary key as the key of a machine.

`POST RemovedPath` of the panel's address takes `AskRemoved` and answers `Removed` to a machine that was removed and may have no way through the tunnel any more. Both are sealed with what only the two keys share, for one nonce, so an answer cannot be made by anybody else, repeated or used for another machine.

`POST NewerPath` of the panel's address takes a `Newer`: another server is the main one now. Only the main key makes one (`SayNewer`, `ProvesNewer`), the address of the panel in it included.

## Orders and questions

| Call                        | Body       | Answer                                             |
| --------------------------- | ---------- | -------------------------------------------------- |
| `POST /v1/orders`           | `Order`    | 202 and `Report`; 409 and `Refusal`                |
| `GET /v1/orders/{id}?wait=` | none       | `Report`; 404 and `Refusal` `order`. At most `30s` |
| `POST /v1/ask`              | `Question` | `Answer`                                           |
| `GET /v1/facts`             | none       | `Facts`                                            |
| `GET /v1/speed`             | none       | up to `SpeedBytes` that mean nothing               |
| `GET /v1/events`            | none       | lines of `Event`, hints only                       |

- An order is written down before its work begins (`Order.Kept`, without arguments) and with its `Answer` afterwards. The last `MaxOrders` are kept. The same id is never done twice; it is answered with the report it has. An order found open after a restart is `cut` with the refusal `unknown`, so `Hear` answers `ErrUnknown`: look, then order again under a new id.
- A lower `Term` is `ErrTerm`, a lower `Placement` `ErrPlacement`. Orders for a phone or an app have a placement, those for the machine have none.
- `Say` makes an `Answer` of what a method returned, `Hear` gives it back. An error becomes a code; one without a code is `unavailable`. The answer of a `running` report is empty: look at `State` before `Hear`.
- Every order and question about a phone carries `PhoneSettings`: the image and the certificate a provider reads from the settings by itself. Never a key.
- `Backup` opens the backups of the phone for one run at port 7420 ([copies](../copies/README.md)); its password is good for that run alone and is never written down.

| Order                                              | Method of the provider               | Needs                      | Result                               |
| -------------------------------------------------- | ------------------------------------ | -------------------------- | ------------------------------------ |
| `phone.create`                                     | `Create`                             | `spec`                     | `devices.Device`                     |
| `phone.start`, `phone.stop`, `phone.delete`        | `Start`, `Stop`, `Delete`            | `id`                       | none                                 |
| `phone.resources`                                  | `Update`                             | `id`, `resources`          | none                                 |
| `phone.fetch`                                      | `FetchImage`                         |                            | none, with progress                  |
| `phone.pull`                                       | `PullImage`                          | `id`                       | `devices.ImageChange`, with progress |
| `phone.image`                                      | `UpdateImage`                        | `id`; `image`              | `devices.ImageChange`                |
| `phone.image-remove`                               | `RemoveImage`                        | `image`                    | none                                 |
| `phone.sidecar-pull`                               | `PullSidecar`                        |                            | none                                 |
| `phone.sidecar`                                    | `UpdateSidecar`                      | `id`                       | `bool`                               |
| `phone.token`                                      | `WriteToken`                         | `id`, `token`              | none                                 |
| `phone.copy`                                       | `CreateSnapshot`                     | `id`, `name`; `peer`       | `devices.Snapshot`                   |
| `phone.copy-remove`, `phone.restore`               | `DeleteSnapshot`, `RestoreSnapshot`  | `id`, `snapshot`           | none                                 |
| `phone.copy-empty`                                 | `EmptySnapshot`                      | `id`, `name`; `peer`       | `devices.Snapshot`                   |
| `phone.save`                                       | `Save`                               | `id`, `snapshot`, `backup` | `Saved`, with progress               |
| `phone.bring`                                      | `Bring`                              | `id`, `snapshot`, `backup` | none, with progress                  |
| `phone.confirm`                                    | `ConfirmTrial`                       | `id`                       | none                                 |
| `phone.carry`, `phone.carry-end`                   | one side of a copy between machines  | `id`, `carry`              | none                                 |
| `phone.whole`                                      | the copy was compared: its mark goes | `id`, `carry`              | none                                 |
| `phone.used`                                       | it is in use there under this number | `id`                       | none                                 |
| `phone.carry-drop`                                 | ends a copy whose job is not known   | `id`                       | none                                 |
| `phone.fit`                                        | the data fits another processor      | `id`, `fit`                | `phonefit.Report`                    |
| `machine.addresses`, `.wants`, `.update`, `.leave` |                                      | their own message          | none                                 |
| `main.ground`, `.drop`, `.begin`, `.clear`         | `helper.Successor`                   | their own message          | none                                 |
| `main.fetch`                                       | `helper.Successor`                   | `job`, `last`              | `MainCopied`, with progress          |

| Question          | Method of the provider | Needs  | Result               |
| ----------------- | ---------------------- | ------ | -------------------- |
| `phone.get`       | `Get`                  | `id`   | `devices.Device`     |
| `phone.list`      | `List`                 |        | `[]devices.Device`   |
| `phone.data`      | `DataID`               | `id`   | `string`             |
| `phone.mark`      | `CopyMarker.Mark`      | `id`   | `devices.Mark`       |
| `phone.copies`    | `ListSnapshots`        | `id`   | `[]devices.Snapshot` |
| `phone.has-image` | `HasImage`             |        | `bool`               |
| `phone.stale`     | `Stale`                | `id`   | `bool`               |
| `phone.fault`     | `Fault`                | `id`   | `devices.Fault`      |
| `phone.size`      | `DataUsage`            | `id`   | `int64`              |
| `phone.disk`      | `DiskUsage`            | `keep` | `devices.DiskUsage`  |
| `phone.egress`    | `EgressAddr`           |        | `netip.Addr`         |

`phone.start` with `trial` is `StartOnTrial`: the phone stops by itself after that time unless `phone.confirm` comes.

`Reach` has no order: the helper does it before it connects to a sidecar. `devices.Device.Endpoint` in an answer is the helper's own view and is replaced by its address in the tunnel.

### Apps

They are the methods of `run.Runtime`. `App` in an order names the app, for a trial its deadline, and the images an engine has to have. A plan is a `spec.Plan` as it is, with images fixed by their digest, and is checked like one that was read from a file.

| Order                                  | Needs                          | Result         |
| -------------------------------------- | ------------------------------ | -------------- |
| `app.pull`                             | the images                     | none, progress |
| `app.prepare`                          | the plan with its secrets      | none           |
| `app.start`, `app.confirm`, `app.stop` | the app with its placement     | none           |
| `app.remove`                           | the app, whether its data goes | none           |
| `app.dump`                             | the app and its database       | none           |
| `app.sweep`                            | the images that stay           | none           |
| `app.erase`                            |                                | none           |

`app.carry` and `app.carry-end` are one side of a copy between machines, `app.save`, `app.bring`, `app.swap` and `app.drop` the methods of `run.Copies`; all of them need the app with its placement. `app.settle` is that of `run.Shares`. For it, and for `app.save`, `app.bring` and `app.drop`, the name may be the one of the shared folders. `carry` names the folder with `part`, and `drop` the shared folders that go with an old side. What a machine has no part for is `unsupported`, and an app from an earlier bond of the machine is `app-before`.

`app.file` brings one of the owner's own files with its SHA-256, after the question `app.files` said which of them are missing; `app.prepare` without them is `app-files`. `app.data` is `run.Data`, the own folder of an app: a list, or one step of an upload with a part of 4 MiB at most.

`app.do` is `Runtime.Do`, a program in a container of an app, with `command`; its result is a `run.Result`. It is the one order about an app that is never given again under a new id. A machine writes its end down as `cut`, since what a program prints may be a secret of the app; until the machine restarts the answer is the whole one.

The questions are `app.state` (every app of the machine) and `app.logs` (the newest lines that fit an answer). A refusal has a code for each error of `run`; `Missing` says how much memory is lacking. `Facts.Apps` is the room apps have there, empty while nothing runs them. `Facts.Held` is what lies there for the main machine, with its placements; it is never kept in a row. `Facts.Placed` is the highest placement of the phone the machine was given, also when none lies there. A connection at 7410 begins with one line, `AppPort`: `app/service:port`.

Fuzzed: `FuzzDecode`, `FuzzParseCode`.
