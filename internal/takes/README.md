# takes

A take is one real run of a function with everything personal replaced. It is replayed without a phone, a network or a model.

- `Cleaner` turns a recorded run (`skills.Tape`) into a take. Whatever a server or a phone answered is replaced, unless the code of the skill names it: its strings, the fixed parts of its patterns, the names of its fields and its numbers. Ids of views, classes, positions and whole numbers below 100 stay too. The same word gets the same stand-in everywhere, so that code which compares texts still works. Dates move together by whole weeks. Stand-ins are never a real phone number, card or account.
- After cleaning, the code runs once more over the replaced answers, and what it asks and returns then is what the take holds. `Cleaner.SameShape` says whether that run still did the same; when it did not, the take is no good and the caller says which texts have to stay.
- `Player` answers a run from a take. Reading may come in another order or be left out; changing something has to happen as recorded.
- `FindPrivate` looks for secrets, mail addresses and numbers of cards, accounts and phones in any text. It is a second look and no proof: a person still reads a take before it is shared.
- `Parse` reads a take a stranger wrote (at most 512 KiB, `FuzzParse`, `FuzzClean`).
- `Lex` splits TypeScript into strings, patterns, names and numbers. It is no parser; `packs/check` uses it as well.

The replay itself is `skills.PlayTake`. This package imports nothing of Popcan but `workspace`, `serverapps/compose` and `traffic/sketch`, because `skills` imports it.
