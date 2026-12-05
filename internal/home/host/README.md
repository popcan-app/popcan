# host

`Sampler` reads this server's load for the Overview's server card (`home.ServerReader`): CPU busy percent from `/proc/stat`, memory from `/proc/meminfo` (`MemTotal - MemAvailable`), disk used and total of the data directory through `statfs`, uptime from `/proc/uptime` and the first thermal zone's temperature.

- Every read goes through a `Probe` (`OS` is the real one), so the parsers and the sampler are tested with a fake. Files are read up to 64 KiB.
- CPU is sampled only when the Overview asks, at most once per `MinGap` (10 s); the last `home.MaxCPUSamples` (12) samples are kept. A counter that goes backwards is skipped.
- Where `/proc/stat` is missing (macOS), `available` is false and the panel shows the plain server row. Missing or malformed values stay zero; nothing fails as a whole.
