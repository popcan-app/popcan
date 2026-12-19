# Requirements for one phone

What a host needs to run Popcan with one phone (`ghcr.io/popcan-app/device:16`, one display, no resource cap on the phone), measured on throwaway KVM virtual machines in December 2026. Only x86_64 was measured; arm64 is not covered here.

## Tiers

| Tier            | CPU                         | RAM   | Disk               | What you get                                                                                                                                                                                                                                                                                           |
| --------------- | --------------------------- | ----- | ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Minimum**     | 1 vCPU, shared or dedicated | 2 GiB | 10 GB SSD          | Works, with limits. The phone is ready 34-65 s after start. Opening a web page makes Android close cached background apps (3-16 kills) and stalls memory for a few seconds (memory-full pressure up to 15 %); on 1 vCPU the CPU sits at 100 % during that burst. Keep it to one display and light use. |
| **Recommended** | 2 vCPU, shared is fine      | 4 GiB | 20 GB SSD or NVMe  | The phone is ready in about 22 s, about 2.1-2.4 GiB of RAM stays free, swap stays under 12 MiB, no Android or kernel kills, a page shows in 2.5-3.7 s.                                                                                                                                                 |
| **Comfortable** | 2 dedicated vCPU or more    | 8 GiB | 40 GB NVMe or more | Ready in 18 s, a page in 2.3 s, about 6 GiB free: room for extra displays (about 450 MiB each), agents, snapshots and image updates.                                                                                                                                                                   |

Below the minimum, on 1 GiB of RAM, the phone never boots (see below). `popcan doctor` fails such a host.

## Results

Each machine ran one phone for 10 minutes after it was ready. Times are seconds from `POST /device/start`. Memory is the host's `MemAvailable` while the phone ran; swap is all swap in use (zram). "lmkd kills" are Android's low-memory killer closing apps inside the phone; there were no kernel OOM kills and no container restarts on any machine.

| Machine class                    | OS                    | Ready (s) | Free RAM min / avg (MiB) | Swap max (MiB) | lmkd kills | Screenshot p50 (s) | Page text (s) | Verdict                                       |
| -------------------------------- | --------------------- | --------- | ------------------------ | -------------- | ---------- | ------------------ | ------------- | --------------------------------------------- |
| 1 vCPU shared, 1 GiB, 10 GB NVMe | Alpine 3.24           | never     | 387 (spot check)         | 66             | -          | -                  | -             | fails: Android never starts                   |
| 1 vCPU, 2 GiB, NVMe              | Alpine 3.24           | 65.0      | 762 / 889                | 274            | 3          | 0.319              | 6.57          | works                                         |
| 1 vCPU dedicated, 2 GiB, NVMe    | Alpine 3.24           | 35.7      | 795 / 895                | 378            | 8          | 0.204              | 6.58          | degraded: lmkd, memory-full 15.2 %, CPU 100 % |
| 2 vCPU shared, 2 GiB, NVMe       | Alpine 3.24           | 22.8      | 826 / 889                | 313            | 6          | 0.190              | 3.53          | degraded: lmkd                                |
| 2 vCPU shared, 2 GiB, NVMe       | Ubuntu 26.04 + Docker | 21.7      | 838 / 935                | 328            | 16         | 0.167              | 3.91          | degraded: lmkd, memory-full 6.6 %             |
| 1 vCPU dedicated, 4 GiB, NVMe    | Alpine 3.24           | 33.5      | 2194 / 2351              | 11             | 0          | 0.176              | 3.71          | works                                         |
| 2 vCPU shared, 4 GiB, SSD        | Ubuntu 26.04 + Docker | 22.9      | 2423 / 2533              | 9              | 0          | 0.204              | 2.53          | works                                         |
| 4 vCPU, 4 GiB, slower SSD        | Alpine 3.24           | 29.5      | 2132 / 2314              | 9              | 0          | 0.208              | 8.74          | degraded: I/O-full pressure 20 % after boot   |
| 2 vCPU dedicated, 8 GiB, NVMe    | Alpine 3.24           | 18.0      | 6139 / 6340              | 11             | 0          | 0.161              | 2.29          | works                                         |

"Degraded" is the benchmark's own label for a phone that stayed running and ready but crossed a threshold (more than 5 lmkd kills, memory-full or I/O-full pressure above 5 % / 20 %); none of them broke anything the API could see. The same 8 GiB machine on Ubuntu 26.04 was ready in 21.9 s in a short check.

Other measurements, the same on every machine that booted:

- The phone's cgroup grows into whatever RAM is free (1.2-1.5 GiB on 2 GiB hosts, 1.7-2.4 GiB on 4 GiB and 8 GiB hosts), but its anonymous memory peaked at only 0.45-1.07 GiB. The server used at most 70-154 MiB, the sidecar 24-46 MiB, a skill runner 8-68 MiB.
- Idle CPU with the phone running: 3.4-7.8 % of the host on average. The peaks (34-61 % on 2+ vCPU, 99-100 % on 1 vCPU) come at boot and when a page opens.
- 10 of 10 screenshots succeeded everywhere, 0.16-0.32 s each.

## What fails below the minimum, and how

On 1 GiB of RAM (965 MiB usable) with the installer's default zram of half the RAM (483 MiB) the install succeeds and the disk is enough (26 % of 10 GB used), but Android never boots:

- `zygote64` asks the kernel to reserve 1.5 GiB of address space. With `vm.overcommit_memory=0` the kernel refuses any single allocation larger than RAM plus swap (here 1448 MiB): `__vm_enough_memory: ... bytes: 1610612736 not enough memory for the allocation`, and `surfaceflinger` logs a page allocation failure before that.
- `system_server` never starts. The phone container is "running", `/device` stays `connected=false`, `ready=false`, and `/device/logs` answers 503. The kernel OOM killer never fires, so nothing else says what went wrong.

`popcan doctor` now fails a host whose RAM plus swap is under 1792 MiB unless `vm.overcommit_memory` is 1 (DECISIONS 174). A larger swap (`POPCAN_SWAPFILE=2G`) or `vm.overcommit_memory=1` would get past the reservation, but neither was measured and 1 GiB is not supported.

On 2 GiB the phone idles well, but every page opened in the phone's browser set off a burst of lmkd kills of cached apps and Chromium's sandboxed renderers (`low watermark is breached`) and a short memory stall, back to normal within about 40 s. That is why 2 GiB is the minimum and not the recommendation.

## Operating system

Both Alpine Linux 3.24 (Podman 5.8, kernel `linux-lts` 6.18) and Ubuntu 26.04 (Docker 29.1, stock kernel 7.0) run the phone equally well; the differences are in what the host itself takes:

| Measured                                    | Alpine 3.24                                              | Ubuntu 26.04                                            |
| ------------------------------------------- | -------------------------------------------------------- | ------------------------------------------------------- |
| Root file system used before install        | 117 MiB                                                  | 1.2 GiB                                                 |
| Root file system used with Popcan and phone | 2.5 GiB                                                  | 4.6-4.7 GiB                                             |
| `MemAvailable` after install, phone stopped | about 215 MiB (2 GiB host) and 250 MiB (4 GiB host) more | baseline                                                |
| `install.sh` run time                       | 20-31 s over two runs with one reboot into `linux-lts`   | 136-159 s in one run (includes `apt install docker.io`) |
| Phone ready, 2 vCPU shared, 2 GiB           | 22.8 s                                                   | 21.7 s                                                  |

The device image pull came on top: 48-143 s, depending on the provider's network. Recommendation: **Alpine 3.24 for 2-4 GiB machines**, where 200-250 MiB and 2 GB of disk matter; Ubuntu 26.04 is fine from 4 GiB. Before DECISIONS 174, Podman on Alpine 3.24 failed to start the server (`netavark: iptables: No such file or directory`) because the distribution ships its own `containers.conf`; the installer now writes its engine settings as a drop-in.

## Kernel

- **Binder (required).** Alpine's `linux-lts` has binderfs built in; the installer moves an Alpine host from `linux-virt` to `linux-lts`, which takes one reboot. Ubuntu's stock kernel has the `binder_linux` module in `linux-modules-extra`, which the installer adds. Without binder Android cannot start.
- **PSI.** Android's low-memory killer inside the phone reads the host's pressure stall information. Ubuntu enables it by default; on Alpine the installer adds `psi=1` to the kernel command line.
- **cgroup v2.** Every measured host used the unified hierarchy (OpenRC's `rc_cgroup_mode="unified"` on Alpine, set by the installer). On cgroup v1 per-device memory and CPU limits are less precise; the doctor warns.
- **Also loaded by the installer:** `zram`, `loop`, `tun`, `fuse`, `nf_tables`, `nft_masq`, and `nft_tproxy` (without it UDP routes are off).

## zram and swap

These runs used zram of 50 % of RAM with `zstd`: on 2 GiB hosts 200-380 MiB was swapped into it all the time, compressed into 44-103 MiB of RAM; on 4 GiB and 8 GiB hosts at most 11 MiB. The installer now gives zram 150 % of RAM with swappiness 180 (DECISIONS 175), so a 2 GiB host can push more of the phone's cold memory there before lmkd kills apps; that default has not been measured with this table yet. Do not turn zram off on a 2 GiB host: RAM plus swap is what lets the phone reserve its 1.5 GiB at boot with room to spare. A disk swapfile is not needed from 2 GiB; on spinning disks the installer skips it anyway.

## Disk

The images take about 2.3 GB: the device image 2.07 GB, the server 104 MB, agents 87 MB. With one fresh phone the root file system grew by 2.4 GiB on Alpine (Podman) and by about 3.5 GiB on Ubuntu (Docker); `du` over the engine's own directory reads larger (4.4 GiB on Podman, 5.3 GiB on Docker) because it counts some layers twice, so use the file system's growth. A fresh phone's data volume is 30-72 MiB and grows with apps and their data. An image update briefly keeps the old and the new image, about 2 GB more.

- Minimum: 10 GB (Alpine used 26 % of it).
- Recommended: 20 GB, for one image update and apps.
- Comfortable: 40 GB or more, for snapshots and several updates between cleanups.

Disk speed shows: on the machine with slower SSD storage the I/O-full pressure reached 20 % right after boot and a page took 8.7 s instead of 2.3-3.9 s.

## CPU

- **1 vCPU works.** Boot takes 34 s on a dedicated core and 65 s on a measured shared one, against 17-23 s on 2 vCPU. Opening a page saturates it (99-100 % busy, CPU pressure up to 44-63 %), screenshots and pages are slower.
- **2 vCPU** is the recommendation: peaks stay at 34-53 %, CPU pressure under 27 %.
- **Shared vs dedicated:** 2 shared vCPU were ready in 21.7-22.9 s, 2 dedicated in 18.0 s; idle load is low enough that shared cores are fine.
- **4 vCPU** did not help one phone: the 4 vCPU machine was held back by its disk.
- All machines were AMD EPYC x86_64 under KVM. arm64 was not measured.

## How it was measured

Every machine started as a fresh KVM virtual machine with Ubuntu 26.04 x86_64; most were reinstalled to Alpine 3.24 over the network first. A script then, over SSH and only through Popcan's HTTP API (no adb):

1. ran `deploy/install.sh` with the server image `ghcr.io/popcan-app/popcan:main`, rebooting when it asked, timed it and waited for the device image pull;
2. created the owner with the setup token from the server log and timed `POST /device/start` until the phone was running, connected, healthy, answered a screenshot and listed its apps;
3. sampled every 10 s for 600 s: `MemAvailable`, swap and zram, each container's cgroup memory and CPU, host CPU, load, PSI for CPU, memory and I/O, major faults and swap traffic, restart counts;
4. at the halfway point, without pausing the sampling, took 10 screenshots and opened `https://example.com` in the phone's browser, polling the UI until the page text showed;
5. at the end, read lmkd kill lines from `/device/logs`, OOM lines from `dmesg`, and disk use of the root file system, the engine, the volumes and the phone's storage, and checked that the phone was still running and ready.

The phone ran with no CPU or memory cap. Each class was measured once; the numbers show the shape, not a statistic. The scripts are not part of this repository.
