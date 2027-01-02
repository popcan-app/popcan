# region

The owner's languages in order and their country, what follows from the country, and how a language finds its code in an app (DECISIONS 636). No I/O, no clock.

- **The settings** are `region.languages`, such as `ru-RU,lt-LT,en-US`, at most 10 and the main one first, and `region.country`, two capital letters. `CheckLanguages` and `CheckCountry` fit their definitions. Both may be empty: `Languages` then answers English, and without a country nothing is filled in anywhere.
- **`Propose`** fills both in from the time zone and the languages of a browser. The time zone is asked first for the country, also by its old names (`Asia/Calcutta`); a zone such as `Etc/UTC` is in no country, and then the browser's first language may name one.
- **`HabitsOf`** has the order of dates, the first day of the week and the clock of a country. `Shown` is how dates are written there. `Papers` is how a date with two readings in a paper is taken: the month first only where the country writes so in its main language and in English, the year first only in China, Hungary, Japan, Korea and Taiwan, else the day first.
- **A language is a language.** `mul`, `mis` and `zxx` are refused, and the codes `cmn` and `arb` count as `zh` and `ar`.
- **`Find`** gives a code out of the app's own list, exactly as it stands there, or nothing. First the same country, then the language alone, then the regional form that stands first. It never changes the script (`zh-HK` finds `zh-Hant`, never `zh-Hans`), and never takes one Portuguese for the other. What to do with nothing is up to the caller, and so is the next language of the owner.
- **`FindAll`** is for what an app reads in several languages at once: all that fit, and English when none does.
- **`In`** moves a language to a country, for apps that take dates and numbers from one code.

`tables.json` is written by `make region` from CLDR 49.1.0 and the time zone data 2026f, both fetched and compared with the checksums in `scripts/region.ts`. To renew it, change versions and checksums there together. It needs the internet, so `make gen` leaves it alone.
