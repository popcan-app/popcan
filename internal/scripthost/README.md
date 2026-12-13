# scripthost

`Engine` is the contract for running TypeScript modules (skills, their tests): `Describe`, `Call`, `Test`, `Lint` and `Checks`. It has two implementations that pass the same suite (`scripthosttest`):

- `Host` (this package) runs everything in the calling process. It is for trusted sources (tests, generating the OpenAPI document) and for the inside of a worker. **Never give it agent-written source in the server**: deep nesting overflows the Go stack inside esbuild, goja and the regular expression compiler, which ends the process and cannot be recovered, and some of their work cannot be interrupted.
- `worker.Host` runs every session in a process of its own; `popcan server` uses it.

`Host` runs modules in goja. Every `.ts` file is transpiled on its own by esbuild's Go API (`Transform`, CommonJS, ES2017) and cached by content hash in a bounded LRU (`NewCompiler(capacity)`). A fresh goja runtime is made for every `Describe`, `Call` and `Test`, so nothing leaks between runs.

## Modules

- An import that resolves to no file is `ErrNotFound` and `ErrScript` (so callers answer it like a script error, not a missing function) naming the module and the file importing it; a bare name other than `popcan` (`@popcan/skill`, an npm package) adds that the SDK module is `popcan` and the skill's own files are imported with `./` or `../` (`ImportHint`).
- `import … from "popcan"` (and `"popcan/test"`) is the host module: `fn`, `s`, `log`, `warn`, `step`, `checkpoint`, `assert`, `test`, `expect`, plus one object per host module the caller passes in `Env.Modules` (`http`, `image`, `devices`, `db`, `kv`, `widgets`, `notify`, …). `withApp`, `switchTo` and `atomic` of the `devices` module, when the caller passes them (`DeviceGlobals`), are also exports and globals.
- Relative imports (`./lib/x`, `../x`) resolve inside the given file set: `x`, `x.ts`, `x.js`, `x/index.ts`, `x.json`. Bare imports other than `popcan` fail with `ErrNotFound`; absolute paths, `..` escapes, dot segments, backslashes and NUL fail with `ErrBadPath`. Import cycles follow CommonJS semantics.

## The skill shape

A host `Func` may instead carry `JS`, a trusted function expression bound to its module object, so a host function can take a callback that never crosses the worker boundary (`traffic.capture`); the needs of the functions it calls are still checked.

`fn(spec, impl)` marks an export as a callable function; `spec` has `why`, `params`, `returns` (schemas built with `s.*`, which are plain JSON Schema), `needs`, `mutates`, `risk`, `timeoutMs`. `Describe` evaluates the module with every host call refused (`ErrDescribe`) and the clock frozen at the epoch, and returns `meta` plus the functions sorted by name with `needs` and `risk` sorted and deduplicated. `Call` runs one marked function with JSON params; unmarked exports and inherited names are `ErrNotFound`. `Test` runs every `test(name, f)` registered by a test file in order, at most 500, and reports each result; a timeout or internal failure stops the whole run.

## Guarantees and limits (`Limits`, defaults in `DefaultLimits`)

- Capabilities: a host function with `Need` runs only when `Env.Granted` holds that need, `*`, or a `prefix:*` wildcard. Catching the error in the script does not grant anything. A host function with `Mutates` runs only from a call made with `mutates = true` (the function's spec says `mutates`).
- Time: the whole session runs under `Timeout` (30 s); the runtime is interrupted when the context ends (`ErrTimeout`). A promise that never settles is `ErrPending`.
- Size: at most `MaxFiles` files of `MaxSourceBytes` each, `MaxHostCalls` host calls, `MaxValueBytes` for every value crossing the boundary (arguments, host results, the return value), `MaxLogLines` log lines of at most 2000 bytes, `MaxCallStack` frames.
- Memory: goja has no heap cap, so `HeapGuard` interrupts every running runtime with `ErrTooLarge` when the process heap passes its limit (`Run` polls it, and nothing is checked unless it runs; `Check` is the single step).
- Determinism: `Date` and `Math.random` come from `Env.Now` and `Env.Rand` (frozen epoch and 0 by default).
- Isolation: a Go panic inside a session is recovered and returned as `ErrPanic` (SEC-10).
- Values cross the boundary only as JSON. Script output is untrusted display text (SEC-2, SEC-12): errors carry the script's message for display, never for decisions.

`Lint(ctx, files)` compiles every `.ts`, `.js` and `.json` file on its own (through the same cache) and returns its compile errors and esbuild warnings as `Problem`s: file, 1-based line, 1-based UTF-16 column, severity, message; files with bad paths or over `MaxSourceBytes` are skipped (`Lintable`). `Host` stops between files when the context ends. `ProblemsOf(err)` reads the problems of a `CompileError`. At most `MaxProblems` (100), errors first, sorted by file, line and column; messages are capped at `MaxProblemMessage` bytes on a rune boundary with control characters replaced.

`Checks(ctx, files)` lists the `checkpoint(…)`, `checkpoint.soft(…)` and `assert(…)` calls of every `.ts` and `.js` file but tests, from the AST of the esbuild output (goja's parser, walked by reflection, at most 500,000 nodes and 2,000 checks): file, line in the source (through the inline sourcemap), kind, name (the first argument's string, else its source) and arguments as whitespace-collapsed source, per option key of a checkpoint (`*` for anything but an object literal) and `cond` for an assert. It also lists calls that move to an app (kind `app`: `withApp`, `switchTo`, `devices.withApp`, `devices.switchTo`, `devices.launch`, with the package as name when it is a string literal, else its source under `*`) and calls that need a device resource (kind `uses`: `devices.paste` is `clipboard`, `devices.text` is `keyboard`). `internal/skills` compares them before an agent's change applies on its own. A file that does not compile is an error. The worker runs it in its own process like `Describe`.

`Validate(schema, value, max)` checks a JSON value against the JSON Schema subset `s.*` produces (`type`, `properties`, `required`, `additionalProperties`, `items`, `enum`, `const`, `anyOf`, `minLength`, `maxLength`, `minimum`, `maximum`, `maxItems`), with depth and size caps; error messages never contain input keys or values.

## Checkpoints and steps (`Env.Run`)

`checkpoint(name, opts)`, `checkpoint.soft(name, opts)`, `assert(name, cond, data?)` and `step(name, fn)` are globals as well as exports. A checkpoint asks `Run.Checkpoint` with its name, options and the script's file and line (from goja's stack and esbuild's inline sourcemaps); the caller evaluates the conditions and returns the result or a `*CheckpointError` (kind, expected, observed, hint, ms, file, line). Without `Env.Run` a checkpoint is `ErrScript`; while describing it is `ErrDescribe`. A false `assert` throws a `CheckpointError` of kind `assert` without asking the caller. A top-level `step(name, fn)` asks `Run.Begin` first, which may return a recorded result to skip `fn`, and reports `Run.End` with the JSON result (none when it threw or it is larger than the value limit); a body that returns a promise ends when it settles. Nested steps and `step(label)` only label. `Checks` reads the checkpoints and asserts from the AST, including the `(0, x.checkpoint)(...)` form esbuild writes for imported names.

## Lints and types

`Analyze(ctx, files, LintSpec)` reads the AST of each compiled file (as `Checks` does, with a node budget) and reports, per `fn(spec, impl)` export and every helper it reaches (helpers of the same file it calls, methods of objects it calls as `obj.method()`, and the exports of local files it imports, followed through `export … from`, `export *` and `export * as ns`, default and named object exports included, cycles and all, up to 500 bodies; functions reached through computed keys, destructuring or values passed around are not followed): mutating host calls without `mutates`, `http.fetch` hosts outside `Hosts` (warning when built at run time), one problem per function naming every call whose need is not granted and every literal package outside its needs (`refresh calls devices.tap (lib.ts:3) and wallet.upsert (lib.ts:5), which need "devices.control", "wallet"; add them to needs`, or `to needs and meta.needs` when `MetaNeeds` is set and misses one, at the first such call in the function's own file or else at the function), `eval`, `Function` and computed `require` names, values from `Sources` (and credential-named properties) reaching `Sinks`, and actions not followed by a checkpoint, soft checkpoint or assert (warning; error for functions in `Strict`). The worker runs it in its own process.

`TypeChecker{Bin, Decls}.Check` writes the files, the declarations as `.popcan/popcan.d.ts` and a strict tsconfig to a temp dir and runs the native `tsc` there with an empty environment for at most `TypeCheckTimeout`; `ErrUnavailable` without a binary. `FindTypeScript(exe, dir)` looks next to the binary (`../lib/popcan/typescript/tsc`) and in `node_modules` from `dir` up.
