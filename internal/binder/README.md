# binder

Which binder driver a host's kernel has, read from `/proc/devices` and `/proc/misc`, which a container sees as the host does. `internal/devices/docker` starts phones by it and `internal/doctor` reports it, so the two never disagree; `binder_driver` in `deploy/install.sh` reads the same files, and `go test ./deploy` compares both.

- A `binder` major in `/proc/devices`: binderfs. Every container that mounts one has a binder of its own.
- `binder`, `hwbinder` and `vndbinder` in `/proc/misc`: a driver without binderfs (Debian). The host has one binder (`Driver.Shared`), and the installer keeps its nodes in `NodesDir`.
- Fewer than three there is `ErrPartial`: the module was loaded without `devices=binder,hwbinder,vndbinder` and only a reboot helps. Nothing is `ErrMissing`.

`Driver.ID` names the numbers a container was made for; they change between boots (DECISIONS 224, 235).
