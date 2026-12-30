# takes

A take is one real run of a function with everything personal replaced. It is replayed without a phone, a network or a model.

- `Cleaner` turns a recorded run (`skills.Tape`) into a take. Whatever a server or a phone answered is replaced, unless the code of the skill names it: its strings, the fixed parts of its patterns, the names of its fields and its numbers. Ids of views, classes, positions and whole numbers below 100 stay too. The same word gets the same stand-in everywhere, so that code which compares texts still works. Numbers in the id of a view that the code does not name are replaced, too: a chat has the number of a person there. JSON inside of a page, a token or another text is cleaned like any other, so its fields keep the names the code asks for. Stand-ins are never a real phone number, card or account.
- Stand-ins keep what code looks at: a total is the sum of its list again, a number that is the length of a list stays, a check digit is right, days near the run move together by whole weeks and stay in their month, a birthday soon is one soon, a picture is one pixel. What is random after that may still not fit, so `packs/check.MakeTake` tries more than one set (`Cleaner.Save`).
- After cleaning, the code runs once more over the replaced answers, and what it asks and returns then is what the take holds. `Cleaner.SameShape` says whether that run still did the same; when it did not, the take is no good and the caller says which texts have to stay. `Leaves` lists them one by one. A product of two numbers and a distance have no stand-ins that fit; there the author keeps a few.
- `Player` answers a run from a take. Reading may come in another order or be left out, but not all of it; changing something has to happen as recorded. A run that stopped before a call ends at this call and at no other.
- `FindPrivate` looks for secrets, mail addresses and numbers of cards, accounts and phones in any text. It is a second look and no proof: a person still reads a take before it is shared.
- `Parse` reads a take a stranger wrote (at most 512 KiB, `FuzzParse`, `FuzzClean`).
- `Lex` splits TypeScript into strings, patterns, names and numbers. It is no parser; `packs/check` uses it as well.

The replay itself is `skills.PlayTake`. This package imports nothing of Popcan but `workspace`, `serverapps/compose` and `traffic/sketch`, because `skills` imports it.
