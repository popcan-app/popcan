# spokencode

Turns the words a speech model heard in a call into the code that was read out. Pure functions, no model, no sound.

- `Read(lang, words, want)` returns the code, how many times it was heard and whether it is sure. `want` is the expected number of digits, 0 when nobody knows it.
- `Digits(lang, words)` returns every digit heard, for measuring models (`scripts/speech`).
- Languages: `en`, `de`, `es`, `fr`, `pl`, `ru`, `uk` (`Known`). A new one is a table in `words.go` and rows in the tests.

## What it understands

- Digits as words or numerals (`four`, `482-113`), `oh` and `zwo`, `double three`, `triple nine`, `two sevens` and `two zeros` as each language says them. Case, accents written in two parts, apostrophes and punctuation do not matter.
- Any other word ends a run of digits, and so does a pause of 1.5 s (`Pause`), unless the pieces around it have the expected length together. The same digits right after each other count as a repeat.
- A code has 4 to 10 digits. The run of the expected length wins, then the one heard most often, then the last one, because a caller corrects a mistake after making it.
- Tens and larger numbers (`forty-eight`) are not read: whether that is `48` or `408` is a guess. The digits next to one are never sure, also after an "and" (`treinta y dos`).

## Guarantees

- **Sure is narrow.** Only a code of the expected length, heard two to four times with every digit at a confidence of `Clear` or more, and no other run of four or more digits in the call. More than four readings are a model that repeats itself. Numerals written as an amount (`8.199`) count as a guess (models that write numbers down drop digits there), and so do numerals that mix single digits with groups (`7 9 10 1`) and counted digits (`two zeros`, which may be `2 0`). Everything else is a best guess for the owner to look at. An engine that gives no confidence must say so by passing 1, and then sure rests on the other rules.
- **A digit that the model left out in both readings in the same way cannot be noticed without the expected length.** That is why nothing is sure without it.
- **Untrusted input.** The words are what a stranger said. At most 1000 words of 200 bytes and 64 digits in a run are read, in linear time, without a panic (fuzzed). Nothing is logged.
