# aliasestest

SimpleLogin and addy.io in one in-process server, written from their public documentation. `New(t)` starts it and `Client()` is an HTTP client whose requests for the two services end there. `Add` puts aliases in the account, `TurnOff`, `Fill` and `Break` make it refuse, `Calls` and `Aliases` show what happened.
