# binder

Which binder driver a machine's kernel has, read from `/proc/devices`, which a container sees as the host does. `internal/devices/docker` starts phones by it and `internal/doctor` reports it.

A `binder` or `rust_binder` major there is a driver with binderfs. The second is the driver in Rust, the only one since Linux 7.4; its file system is still `binder`. Every container that mounts one has a binder of its own. Without such a major there is no binder (`ErrMissing`): a driver without binderfs, as Debian builds it, does not count (DECISIONS 349).

`Driver.ID` names the number a container was made for; it changes between boots (DECISIONS 224).
