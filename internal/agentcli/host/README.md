# host

Runs external agents: install, sign-in state, runs and clean-up, the same for every adapter.

## Guarantees

- `Enable` installs in the background: a container without the owner's data runs the recipe's script through the proxy, its checksum is verified, and an idle container `popcan-agent-<id>` starts for the sign-in. A failed check keeps nothing. The same recipe is not installed twice.
- States are off, installing, sign-in, ready and error. The probe's exit code is all that is read; it runs at most every few seconds while someone waits.
- `StartSignIn` runs the CLI's own sign-in command in a container that ends with it and returns the one thing it looks for in the output: an https address on a host the adapter names. `FinishSignIn` writes the owner's one-time code to the command's input. For a CLI that prints the code itself, the answer has the code too and the sign-in ends on its own; one that fails or runs out of time is in `Status`. One sign-in per agent, ten minutes, one try per code; neither the address nor the code is logged or stored.
- A run that is told the sign-in no longer works deletes it when the adapter says how, so the agent does not look ready again.
- Every container gets a way out to the hosts of its adapter and role only.
- Every run gets its own container and its own token. Both are gone when the run ends, fails, is cancelled, says nothing for 30 minutes or lasts 2 hours. `Start` kills what a previous server left.
- With `Turn.Files` a run of a CLI that can be held inside a folder has the draft in `/workspace`. Around every `skills_` and `workspace_` call, some seconds after an edit and after the container has stopped, the files are read (`workspace.Unpack`) and given to `Files.Take`, and what it answers is written back. A refused file fails the call and is named; what is refused at the end comes as `agentcli.NotKept`. A call waits briefly for the writes begun before it and is refused, once, when one does not end; later syncs leave such files out. An archive that cannot be read changes nothing. If the files cannot be opened, the run goes on without them.
- A read or write of a file that worked outside `/workspace` ends the run. `Glob` and `Grep` name no file and are not checked.
- Output is untrusted: lines over 16 MiB are dropped, 1 GiB ends the run, nothing is logged, and errors are this package's fixed messages.
- Bun is the only package manager (DECISIONS 219): the install writes `npm`, `npx`, `pnpm`, `pnpx` and `yarn` into `.popcan-shims` of the program volume (`Shim`), which comes first in every run's `PATH`. Common commands become Bun's (`npm i <name>` is `bun add`, `npm install` is `bun install`, `npm uninstall` is `bun remove`, `npm run X` and `yarn X` are `bun run X`, `npm test` is `bun test`, `npx`, `pnpx` and `yarn dlx` are `bunx`); anything else exits with 1 and says to use Bun, and without `bun` in the container a shim exits with 127. The shim is part of the install stamp, so a changed shim installs again.
- `Disable` removes the containers and the program; the volume with the sign-in goes only when asked. `Forget` deletes the CLI's past conversations and keeps the sign-in. `Reset` removes everything.
- The sign-in is in the volume `popcan-agent-<id>-home` and nowhere in Popcan's data directory, so backups, exports and the agent-data page cannot hold it.
