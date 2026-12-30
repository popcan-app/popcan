# agenttools/fake

In-memory `agenttools.Devices`, `agenttools.Profiler`, `agenttools.AppFreezer`, `agenttools.Switcher`, `agenttools.WebContent` (one Chromium page on display 0, every format, navigation checked with `ValidNavigateURL`, `OpenBrowser` answering that page) and `agenttools.Logs` (two entries, one with prompt-injection text) for tests and development: one phone with displays 0 and 2, profile 0 (`Personal`), a small UI tree, two apps, and a generated 36×80 PNG screenshot. Input calls are recorded (`Log`, at most 1000 entries; text is recorded by length only). `Shell` answers only `getprop`; everything else is `ErrUnsupported`. Safe for concurrent use.

`Files` is an `agenttools.Files` in memory.
