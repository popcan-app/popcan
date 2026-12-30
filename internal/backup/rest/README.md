# rest

restic's REST protocol, version 2, in front of `Files`: a cloud, a WebDAV server or the shelf of another machine. `Door` is the handler, `Files` in `rest.go` the contract. [doors](../doors/README.md) joins them.

What it holds to:

- **One run, one id.** `rest:http://cloud.popcan.invalid:8000/<id>/` leads to one area. The id ends 6 hours after its last request. The connection comes from the container of the run through its proxy and ends in this process.
- **Paths.** `config` and `data`, `index`, `keys`, `locks`, `snapshots` with a name of 64 hexadecimal digits. Everything else is 404.
- **Whole files.** An object goes on as it comes, with its known length, and is held neither in memory nor on the disk. Its last byte waits until the SHA-256 is the name, so what was cut or changed never becomes an object. `config` has no such name and is never replaced.
- **Answers.** 401 `ErrSignedOut`, 403 `ErrRefused`, 404 `ErrNotFound`, 507 `ErrNoSpace`: the program ends at once. 503 for the rest: it tries again.
- **The first cause** of a run is kept for `engine.Reach.Why`. One that may pass, such as a limit, is forgotten when a later request goes well.
- An object is at most 200 MiB, a snapshot 16 MiB, a key or a lock 64 KiB. A request that moves nothing for 5 minutes ends.

An implementation of `Files` waits up to 2 minutes when its cloud asks for that, then answers `ErrLimited`. No error, log or name of a file carries a token.
