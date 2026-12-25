# binder

Which binder driver a host's kernel has, read from `/proc/devices` and `/proc/misc`, which a container sees as the host does. `internal/devices/docker` starts phones by it and `internal/doctor` reports it; `binder_driver` in `deploy/install.sh` reads the same files, and `go test ./deploy` compares both.

- A `binder` or `rust_binder` major in `/proc/devices`: binderfs. The second is the driver in Rust, the only one since Linux 7.4; its file system is still `binder`. Every container that mounts one has a binder of its own.
- `binder`, `hwbinder` and `vndbinder` in `/proc/misc`: a driver without binderfs (Debian). The host has one binder (`Driver.Shared`), and the installer keeps its nodes in `NodesDir`.
- Fewer than three there is `ErrPartial`: the module was loaded without `devices=binder,hwbinder,vndbinder` and only a reboot helps. Nothing is `ErrMissing`.

`popcan-binder`, the installer's script, writes the boot id and `Driver.ID` it made the nodes for into `NodesFile` in the data directory. A container cannot see the host's `/dev`, so `Driver.NodesMade` compares that record with the boot and the driver of now; the engine is what really opens the nodes (DECISIONS 239).

`Driver.ID` names the numbers a container was made for; they change between boots (DECISIONS 224, 235).
