# secrets/memory

An in-memory `secrets.Store` for tests: ids are `sec1`, `sec2`, …; `Reads` records every reader name; `Len` counts stored secrets. Nothing is sealed and nothing outlives the process.
