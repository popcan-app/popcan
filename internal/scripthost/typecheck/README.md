# typecheck

`Checker{Bin, Decls}.Check` type-checks a skill with the native TypeScript compiler. It writes the files, the declarations as `.popcan/popcan.d.ts` and a strict tsconfig to a temp dir and runs `tsc` there with an empty environment for at most `Timeout`, and returns `scripthost.Problem`s. Without a binary it is `ErrUnavailable`, which callers treat as "no type check", not as a failure.

`Find(exe, dir)` looks for the compiler next to the binary (`../lib/popcan/typescript/tsc`, where the image has it) and in `node_modules` from `dir` up (development).
