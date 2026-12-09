# worker

`scripthost.Engine` with a process per session. `New(Options{Command, Env})` starts `Command` (`popcan scripts`) for every `Describe`, `Call`, `Test` and `Lint`; that process runs `Serve(stdin, stdout)`, which is an in-process `scripthost.Host` whose host functions, clock, random source, log and steps are answered by the parent.

Why a process: 512 KiB of `(`, `[`, `!`, `a=`, `a.a.a`, `a()()()` or `a:a:a:` overflow Go's 1 GB stack inside esbuild, and so do a deeply nested regular expression or `flat(Infinity)` at run time inside goja. Go ends the whole process on that and `recover` does not help. Repeated `let a;` takes esbuild minutes, and regular expressions with lookahead can backtrack for ever; neither can be interrupted. A scanner in front of the parsers would have to know every recursive construct of three parsers; a process bounds all of them.

## Guarantees

- Nothing a script or its source does ends or blocks the server. A worker that dies is `ErrTooLarge` (nested too deeply, memory) or, for anything unexpected, `ErrPanic`.
- Stack: `MaxStackBytes` (128 MiB) a goroutine. Heap: scripts are interrupted at `MaxHeapBytes` (512 MiB) of live heap, and the worker exits at twice that when it cannot be interrupted.
- Time: the script's own timeout applies inside the worker; the parent kills the worker one second after it, or at once when the caller's context ends. A host call that outlives the session ends it with `ErrTimeout`.
- `Lint` gives each file `MaxLintFile` (5 s) and all of them `MaxLint` (15 s). A file that is too deep, too slow or too large to check is one error at its line 1; the files after it are still checked while time remains, and the last problem says when they were not.
- At most `MaxChecks` (4) describes, lints and tests run at once; others wait for a slot or their context. `Call` has no cap of its own (`runs` has).
- A worker gets an empty environment (plus `Options.Env`, only `TZ` in the server), the working directory `/`, and no files or secrets: capabilities are checked in the worker, but host functions, grants and everything they reach stay in the parent. It exits when its stdin closes, so it never outlives the server.
- Values cross as JSON, files and parameters as bytes. A host function's error keeps its identity when the script lets it through.

## Wire format

Frames of a big-endian 32-bit length and a JSON document, at most `MaxFrame` (32 MiB). Both ends are the same binary, so there is no version. The parent sends a request; the worker sends `log`, `step` and `stepEnd` (no answer), `host`, `now`, `rand`, `checkpoint` and `stepBegin` (one answer each) and ends with `done`. A `CheckpointError` crosses as its own field of the error, so it keeps its type and location. `Lint` sends one request per file to the same worker; `Analyze` sends one request with the spec, and nesting deep enough to overflow the stack ends that worker with `ErrTooLarge`.

## Costs

Starting the binary takes about 20 ms and 27 MB on an Apple laptop; nothing is cached between sessions.
