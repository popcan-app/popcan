# Requirements for one phone

What a host needs to run Popcan with one phone (`ghcr.io/popcan-app/device:16`, one display, no resource cap on the phone), measured on throwaway KVM virtual machines in December 2026. Only x86_64 was measured; arm64 is not covered here. The machines ran Alpine 3.24 with Podman, or Ubuntu 26.04 with Docker, set up by the installer of that time; Popcan has since moved to Alpine 3.25 with Podman alone (DECISIONS 349), which was not measured again. The rows with Ubuntu stay as a comparison.

## Tiers

| Tier            | CPU                         | RAM   | Disk                 | What you get                                                                                                                                                                                                                                                                                                                                                                                                                        |
| --------------- | --------------------------- | ----- | -------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Minimum**     | 1 vCPU, shared or dedicated | 2 GiB | 10 GB (extrapolated) | The phone boots and stays running, with limits. It is ready 18-65 s after start. On the current device image, opening a web page no longer makes Android close background apps (0-1 lmkd kills, 3-16 on the first image), but memory stalls for a few seconds instead: memory-full pressure up to 6-10 % on 2 vCPU and 19-21 % on 1 vCPU, where the CPU also sits at 100 % during that burst. Keep it to one display and light use. |
| **Recommended** | 2 vCPU, shared is fine      | 4 GiB | 20 GB                | Measured on one 2 vCPU, 4 GiB machine (Ubuntu 26.04 + Docker): the phone is ready in about 23 s, 2.4-2.5 GiB of RAM stays free, swap stays under 12 MiB, no Android or kernel kills, a page shows in 2.5 s.                                                                                                                                                                                                                         |
| **Comfortable** | 2 vCPU or more              | 8 GiB | 40 GB or more        | Ready in 18 s on Alpine (22 s on Ubuntu on the same machine), a page in 2.3 s, about 6 GiB free: room for extra displays, agents, snapshots and image updates (not measured, inferred from the free RAM and disk).                                                                                                                                                                                                                  |

Below the minimum, 1 GiB of RAM is not supported. With zram of half the RAM the phone never booted; with the installer's current zram of 150 % it boots but swaps all the time (see below).

The disk sizes are not tied to a disk type: every machine reported its disk as rotational (`/sys/block/*/queue/rotational` = 1, as virtual disks often do), whatever the provider called it, and disk throughput was not measured.

## Old processors and cheap dedicated servers

The tiers above count threads of a new server processor. An old one is slower per core, so look up its PassMark figures on cpubenchmark.net first. The one-thread figure matters most.

| One thread   | All threads (estimate) | What to expect with one phone                                                                                                               | For example     |
| ------------ | ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- | --------------- |
| 1600 or more | 5000 or more           | **Comfortable.** Phone ready in under 20 s, a page in about 2 s, 18-20 frames a second while scrolling.                                     | Xeon E3-1230 v3 |
| about 1100   | 4000                   | **Works well.** Ready in about 30 s, a page in about 3 s, 17-19 frames a second.                                                            | Opteron 3365    |
| about 700    | 2800                   | **Works, slowly.** Ready in about 55 s, a page in 5-7 s, a screenshot in 1.4 s, 10-15 frames a second. Good for tasks that run without you. | Atom C2750      |
| below 600    | below 2500             | **Does not make sense.** The live screen stutters and pages take up to 12 s.                                                                |                 |

- **Instructions:** a 64-bit processor with SSE4.2 is enough. Popcan needs no AVX, AVX2 or BMI2.
- **Memory:** 4 GiB is enough for one phone. With 16 GiB about 13.8 GB stay free.
- **Local speech:** 8 seconds of sound are written down in 2-5 s on the first row. On the slower ones it takes 14-29 s, which is too slow for talking.
- **Disk:** take an SSD. Hard disks were not measured.

Measured in December 2026 on virtual machines slowed down to the speed of these processors and without their missing instructions, not on the processors themselves. Real ones have less cache and slower memory and may be somewhat slower. Calls and more than one viewer were not measured.

## Results

Each machine ran one phone for 10 minutes after it was ready. Times are seconds from `POST /device/start`. Memory is the host's `MemAvailable` while the phone ran; swap is all swap in use (zram). "lmkd kills" are Android's low-memory killer closing apps inside the phone; there were no kernel OOM kills and no container restarts on any machine.

| Machine class           | OS                    | Ready (s) | Free RAM min / avg (MiB) | Swap max (MiB) | lmkd kills | Screenshot p50 (s) | Page text (s) | Verdict                                       |
| ----------------------- | --------------------- | --------- | ------------------------ | -------------- | ---------- | ------------------ | ------------- | --------------------------------------------- |
| 1 vCPU shared, 1 GiB    | Alpine 3.24           | never     | 387 (spot check)         | 66             | -          | -                  | -             | fails: Android never starts                   |
| 1 vCPU, 2 GiB           | Alpine 3.24           | 65.0      | 762 / 889                | 274            | 3          | 0.319              | 6.57          | works                                         |
| 1 vCPU dedicated, 2 GiB | Alpine 3.24           | 35.7      | 795 / 895                | 378            | 8          | 0.204              | 6.58          | degraded: lmkd, memory-full 15.2 %, CPU 100 % |
| 2 vCPU shared, 2 GiB    | Alpine 3.24           | 22.8      | 826 / 889                | 313            | 6          | 0.190              | 3.53          | degraded: lmkd                                |
| 2 vCPU shared, 2 GiB    | Ubuntu 26.04 + Docker | 21.7      | 838 / 935                | 328            | 16         | 0.167              | 3.91          | degraded: lmkd, memory-full 6.6 %             |
| 1 vCPU dedicated, 4 GiB | Alpine 3.24           | 33.5      | 2194 / 2351              | 11             | 0          | 0.176              | 3.71          | works                                         |
| 2 vCPU shared, 4 GiB    | Ubuntu 26.04 + Docker | 22.9      | 2423 / 2533              | 9              | 0          | 0.204              | 2.53          | works                                         |
| 4 vCPU, 4 GiB           | Alpine 3.24           | 29.5      | 2132 / 2314              | 9              | 0          | 0.208              | 8.74          | degraded: I/O-full pressure 20 % after boot   |
| 2 vCPU dedicated, 8 GiB | Alpine 3.24           | 18.0      | 6139 / 6340              | 11             | 0          | 0.161              | 2.29          | works                                         |

"Degraded" is the benchmark's own label for a phone that stayed running and ready but crossed a threshold (more than 5 lmkd kills, memory-full or I/O-full pressure above 5 % / 20 %). The API saw nothing wrong on any of them. The same 8 GiB machine on Ubuntu 26.04 was ready in 21.9 s in a 60 s check.

The one screenshot taken right after the page text showed up in the UI tree was a blank white page (address bar, no content) on both 1 vCPU, 2 GiB machines in the first runs, and in the re-bench below on four of five machines: both 1 vCPU, 2 GiB machines, the 2 vCPU Alpine one (where the text showed after 3.76 s) and the 1 GiB one; only the Ubuntu machine showed the page. A screenshot of the same tab about 12 minutes later showed example.com rendered on all five, so the page did render, but when it painted was not measured: the benchmark takes no screenshot between those two. Treat a blank first screenshot as "not painted yet", not as a failure, and do not read a paint time from these runs.

Other measurements from the first runs, the same on every machine that booted then (the 1 GiB machine booted only in the re-bench and is described below):

- The phone's cgroup uses more page cache when RAM is free (at most 1.2-1.4 GiB on 2 GiB hosts, 1.7-2.3 GiB on 4 GiB hosts and 1.6 GiB on the 8 GiB host, which still had about 6 GiB free), but its anonymous memory peaked at only 0.44-1.05 GiB. The server used at most 70-154 MiB, the sidecar 24-46 MiB, a skill runner 8-68 MiB.
- Host CPU with the phone running, averaged over the whole 10 minutes with its one page open: 3.4-7.8 %. The peaks come at boot and when a page opens: 34-53 % on 2+ vCPU, 61 % on 1 vCPU with 4 GiB, 99-100 % on 1 vCPU with 2 GiB.
- 10 of 10 screenshots succeeded everywhere, median 0.16-0.32 s, max 0.38 s.

## What fails below the minimum, and how

On 1 GiB of RAM (965 MiB usable) with the installer's default zram of half the RAM (483 MiB) the install succeeds and the disk is enough (26 % of 10 GB used), but Android never boots:

- `zygote64` asks the kernel to reserve 1.5 GiB of address space. With `vm.overcommit_memory=0` the kernel refuses any single allocation larger than RAM plus swap (here 1448 MiB): `__vm_enough_memory: ... bytes: 1610612736 not enough memory for the allocation`, and `surfaceflinger` logs a page allocation failure before that.
- `system_server` never starts. The phone container is "running", `/device` stays `connected=false`, `ready=false`, and `/device/logs` answers 503. The kernel OOM killer never fires, so nothing else says why.

`popcan doctor` fails a host whose RAM plus swap is under 1792 MiB, unless `vm.overcommit_memory` is 1 (DECISIONS 174). 1792 MiB is a chosen margin, not a measured limit: only 1448 MiB (fails) and about 2.4 GiB and up (boots) were measured.

With the installer's zram of 150 % (DECISIONS 175) the same 1 GiB machine has 1447 MiB of zram, about 2.4 GiB of RAM plus swap, so the kernel grants `zygote64` its 1.5 GiB and the phone boots: healthy after 43.5 s, fully ready (screenshot and app list) after 48.8 s, and still ready after 10 minutes. It runs by swapping all the time, though: 340,307 major faults and 323,770 pages swapped in over the 10 minutes (6-39 thousand on the 2 GiB machines), memory-full pressure up to 35.5 %, 14.7 s of full memory stall in total, `MemAvailable` down to 286 MiB, and 19.1 s before example.com's text showed (3.8-9.5 s on 2 GiB). The phone's cgroup held at most 569 MiB, 112 MiB of it anonymous; the rest of the phone sat in zram (up to 640 MiB, in 156 MiB of RAM). That machine passes the doctor's boot floor now, so the doctor warns instead of failing: "1 GiB hosts are not supported, a phone needs at least 2 GiB of RAM" (DECISIONS 181). 1 GiB stays unsupported; this was one run, with one page and no apps installed.

On 2 GiB the phone idles well, but the one page opened on each 2 GiB host set off a short memory stall, back to normal within about a minute. On the first image it also set off a burst of lmkd kills of cached apps and Chromium's sandboxed renderers (`low watermark is breached`). The device image's lmkd settings of 2026-12-19 (device DECISIONS 107 and 110) drop that watermark kill and leave cold memory to zram first; with them and the installer's zram of 150 % the kills are nearly gone and the stall is longer (see the re-bench below). That stall is why 2 GiB is the minimum and not the recommendation.

## Re-bench on the current image

The four 2 GiB machines and the 1 GiB machine above were measured again on 2026-12-19 after the memory changes: the device image with lmkd set to swap before it kills and without `traced` (device DECISIONS 107 and 110) and a 30 fps cap, and the installer's zram of 150 % of RAM with swappiness 180 and `vm.page-cluster` 0 (DECISIONS 175). Same method as above; the server was `main-a4e33a1cbf4d`.

| Machine class           | OS                    | Ready (s)    | Free RAM min / avg (MiB) | zram data / RAM (MiB) | lmkd kills | Memory-full max (%) | Full stall (s) | Screenshot p50 (s) | Page text (s) |
| ----------------------- | --------------------- | ------------ | ------------------------ | --------------------- | ---------- | ------------------- | -------------- | ------------------ | ------------- |
| 1 vCPU shared, 1 GiB    | Alpine 3.24           | never → 48.8 | 286 / 364                | 640 / 156             | - → 4      | 35.5                | 14.7           | 0.273              | 19.09         |
| 1 vCPU, 2 GiB           | Alpine 3.24           | 65.0 → 64.9  | 783 / 879                | 399 / 57              | 3 → 0      | 2.0 → 21.5          | 1.1 → 4.6      | 0.334              | 6.57 → 9.46   |
| 1 vCPU dedicated, 2 GiB | Alpine 3.24           | 35.7 → 34.4  | 844 / 951                | 444 / 67              | 8 → 0      | 15.2 → 18.7         | 2.9 → 3.4      | 0.207              | 6.58 → 5.94   |
| 2 vCPU shared, 2 GiB    | Alpine 3.24           | 22.8 → 20.2  | 839 / 932                | 409 / 66              | 6 → 1      | 3.3 → 10.4          | 0.8 → 2.0      | 0.191              | 3.53 → 3.76   |
| 2 vCPU shared, 2 GiB    | Ubuntu 26.04 + Docker | 21.7 → 18.5  | 984 / 1022               | 452 / 80              | 16 → 0     | 6.6 → 6.4           | 1.4 → 1.7      | 0.156              | 3.91 → 4.07   |

"zram data / RAM" is the most data swapped out to zram, then the most RAM its compressed copy used; "Full stall" is the total time memory pressure was full over the 10 minutes. An arrow goes from the first run to the re-bench; a value without one is from the re-bench.

- **Kills became stalls on 2 GiB.** lmkd kills over the whole boot and run fell from 6, 16, 8 and 3 to 1, 0, 0 and 0; the one kill was `.adservices`, for direct reclaim and thrashing. Memory-full pressure rose instead on three of the four: up to 6-10 % on 2 vCPU and 19-21 % on 1 vCPU, almost all of it around the page open. On 2 vCPU the full stall stayed at 2 s or less in total and the page text showed in about 4 s; on the shared 1 vCPU machine it came 2.9 s later than before (9.5 s).
- **More memory goes to zram, for little RAM.** Swapped-out data peaked at 399-452 MiB (269-370 MiB before) in 57-80 MiB of RAM (45-103 MiB before). `MemAvailable` was flat or slightly better: the minimum 13-146 MiB higher, the average 11 MiB lower to 86 MiB higher. The phone's cgroup peaked at 1188-1343 MiB (1213-1453 MiB before).
- **Unchanged on 2 GiB:** idle CPU over the first 5 minutes, before the page, was 1.9-5.1 % (2.5-5.9 % before); averaged over the whole 10 minutes, page included, it was 3.1-8.5 % (3.5-7.8 % before, the figure in the list above). Screenshots were 0.156-0.334 s at the median and at most 0.39 s, with 10 of 10 succeeding; boot to ready was the same on 1 vCPU and 2-3 s faster on 2 vCPU, within what one run can tell apart.
- **No hard failures during the run:** no kernel OOM kill, no container restart, and the phone was ready at the end on all five.
- **But Popcan did not come back after the reboot on the four Alpine machines.** Podman's own boot service starts containers with an `unless-stopped` policy before the installer's `podman-sock` service recreates the `/var/run/docker.sock` link in `/run`, so the server failed on that missing bind-mount source and the `podman` service was left stopped. The server was started by hand there for the re-bench; Ubuntu with Docker came back by itself. The installer has since been fixed (DECISIONS 193): on Alpine with Podman the server mounts Podman's runtime directory `/run/podman`, which exists before Podman starts containers. With that installer and server, a reboot of the 2 vCPU, 2 GiB Alpine machine brought the server and the phone back by themselves.

Caveats: each machine ran once before and once after, so a few seconds or a few percent is noise. Before was the phone's first boot on fresh data right after install; after was the first boot of the new image on the existing data, after a host reboot and, on Alpine, a manual start of the server. No apps were installed beyond the image's own. Only x86_64 was measured.

## Operating system

Both Alpine Linux 3.24 (Podman 5.8, kernel `linux-lts` 6.18) and Ubuntu 26.04 (Docker 29.1, stock kernel 7.0) run the phone equally well; the differences are in what the host itself takes:

| Measured                                    | Alpine 3.24                                              | Ubuntu 26.04                                            |
| ------------------------------------------- | -------------------------------------------------------- | ------------------------------------------------------- |
| Root file system used before install        | 117 MiB                                                  | 1.2 GiB                                                 |
| Root file system used with Popcan and phone | 2.5 GiB                                                  | 4.6 GiB                                                 |
| `MemAvailable` after install, phone stopped | about 215 MiB (2 GiB host) and 250 MiB (4 GiB host) more | baseline                                                |
| Installer's run time                        | 20-31 s over two runs with one reboot into `linux-lts`¹  | 136-159 s in one run (includes `apt install docker.io`) |
| Phone ready, 2 vCPU shared, 2 GiB           | 22.8 s                                                   | 21.7 s                                                  |

¹ On six of seven Alpine machines. The seventh (8 GiB) needed five runs and 86.7 s in total. Every Alpine run had the benchmark's own Podman drop-in in place beforehand (the workaround for the bug below), so the installer's new drop-in code has not been timed, or run at all, on a clean Alpine install.

The device image pull came on top: 48-143 s, depending on the provider's network. Before DECISIONS 174, Podman on Alpine 3.24 failed to start the server (`netavark: iptables: No such file or directory`) because the distribution ships its own `containers.conf`; its engine settings have been a drop-in since.

## Kernel

- **Binder (required).** Alpine's `linux-lts` has binderfs built in; `linux-virt` has no binder, so `host/setup.sh` replaces it.
- **PSI.** Android's low-memory killer inside the phone reads the host's pressure stall information. `host/setup.sh` adds `psi=1` to the kernel's command line, which takes one restart.
- **cgroup v2.** `host/setup.sh` sets OpenRC's `rc_cgroup_mode="unified"`. On cgroup v1 per-device memory and CPU limits are less precise; the doctor warns.
- **Modules:** `zram`, `loop`, `tun`, `fuse`, `nf_tables`, `nft_masq`, and `nft_tproxy` (without it UDP routes are off).

## zram and swap

The first runs used zram of 50 % of RAM with `zstd`: on 2 GiB hosts the swap in it peaked at 270-380 MiB (44-190 MiB at the lowest), compressed into 45-103 MiB of RAM; on 4 GiB and 8 GiB hosts at most 11 MiB. The installer now gives zram 150 % of RAM with swappiness 180 (DECISIONS 175). In the re-bench a 2 GiB host pushed 399-452 MiB of the phone's cold memory there, in 57-80 MiB of RAM, and lmkd killed at most one app on a page open; 4 GiB and 8 GiB hosts have not been measured with it. Do not turn zram off on a 2 GiB host: RAM plus swap is what lets the phone reserve its 1.5 GiB at boot with room to spare. A disk swapfile is not needed from 2 GiB.

## Disk

The images take about 2.3 GB on Podman (device 2.07 GB, server 104 MB, agents 87 MB) and about 3.2 GB on Docker (device 2.95 GB, server 148 MB, agents 129 MB), as each engine reports them. With one fresh phone the root file system grew by 2.4 GiB on Alpine (Podman) and by about 3.4 GiB on Ubuntu (Docker); `du` over the engine's own directory reads larger (4.3 GiB on Podman, 5.2 GiB on Docker) because it counts some layers twice, so use the file system's growth. A fresh phone's data volume is 30-72 MiB and grows with apps and their data. An image update briefly keeps the old and the new image, so it needs room for one more device image, about 2-3 GB (inferred from the image sizes; no update was run).

- Minimum: 10 GB on Alpine, extrapolated: Alpine used 2.5 GiB with a running phone. The only 10 GB machine had 1 GiB of RAM; its phone booted only in the re-bench, with 2.5 GiB of the disk used.
- Recommended: 20 GB, for one image update and apps.
- Comfortable: 40 GB or more, for snapshots and several updates between cleanups.

On the 4 vCPU machine the I/O-full pressure reached 20 % right after boot and a page took 8.7 s instead of 2.3-3.9 s on the other 2+ vCPU machines. A slower disk is the likely cause, but disk throughput was not measured.

## CPU

- **1 vCPU works.** Boot takes 36 s on a dedicated core with 2 GiB (34 s with 4 GiB) and 65 s on a measured shared one, against 18-23 s on 2 vCPU. With 2 GiB, opening a page saturates it (99-100 % busy, CPU pressure up to 44-63 % on the first image and 55-66 % in the re-bench), and screenshots and pages are slower. With 4 GiB the same page peaked at 61 % and 28 % CPU pressure, so the saturation on 2 GiB is most likely memory reclaim and zram compression rather than the page itself.
- **2 vCPU** is the recommendation: peaks stay at 34-53 %, CPU pressure about 27 % or less.
- **Shared vs dedicated:** on the same OS they were equal: on Ubuntu, 2 shared vCPU were ready in 21.7 and 22.9 s and 2 dedicated in 21.9 s. The 18.0 s of the dedicated machine came from Alpine on it, not from the dedicated cores. Idle load is low enough that shared cores are fine.
- **4 vCPU** did not help one phone: the 4 vCPU machine was ready in 29.5 s, slower than 2 vCPU, and showed the I/O pressure above.
- All machines were AMD EPYC x86_64 under KVM. arm64 was not measured.

## How it was measured

Every machine started as a fresh KVM virtual machine with Ubuntu 26.04 x86_64; most were reinstalled to Alpine 3.24 over the network first. A script then, over SSH and only through Popcan's HTTP API (no adb):

1. ran the installer with the server image `ghcr.io/popcan-app/popcan:main`, rebooting when it asked, timed it and waited for the device image pull;
2. created the owner with the setup token from the server log and timed `POST /device/start` until the phone was running, connected, healthy, answered a screenshot and listed its apps;
3. sampled every 10 s for 600 s: `MemAvailable`, swap and zram, each container's cgroup memory and CPU, host CPU, load, PSI for CPU, memory and I/O, major faults and swap traffic, restart counts;
4. at the halfway point, without pausing the sampling, took 10 screenshots and opened `https://example.com` in the phone's browser, polling the UI until the page text showed, and took one screenshot of the page;
5. at the end, read lmkd kill lines from `/device/logs`, OOM lines from `dmesg`, and disk use of the root file system, the engine, the volumes and the phone's storage, and checked that the phone was still running and ready.

The phone ran with no CPU or memory cap. Each class was measured once; the numbers show the shape, not a statistic. Extra displays were not measured. The scripts are not part of this repository.
