# opened

Which apps automations opened on the phone, so that they are closed when the automation is over (DECISIONS 640 to 644). It decides nothing about the phone and never calls it: `internal/slots` closes, `internal/app/opened.go` joins the two.

A **chain** is everything one automation does in one go: a run or a chat, the runs inside, the wait for the owner, the run that goes on afterwards and a repair that takes it over. `Task`, `Source`, `Check` and `Repair` name one. Work somebody asked for live has no chain.

Guarantees:

- `Begin` notes once, when a chain first gets the phone, what is open. Only what was not open then, or was left by an earlier chain, becomes the chain's. A chain that could not look owns nothing until `Know` could, before its next app opens.
- `Launching` notes an app before it is opened, so a server that stops in between still knows. An app another going chain opened stays that one's, and goes to the next chain that opened it too when that one is over: it is due once none of them goes.
- `Over` ends a chain and makes its apps due, also those its displays show because of a link. On a main screen the owner used meanwhile (`Owner`) only what the chain is known to have opened counts.
- `OwnerHas` takes an app from every chain: somebody opened it themselves. `Touched` does the same for the app in front on a display somebody worked on, unless the display is one of its chain: help with a sign-in is no wish to keep the app.
- `Idle` answers true only after two looks in a row without anything at work, so the moment between an answer of the owner and the run that goes on ends nothing.
- `Due` leaves out what `Soon` says is needed again within minutes.
- `Leave` ends a chain whose automation keeps its app open; no other chain closes it either.
- Everything is in `app_chains` and `opened_apps` before the call returns, and `New` reads it back.
- `Skip` names the apps that are never noted: Popcan's own and the browser of the main profile, which `internal/browsers` looks after.
