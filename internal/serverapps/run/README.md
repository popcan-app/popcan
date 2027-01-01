# run

The contract of what runs server apps on one machine (MOD-1): interfaces, types, errors and `Slot.Check`. The suite and a fake are `internal/serverapps/runtest`. `internal/serverapps/run/podman` is the implementation over the apps' engine.

## What an implementation must do

- It runs beside the engine it talks to. The server reaches the runtime of another machine through `internal/machines`.
- Every call can be made again after a crash and ends in the same state. `Prepare` keeps containers whose plan is the one it is given.
- `Placement` grows with every move of an app. The newest one that was ever here is kept on the machine, beside what should run, and outlives `Remove`. A lower one is `ErrPlacement`, so that a late call never hits data that came back. A higher one than what was prepared is `ErrNotFound` everywhere but in `Prepare`.
- `Prepare` starts nothing and stops nothing. It makes the folders the app mounts and those of `Plan.Wanted`. An image that is not here is `ErrMissing`. `Slot.Check` is asked again, whatever the caller did.
- `Start` runs the plan prepared last, in the order of `Plan.Order` with the conditions of `Needs`. An app that runs an older plan is `ErrState` until it is stopped. With a trial it stops by itself; a `Start` without one confirms as `Confirm` does.
- `Remove` with data is `ErrState` while the app runs. Without data the folders stay for the next `Prepare`.
- `Sweep` removes the images nobody needs: neither the plans it is given, nor what is prepared or runs, nor any container. It may do nothing while images are fetched.
- `Erase` leaves nothing: no app, data, shared folder, secret or image. The placements are forgotten too. Only what lies on further disks stays there, since the owner erases each of them by its name.
- A service named in `Plan.Connect` reaches the other app's service as `<service>.<app>`, whichever of the two starts first. `Remove` of either leaves the other as it is.
- `State` is a report: it holds apps nobody asked for as well.
- Secrets are in no error, state or log line. `Line.Text` is untrusted.
- `Slot.Fill` writes secrets and the app's own address into a text. Containers depend on `Slot.Address` only when `Plan.HoldsAddress`; any other address changes nothing.
- `Slot.Given` are values Popcan gives the app, by the names in `Plan.Given`. They are secrets in every respect, and another value makes other containers.
- `ErrUnavailable` is only for what waiting can mend: nobody answers, or the machine is out of descriptors or memory for a moment. Who answered and did not do it is `ErrRefused`, which is an `ErrUnavailable` too, since the engine may be busy. A folder or a right that the setup of the machine brings and that is not there is `ErrHost` (and `WhyHost`), never `ErrUnavailable`.
- `WhyEngine` and `ErrEngine` are an engine that answers and runs nothing, `ErrRegistry` and `ErrRegistryLimit` a registry that gives no image. `AppState.Host` is the inner host a page takes when it refuses that of its visitors, `localhost` with or without a port.
- `Carries` and `Copies` (`folders.go`) are parts a runtime may have beside the contract: one side of a move, and the folders of an app into the backups and back. `Parts` (`parts.go`) are the folders a move takes, in the same order on both sides. Without them `CarriesOf` and `CopiesOf` answer `errors.ErrUnsupported`.
- `Shares` is a part too: `Settle` puts a copy that `Bring` laid beside among the shared folders. `AppState.AllShared` is what all of them hold.
- `Slot.Seat` is the disk the folders of an app lie on, the id of its file system, empty for the main one. It belongs to the placement: `Prepare` with another seat for the same placement, or while the app runs or should, is `ErrState`. While that disk is not connected whatever needs the folders is `ErrAway`, also `Remove` with data, and nothing is made in its empty place. The app ends with its disk, says `WhyAway` whether it should run or not, and one that should run starts by itself when the disk is back. `Stop` and `Remove` without data work all the same. Folders that are gone from a disk that is there are `ErrFolder`: the app does not begin empty until it gets a new placement. A runtime that knows only the main disk refuses every other seat.
- `Seats` (`seats.go`) is a part too: `Rooms` has the main disk first and every further one, also those that are away. `RoomOf` is one that is ready.
- `Hands` is a part too: `Hand` puts a file into the folder of `Plan.Takes`, `Handed` waits until the app took it away. The helper sees the folders of that app and no others.
- `Do` runs a program of the image in a service that runs, without a shell, one at a time for each app (`command.go`). `Command.Input` is a text and never binary; it is in no log, state or error, while the engine keeps `Args`. The first 64 KiB of what it prints come back, both outputs together. After `CommandTime` the answer is `ErrLate`: the program goes on, and the next one waits for its end. It is the one call that may not be repeated blindly.
- Errors are those of this package; none of the engine's comes along.
