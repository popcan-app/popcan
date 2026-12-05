# agenttools/terminal

The partial terminal on devices (PLAN §10.4.1, SEC-13): a closed catalog of commands (`Catalog`) with typed parameters, never a shell string. `Build` turns a command id and named arguments into an `agenttools.Command` with positional arguments (empty strings for omitted optional ones) after checking every parameter: enums from the catalog, package names, setting keys (`[a-z0-9_]`), integers in range with no leading zeros, and paths under `/sdcard` without `..`, globs, quotes or shell metacharacters. Unknown commands and parameters are refused.

`Run` refuses mutating commands unless the caller allows them, sends the command through `Devices.Shell` (the device API maps each id to its own operation; until it does, the answer is `ErrUnsupported` or `ErrUnavailable`), and caps output at 256 KiB. `su`, `sh`, `run-as` and root paths are not in the catalog and cannot be built.
