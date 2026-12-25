# typecheck

`Checker{Bin, Decls}.Check` type-checks a skill with the native TypeScript compiler. It writes the files, the declarations as `.popcan/popcan.d.ts` and a strict tsconfig to a temp dir and runs `tsc` there with an empty environment for at most `Timeout`, and returns `scripthost.Problem`s. Without a binary it is `ErrUnavailable`, which callers treat as "no type check", not as a failure.

`CheckPage` does the same for a page for visitors, one `index.tsx`, with the browser's library, the types of `popcan/public` and React's own. Those lie in the `node_modules` folder `FindReact(exe, dir)` finds: `../lib/popcan/types/node_modules` next to the binary, or the one of the repository in development.

`Find(exe, dir)` looks for the compiler next to the binary (`../lib/popcan/typescript/tsc`, where the image has it) and in `node_modules` from `dir` up (development).
