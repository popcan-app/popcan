# attempts

Counts wrong passwords, sign-ins and keys in a sliding window of time, in memory. `internal/auth` uses it for the password of the panel, `internal/door` for the sign-ins of server apps and for keys of devices.

- `Add` comes before the check, so that many attempts at once cannot get past the limit. `Forget` takes back what was right.
- The same attempt made again counts once, when the caller can say that it is the same (`what`): a phone with an old password asks again and again and locks nobody out. Callers pass hashes, never the secret.
- A visitor is any text. One that is an IPv6 prefix of 56 bits or longer also counts for the /56 around it.
- `Limits.All` stops everybody and is only for where somebody else's attempts may do that. Without it `Limits.Keep` bounds the memory.
- The clock is the caller's. Safe for concurrent use.
