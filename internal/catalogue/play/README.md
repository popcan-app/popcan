# play

Google Play as an `internal/catalogue` source, through Popcan Store on the phone (`deviceapi` `store.*`), and the updates of apps that came from it (DECISIONS 164).

**Source**

- `Ready` is asked before every use and says why not: `off` (no agreement, asked first), `phone-off`, `unsupported` (an older image), `loading`, `broken`. What Google and the store answer becomes `signed-out`, `rate-limited`, `refused` or `unreachable`. No text of the phone or of Google is passed on as a reason.
- Answers are kept in memory for a short time, so that going back and forth does not ask Google again. `Reset` forgets them when the store asks Google in another way or the agreement changes.
- Calls that wait for Google go over a connection of their own (`fleet.Manager.Apart`), so nothing else on the phone waits behind them.
- Descriptions may hold HTML: they become `Block`s through `storetext`. Fields only a newer store has (downloads, stars, age, declared data, contacts, reviews) are optional, and their absence is not "none".
- A paid, removed or unfit app has a page and a reason (`NotInstallable`), and cannot be installed. Nothing here can buy.
- A link to play.google.com and a `market://` address lead to the page of the app they name. `https` only, no other host.

**Install**

- The order names the version, the signers of the page, the Android profiles and whether the app is held back from permissions. The store downloads and installs in one go; `Fixed` says from when on it cannot be stopped.
- The job's id is the store's id. After a restart of the server the same order finds the running install, or sees what is on the phone; after a restart of the phone nothing is left, which is `ErrInterrupted`.
- An install that does not move for 10 minutes ends, and one whose store lost the owner's word is stopped.
- `no-profile` is an Android profile that is gone, `main-only` an app with extra files that a profile cannot have.

**Updates**

- Only apps whose installer on record is Google Play are asked about, whichever profile has them. An app from F-Droid or a file is never in the list.
- Once in each service time (`Quiet`, `internal/upkeep`), at least 18 hours and at most 22 after the last look, so a daily window never misses a day, in batches of 50 with a pause between; outside it, only when the owner asks. "Check now" asks again after 15 minutes at the earliest, also when Google limits, and never puts the next look in service time off. After a failure it waits an hour, six when Google limits, and longer each time up to two days.
- What was found is in `play_updates` and the last look in `play_checks`, so a restart asks nothing.
- `go test` runs against `deviceapitest`.
