# asks

Questions, confirmations and payments for the owner (DECISIONS 139). One request is one row in `owner_asks` and, when it waits, one Inbox item.

## Flow

1. `Request` first looks for the owner's own yes to the same request: in the run this one goes on from, or in the chat. Then the policy decides: confirmations follow `Policy.Auto`, payments `Policy.Pays` and its limits, questions always ask.
2. What goes ahead by itself is stored as allowed, audited (`auto-approve`, `auto-pay`) and recorded in the Inbox. If it cannot be stored, nothing goes ahead.
3. Otherwise the owner answers in the Inbox, or on a card through `Answer`. `Resolved` settles the row either way and `OnClosed` tells `internal/app`, which goes on with the run or chat.

A request lives an hour, or a day when nobody watches. At most 20 of one caller wait at once.

## Guarantees

- `bind` hashes everything the owner is shown and the action behind it. Another amount, currency, recipient, step, parameter or skill version needs another request.
- A yes is used once: a run adopts it with a conditional update, a chat marks it used. It is good for an hour.
- The day's limit is checked and the payment stored under one lock, so payments at once do not pass it together. A repeated step of a run does not count twice.
- An unknown amount or a currency other than the policy's is never within a limit.
- A request with a `Limit` (a message above a sending limit, DECISIONS 148) always waits for the owner, whatever the switches and standing grants say. The limit is shown and not hashed. `Once` makes its yes good for one call, also inside the run, while a no stays a no for that whole run; `Answered` looks that yes up without asking.
- A card's code is random, kept only as a hash in memory, tied to one request and one token, good for one try within 15 minutes and compared in constant time. The audit (`ask-allow`, `ask-deny`, `ask-answer`) names the token.
- `Answer` can allow once, refuse or answer this one request. It never makes a standing grant.
- `Caller.OnlyOwner` (chats API clients open, DECISIONS 145) skips automatic approvals, automatic payments and standing grants: the owner answers each request.
- Audit targets hold ids and amounts, no text.

Fuzz target: `FuzzAnswer`.
