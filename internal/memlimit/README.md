# memlimit

The soft Go memory limits of the binaries, from what the host and the container allow. Pure: the caller reads the files.

- `Cgroup` reads a container's memory limit from the first readable of the files it is given (`memory.max`, then `memory.limit_in_bytes`); `max`, a value of 1 TiB or more, zero and anything unreadable mean none (0).
- `Server` is the limit of `popcan server`: an eighth of the host's RAM, at least 256 MiB and at most 1 GiB, or three quarters of the container's limit when that is lower; 0 (leave the runtime alone) when neither is known. It is a soft limit: the garbage collector works harder near it, nothing is refused. No environment variable changes it.
