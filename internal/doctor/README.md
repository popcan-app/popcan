# doctor

Host checks for `popcan doctor` and the Settings → Server page: binder, `/dev/dma_heap/system`, the Docker socket, cgroup v2, `nft_tproxy` and available memory. Checks read the host through a `Probe`, so they are pure and tested with a fake. A `fail` means devices cannot run; a `warn` means a feature is degraded. Output order is the order of `Checks()`.
