# app

The composition root of `popcan server`: opens the store, builds every service, registers every API operation and serves the panel. The only package that picks implementations (MOD-4). `Build` against `:memory:` is what `popcan openapi` uses to print the spec without a data directory.

On the first start with no owner, `EnsureSetupLink` writes a one-time setup link to the console (stdout, never the log, SEC-3).
