# doctor

Host checks for `popcan doctor` and the Settings → Server page: binder, `/dev/dma_heap/system`, the Docker socket, cgroup v2, `nft_tproxy` and memory: `fail` when RAM plus swap is under 1792 MiB and `vm.overcommit_memory` is not 1, since Android reserves 1.5 GiB at boot and never starts there; `warn` under 3 GiB available, where one phone runs but Android closes background apps under load. Checks read the host through a `Probe`, so they are pure and tested with a fake. A `fail` means devices cannot run; a `warn` means a feature is degraded. Output order is the order of `Checks()`.
