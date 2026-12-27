# service

The machines of one Popcan on the main one (MOD-1): `machines.Service` for the panel, `machines.Lines` for the network of the phone, `wire.Desk` for the tunnel, `Place` for `remote.NewPlaced`, and `Open`, `May`, `Sent` and `Filled` for `internal/autofill`.

## What it needs

`Options` has everything: the database, a `secrets.Store` for the main key, a folder for the term, the phone's provider on this machine, and functions for the switch, names, addresses, the Inbox and questions to the owner. `Run` keeps the tunnel open while the switch is on and looks after the machines; `Kick` is for a change of the switch or the addresses. `Exit` opens a public address from a machine, and without it there are no exits.

## Guarantees

- While the switch is off there is no key, row, file or port. The first use of it makes them.
- A phone is made only where it is placed at that moment, and its place does not change while one is made.
- A code is used up in the same transaction that takes a machine in. The same machine gets the same answer again until the code runs out; a removed one is never let in again.
- `ServeRemoved` answers a machine whose row says `removed` and that proves its key, at any time later and also when its address has a new machine. Whoever else asks gets 404, as for a path that is not there.
- Another main machine is believed only with a proof by the main key (`wire.Term`).
- The main key is in Stash and once more in `main.key` in `Options.Dir` (0600), beside the database and in no backup. A restore that brings a Stash without the key gets it from there, so no machine stays bound to a lost one. The copy counts only when it fits the public key of `machine_self`.
- `Remove` asks the machine whether a phone is there, whatever this server knows, and then answers `ErrUsed`.
- `Carrier` brings both sides of a copy up, each folder by itself, and takes the connections other machines lend at port 7430, which is open only for a machine of a job. A side that is not reached is started again. `LineSpeed` is what was measured last.
- While the phone moves, its place stays: `DeletePhone`, `PlacePhone` and `Remove` of a machine of that move answer `ErrMoving`.
- A machine removed as lost takes its phone along, unless a move left an old side elsewhere: the way back needs the row. `PlacePhone` answers `ErrKept` until the owner decided.
- `DeletePhone` deletes the phone where it is. Nothing moves one. `Forget` drops the key, its copy and the term.
- A machine becomes an exit only while the phone's network has room for one more (`Options.Room`, `machines.ErrExits`).
- The machine of the phone reaches `wire.PortEgress`, and nobody reaches another port but the one for orders.
- What a machine said last is kept in its row and shown while it is away, and the networks around it stay known.

## The main machine

`main.go` is the `handover.Ground`: orders for the machine that takes the place, a term for it, and port 7440, open for that machine alone until the door is closed. `MainNews` tells the other machines where the next main machine will be, beside where this one is, so that they find it by themselves.

`taking.go` is the `machines.MainTaker` and `ServeNewer`. Its state is `taking.json` beside the term, in no backup.

- Rows of other machines without a `term.json` mean a restore: the server `asks`. Its term is zero, and `remote` gives no order without one. Without the main key the tunnel does not open at all.
- `TakeOver` writes the state, then the term, then the row `machine_main`. A power cut between any two begins again at the question or goes on.
- A machine of the backup gets its first order only after `compare` looked at what it says it holds, asked anew after the owner's word. What runs there as the backup has it is written into the rows as wanted before that, or the first orders would turn it off.
- `Held` is true for a phone or an app while nobody knows which one is it: an answer is missing, or a machine that did not come yet may have it. A held phone is `wire.ErrAway`, for `Place`; no job begins for a held app, and no old side of it is deleted.
- What is taken gets the placement the machine has, and the counters go above the highest one heard. What is left is stopped there and never deleted by itself.
- Taking one turns off the one the rows have elsewhere first, also on this server. Every other one is `leave` from then on and turned off, also on a machine that comes later and whatever the backup says. The owner can still take it instead.
- A machine that never obeyed this server and names a higher term with a proof brings it back to the question. One that did obey means that another server took over: `giveUp` writes `replaced` into the role file, tells the owner and calls `Options.Replaced`, which ends the server.
- Where this server stands goes into `machine_self.addresses` when it changes, so a backup carries it, and each helper names the last places of its main server (`wire.Facts.Mains`). The lost server is told at all of these every 15 seconds for 30 days, also after one of them answered, until one it wrote down itself does; an own address is never asked. `MainTaking.Lost` lists them, and without any the owner has to keep it off. Only a sealed answer counts as heard. Once it is `replaced`, `handover.HearNewer` answers for it. The server the role was taken back from is told in the same way (`tellOther`), at every address it can have. One that is here as a helper needs no word.
- `Meet` (`meet.go`) is the other half: a server that gave orders before asks the machines whom they obey, before anything else of it begins, and orders nothing meanwhile. One that knows of no later server ends it, one that proves a later one replaces this server at once, and after the given time it goes on alone. `internal/app/meets.go` runs it. A place outside this machine that was read and names no later server ends it too, after 5 s for the machines.
- A note in each shared backup place (`note.go`, `Options.Notes`) says which server is the main one: its term, where it is found and the highest number of the phone, sealed with the main key (`wire.SealNote`). `Meet` reads it at the start and `lookAtNotes` once a minute, with one small file and no lock. A later term replaces this server. An older one is overwritten, and its addresses are where the lost server is told. What was not made with the main key counts as no note.
- `Doubts` is true when nobody could tell whether another server took over: this one has other machines, none answered, no place outside this machine did, and its address at home is not one it wrote down. A helper that is only off changes no address, so its owner is not asked. `internal/app/meets.go` then begins nothing until a helper or a place answers, or `popcan take-back --the-other-is-off` was run. Not covered: a lost server that is back at its old address in a network the new one does not reach, with every helper silent.
- `phone.json` beside the term has the highest number the phone was given, also from notes. The fleet asks `PhoneHighest` before it starts a phone whose number in the database is lower.
- The phone of the lost server is among the things of `MainTaking` until it ran once, also after `GoWithout`.
- While a machine proves a later main server, `TakeOver` answers `ErrLater` until it is told `again`.
- `GoWithout` after the take-over keeps the machines that are there and only did not obey yet.
- `Options.Taken` runs once in each run of the server after the owner's word. A lost app that has a higher placement than in the backup is back, and counts as answered.
- `Options.Stores` are the places of the lost server that are not used yet, with the reason, and `Options.CopyOf` says what is known of the copies of a missing app. `tellNoCopy` tells the owner once which of those to be brought back have none.
- `BringApps` (`lost.go`) turns server apps on and brings the missing apps back one after another from their newest copies (`Options.Bring`). An app without a copy is never started empty, and one whose leftovers on another server are newer than its copy waits for the owner. That is looked at again right before each app. One whose leftovers lie on a server that has not come yet waits with the code `side`, until that server came, was given up, or the owner answered for this app. After `GoWithout` the apps of the machines that are gone belong to this one.
- What an app left behind when it moved to the lost server is `older`: it asks nothing, stays 30 days and can be taken instead also after the copy is back.
- `chance.go` has the one answer to whether the copy of an app may come back now: `chanceOf`. `Held`, `BringApps`, the clock, the single answer and the start ask it, and none of them decides on its own. An older side or an older copy is `copyAsks` until the owner names one. An answer that meets a running job (`ErrSettles`) stays in `taking.json` and each round tries it again. What the page says of an app that waits (`reads`, `asks`) comes from the same function with the last look at the copies, and decides nothing.
- A server that never had others is past the question at once: the page of the restore asked already whether the old one is off.
- `Options.Takes` comes before the term: the panel gets the address of this machine when that of the backup is only numbers. What the lost server had is in `taking.json` by then.

## Apps

`AppMachines`, `Apps`, `DialApp` and `AppsRoom` are what `internal/serverapps` needs of the machines. A machine is told whether it runs apps and which address of its own they must be kept from (`wire.Wants`) when it joined, when the switch of apps changes and after each new connection. A machine that was told so and has no engine yet is `Starting` for up to 2 minutes: its facts are asked each second, its problem is `starting` instead of a lack of room, and `AppsReady` waits for it. A machine an app is on, or its kept data, is removed only as a lost one; the transaction that removes it looks again.

## Clocks

`Options.Now` is the clock of codes, notices and rows. Whether a machine is away is measured on the real one, as the tunnel does.

## Not proven

Two real servers, a proxy before the panel, and an update of a machine that runs in a container.
