# weather

The weather that views can show (DECISIONS 154), from MET Norway's Locationforecast 2.0: no key, and free for any use under [its terms](https://api.met.no/doc/TermsOfService) and CC BY 4.0. `Credit` has to stand wherever the data is shown; the panel does that for every view with `weather`.

- Off until the owner chooses a place (`weather.place`, `weather.at`). Only the coordinates leave the server, with two decimals, which is about a kilometre. The name stays here.
- `Tick` asks only while something in use shows the weather (`Wanted`), not before the answer's `Expires`, at least 30 minutes apart and with up to 5 minutes added by chance. `If-Modified-Since` saves the body. After a failure it waits 10 minutes, then longer, up to 6 hours.
- One address, no redirects, 20 s, 2 MiB. `Parse` reads the answer with caps on its length and range checks on its numbers.
- `weather_cache` (migration 00298) keeps the last answer for the current place only, so a restart asks nothing.
- `Get` is the weather now, 48 hours and 9 days in the server's time zone. `Version` changes with the forecast and with the hour.

`FuzzParse` is its fuzz target.
