# osupdates

What updates of Alpine and its kernel wait on each machine Popcan runs on, which of them close known holes, and the press that installs them. The work itself is done by root with `popcan-system` ([host](../../host/README.md)); this package reads its report and gives it a word.

## Guarantees

- `Parse` reads the report of root line by line, 128 KiB and 500 packages at most, and leaves out what does not have the known form. Reports of other machines come through `internal/machines/wire`, which checks them.
- A wish is one of three words and a number that only grows. Root does each number once. No name, version or text goes to root. A wish nobody took up for two minutes is `lost`.
- Holes come from `secdb.alpinelinux.org`, `main` and `community` of the machine's branch, at most once a day and only while updates wait; after a failure again in an hour. The connection goes to public addresses only and follows no redirect. A hole counts when the version here is older than the one that closed it and the waiting one is not (`version.go` compares as `apk` does). Alpine lists nothing for `linux-lts`.
- `Install` refuses while a backup, a move or work on the phone or the apps goes on. `Restart` refuses that too, and what it would cut off (phone in use, call, chat, run) unless the owner says `anyway`. `RestartQuiet` hands it to the job `machines` of service time.
- `Due` never names a kernel the machine already went back from, unless the owner asked.
- `setup` says why `setup.sh` is due on a machine: `parts`, `settings`, or `files` when its report has no such line, so that its scripts do not renew themselves yet (DECISIONS 567). A word that is not known counts as `files`.
- The owner is told once in the Inbox of each hole, each new kernel, each way back and each setup that is due; one that was done and is due again is told again. What was told and the list are in `system-updates.json`; without the file both are made anew.

API: `system-updates` (scope `settings.read`), `system-updates-check` (owner's session), `system-updates-install` and `system-machine-restart` (owner signed in recently).
