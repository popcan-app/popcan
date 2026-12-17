# npm

The install script of an agent CLI that its vendor publishes as one npm package with a program per architecture (Codex, GitHub Copilot CLI).

## Guarantees

- It talks to `registry.npmjs.org` only, through the proxy, and runs nothing from the package: no npm, no install scripts.
- The archive is pinned by SHA-256 and checked before it is unpacked; the host then checks the program itself once more.
- `Env` points programs that use the system's root certificates at the list Node brings, because the image has none.
