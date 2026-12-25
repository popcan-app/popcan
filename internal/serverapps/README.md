# serverapps

The contract of the apps that run on the owner's server beside the phone (MOD-1): what the API answers (`Service`), what the service stands on, and the operations `server-apps-*` and `server-jobs-*`. The service itself is still to come. Everything is behind `serverapps.enabled`, which is off; the operations then answer 409 with the code `off`, and so they do while `Register` got no service.

## What the service stands on

- `Runtimes`: the `run.Runtime` of a machine, `ErrUnavailable` when it is away. Empty is the machine of the server.
- `secrets.Store`: the Stash. `server_app_secrets` has the ids of the entries and never a value.
- `Digests`: what a tag means now. A plan is kept with digests, so its hash, which the owner says yes to, names the very images.
- `Files`: the files of an app with their history.
- The tables `server_apps`, `server_app_plans`, `server_app_secrets`, `server_app_names`, `server_jobs`.

`serverappstest` has fakes of the first, third and fourth, `runtest.NewFake` is a runtime, `internal/secrets/memory` a Stash.

## What the service must do

- Whatever changes something writes a job and answers with it. One job runs for a thing (`app:<id>`), a second is `ErrBusy`. A job outlives the server: its step is written before it begins, and what it left behind is looked up at the machine.
- `Steps` are the steps of a job in their order. Before `switch` the old plan is the truth, after it the new one.
- `PutDraft` changes nothing that runs. Its plan is there only when no line was refused and every variable has a value.
- `Apply` takes the newest plan alone, else `ErrChanged`. What `spec.Wishes` names at an install and `spec.NeedsOwner` at a change needs `Yes` from the owner: without it the owner gets `ErrYes`, and a token's request is kept as `asked_at` and answered with `asks`.
- A removed app keeps its row, name, data and secrets. Another app of that name is `ErrTaken`; `Again` brings it back. With its data the row goes, after its secrets, which the database insists on.
- A placement comes from `ServerAppPlacementNext`, which never gives one twice for a name, so that a late order hits nothing that came back.
- Log lines and names of an app are untrusted, and its secrets are taken out of its log.

## Rights

`server.read` lists apps, jobs and logs, `server.draft` checks and keeps files, `server.run` applies, starts, stops and restarts; these four ask the owner by the answers for all agents. Removing, showing a password, agreeing, giving passwords, bringing back and stopping a job are the owner's session's; deleting data and showing a password need a recent sign-in.
