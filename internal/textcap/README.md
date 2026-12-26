# textcap

Pure helpers that bound and clean text before it is stored or shown: `Clean` keeps valid UTF-8, drops control characters other than newline and tab and the bidi embedding, override and isolate controls (U+202A–U+202E, U+2066–U+2069), trims and cuts to a number of runes; `Line` also folds whitespace into single spaces, also where a dropped character stood between two of them; `List` applies `Line` to at most n items and drops empty ones; `Valid` checks a value without changing it; `Hidden` says whether a character between two others is one nobody sees.

Guarantees: the output is valid UTF-8 and never longer than the cap in runes; no function panics on any input (fuzzed).
