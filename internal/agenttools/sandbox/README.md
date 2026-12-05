# agenttools/sandbox

The general terminal for agents, isolated (PLAN §10.4.4). `Runner` sits in front of a `Backend` (the Docker container runner comes later; see DECISIONS) and guarantees: the sandbox setting is on, argv has 1–64 entries of ≤ 4096 valid UTF-8 bytes without NUL, at most 32 input files with clean relative names, ≤ 8 MiB each and ≤ 32 MiB in all, a timeout of at most 120 s (default 30 s) enforced through the context, and stdout and stderr capped at 256 KiB each (made valid UTF-8). With no backend it answers `agenttools.ErrUnavailable`; with the setting off, `ErrDenied`.
