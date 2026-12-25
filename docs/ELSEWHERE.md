# The containers on another system

Popcan is made for a machine of its own with Alpine 3.25 ([INSTALL.md](INSTALL.md)), and only that is tested and supported. Everything it consists of is a container, though, and may run on another Linux. This page names what they need. Nobody answers questions about it, and an update may break it without notice.

- **Kernel:** binder with binderfs, as a `binder` or `rust_binder` line under the character devices of `/proc/devices`. Debian builds binder without binderfs, which does not work. Also pressure stall information (`/proc/pressure`), cgroup v2 and the modules of [popcan.conf](../host/root/etc/modules-load.d/popcan.conf).
- **Engine:** Podman 5 or newer as root, with `netavark` on `nftables` and `catatonit`, and the settings of [popcan-engine.conf](../host/root/etc/containers/containers.conf.d/popcan-engine.conf). Where AppArmor is on, use `runc` instead of `crun`. On Docker, external agents do not start at all.
- **Socket:** a group that may open `/run/podman/podman.sock` and enter `/run/podman`, also after Podman made the socket anew. [popcan-podman-sock](../host/root/usr/local/sbin/popcan-podman-sock) does that for the group `docker`.
- **Start:** [popcan-server](../host/root/usr/local/sbin/popcan-server) starts the server from the settings in `/etc/conf.d/popcan` ([popcan.conf](../host/popcan.conf)) and needs a shell, `ip` and `getent`. Something has to start the container `popcan` after a reboot.
- **Remove:** [popcan-uninstall](../host/root/usr/local/sbin/popcan-uninstall) knows every container, volume and network Popcan makes.

The phone is no wall between Android and the machine: read [what its container protects](INSTALL.md#what-the-phones-container-protects) before you put it beside something else. Every login of the machine with the numbers 1000 for user and group can control the phone.
