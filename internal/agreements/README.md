# agreements

What the owner agreed to for the two services in the phone's image, Google services (microG) and Popcan Store, and the keeper that holds the phone to it (DECISIONS 162).

- `current` names the version and the text id of each agreement. The words are in the panel (`web/src/pages/agreements-model.ts`, keys `agreements.<text>.*`). A change of meaning raises `Version` and gets a new `Text`; a test of the panel pins the words of every id, so an accepted text never changes under its version.
- `agreement_acceptances` keeps every accepted version with its time, text id and the id of its audit entry; `agreement_choices` keeps whether the owner wants the service. Both are written in one transaction with the audit entries `agreement-accepted.v<N>`, `agreement-declined.v<N>`, `service-on` and `service-off`, all choices of a request or none.
- `Standing.Allowed` is the one rule: the owner wants the service and accepted exactly the version in force. `Standing.Pending` asks the owner: nothing was said yet, or a wanted service has another version. A declined service is never asked again.
- `Service.Allowed(ctx, id)` answers nil, `ErrPending` or `ErrOff`. Whatever uses a service, also from background work, asks it right before the use. `Keeper.Running` also wants the phone to have reported the service on.
- `Owner` lets only the owner's own session through. `GET` and `POST /api/v1/agreements` (`agreements-get`, `agreements-decide`) have no scope and answer 403 to every token; no tool of agents, MCP or skills leads here. `agreements-decide` needs the version the page showed and answers 409 when another is in force.

- A consent (`apps`, the rules of other people's apps; `stash`, what Stash is not safe for) is a text the owner accepts that switches nothing. It has a version and a text id by the same rules, stands in `agreement_acceptances` and the audit log (`consent-accepted.v<N>`), and is accepted with `consents` of `agreements-decide`. It is not part of `pending`: the setup asks for it (`internal/setup`), and nothing on the server waits for it (DECISIONS 335).

`SaveAnswers` and `KeepSaved` carry the newest answers over a restore of a server backup: `backup.ApplyPending` writes them to `restore.agreements` before the database is replaced, and the next start puts them over the restored ones before the keeper runs.

`Keeper` alone calls `services.configure`:

- `Scan` runs every 15 seconds, after a decision and after `fleet.reconnected`, `device.ready` and `services.changed`. It reads `services.state` and switches each service on its own, those to turn off first, reading the owner's word again right before each call.
- After a start, a reconnect, a boot (image update, restored copy) and a new Android profile it repeats the wish once even when the state looks right, since the call repairs what drifted. Otherwise it calls only on a difference.
- Once the phone failed twice in a row to say its state, what it said before no longer counts and the service is shown as failed.
- A failure pauses that service for 10 seconds, doubling to 10 minutes. A decision, a reconnect or a boot ends the pause; `services.changed` does not, because a failed call sends it too.
- `Report` says what is true: `on`, `off`, `applying`, `waiting` (the phone does not answer), `old-image` (no feature `services`) or `failed` with `timeout` or `failed`. `leftover` is a microG installed on an older image before.
