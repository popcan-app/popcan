# asks

Questions, confirmations and payments for the owner (DECISIONS 139). One request is one row in `owner_asks` and, when it waits, one Inbox item.

## Flow

1. `Request` first looks for the owner's own yes to the same request: in the run this one goes on from, or in the chat. Then the owner's answers decide (`internal/agentpolicy`, DECISIONS 303), payments within their limits; questions always ask.
2. What goes ahead by itself is stored as allowed, audited (`auto-approve`, `auto-pay`) and recorded in the Inbox. If it cannot be stored, nothing goes ahead.
3. Otherwise the owner answers in the Inbox, or on a card through `Answer`. `Resolved` settles the row either way and `OnClosed` tells `internal/app`, which goes on with the run or chat.

`Enter` asks whether a caller may use an app at all, before it does. `AppRules` describes the rules of one app for the panel, with what each covers and what it does not see.

An answer that comes between the card and its stored request waits for the request (DECISIONS 367).

`Follow` runs when the owner changes an answer about agents or a rule of an app (DECISIONS 316, 318). It closes the open requests the new answer decides, allowed or refused, and `OnClosed` hears of it. Such a request (`auto = 2`) is no yes: whatever goes on asks again and meets the same answers, so a payment counts once and a limit still holds. Questions, requests above a sending limit and what the owner does themselves stay open, and so does everything while agents are paused. A call repeated under a new answer closes its old question the same way. If the server stops between the item and the request, `Sweep` finishes it as a changed answer: the owner's own tap leaves their decision on the item, a changed answer leaves none.

What a question says about a step of `agentpolicy` comes from `internal/app/stepwords.go`, about a tool in an agent's chat from `internal/agent/stepwords.go`.

A question of a chat stays open for a day (`UnattendedTTL`), and the chat goes on by itself after the answer, whoever watches it: `internal/app/signin.go` waits for the end of the present turn and sends one message. A chat that reads the answer in its own call marks it told (`Tell`), so it does not go on twice, and `FirstWait` lets it wait for a question only once. `Untold` finds after a restart what no chat read.

A task has one open question: when a later run asks, the older card closes as `again`. Runs that events start (`Request.EachRun`) are each about something else, so only the same words close an older card there.

A question can be declined, in the Inbox and on a card. An answer to a request that is already settled another way answers `ErrClosed`.

## Rules per app

`Deps.Rule` is the owner's rule for an act (`open`, `send`, `pay`, `delete`) in an app (DECISIONS 156). It only narrows the owner's answers for all agents. The strictest of the answers and of all apps and acts of a request counts, and a rule that cannot be read asks. From the strongest:

1. `never`, in the answers or in the app, refuses, also over an earlier yes and for the owner's own button (`agent-policy-refused` or `app-rule-refused` in the audit).
2. The owner's own yes to this very request, then the same request that is still open.
3. `ask` in the app, a sending limit, or a caller only the owner answers: the owner is asked and standing grants do not count.
4. A standing grant.
5. The owner's answers. `allow` in the app is the same as no rule.

`sendlimits` is asked on its own and no rule here loosens it. A raw tap says nothing about what it does, so `send`, `pay` and `delete` cannot see it; `AppRules` says so in `complete` and `gaps`.

A request lives an hour, or a day when nobody watches. The owner can give it more time from the Inbox (`Extend`, called by `inbox.Service.Extend`), the same span again each time, up to a week after it was asked; only the deadline moves, never what the owner agrees to. At most 20 of one caller wait at once. Requests of callers from outside (`Caller.List`) are counted apart: 5 of one list, 25 together (DECISIONS 286).

## Guarantees

- `bind` hashes everything the owner is shown and the action behind it. Another amount, currency, recipient, step, parameter or skill version needs another request.
- A yes is used once: a run adopts it with a conditional update, a chat marks it used. It is good for an hour.
- The day's limit is checked and the payment stored under one lock, so payments at once do not pass it together. A repeated step of a run does not count twice.
- An unknown amount or a currency other than the policy's is never within a limit.
- A request with a `Limit` (a message above a sending limit, DECISIONS 148) always waits for the owner, whatever the answers and standing grants say. The limit is shown and not hashed. `Once` makes its yes good for one call, also inside the run, while a no stays a no for that whole run, and for a delete also for the same call of the same caller during 15 minutes, unless the answers let it go ahead by then (`NoHolds`, DECISIONS 306); `Answered` looks that yes up without asking.
- A card's code is random, kept only as a hash in memory, tied to one request and one token, good for one try within 15 minutes and compared in constant time. The audit (`ask-allow`, `ask-deny`, `ask-answer`) names the token.
- `Answer` can allow once, refuse or answer this one request. It never makes a standing grant.
- `Caller.OnlyOwner` (chats API clients open, DECISIONS 145) skips automatic approvals, automatic payments and standing grants: the owner answers each request.
- Audit targets hold ids and amounts, no text.

Fuzz target: `FuzzAnswer`.

## When whoever asked is gone

`Deps.Ended` says why an answer cannot reach the run, chat or program that asked; `EndedNow` looks closer before a yes counts. `EndRun` takes back the open requests of one run, `EndGone` those of everybody who is gone. The item in the Inbox keeps the reason, and a late answer is 409 `no-effect`. A yes the run never used gets the reason too. `internal/app/ended.go` decides who is gone (DECISIONS 363).
