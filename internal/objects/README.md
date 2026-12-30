# objects

The contract of storages, buckets and keys: where server apps keep files that speak S3. Types, seams and errors, no code of its own. While `Built` is false the operations answer 501 with the code `not-built` and the panel shows no section.

- `objects.go` is what the parts say to each other, `panel.go` what the panel asks and gets.
- **An app speaks to the gate alone** (`Gate`), at `spec.Host` with a key that never changes. `Table` says where a bucket lies now, so a move needs no new value in the app.
- **Every change of a bucket goes through the gate**, those of the panel and of cleaning too (`Gate.Inside`). A `Client` of `Clients` goes past it and is only for the move, tests, sizes and health.
- **Errors** are those of this package. None carries a word, name or address of a storage. `ErrUnclear` is the one after which something may still have happened.
- `Desk` answers when its change is on the disk. `Desk.Switch` is refused with `ErrChanged` when the bucket is no longer at the side it was seen at.
- `Client.Put` and `PutPart` send exactly the size they name and cut the connection when the body ends before. `Complete` answers only when the file is there with the fingerprint it names.
- `Secret` never prints itself; `Storage.Secret` and `Key.Secret` are in no JSON.
- `Inwards` leads a connection of an app to whoever serves the `spec.Way` it named. A new service is one more entry.

Its parts: `s3` the client and the signatures, `gate`, `desk` with the tables, `own` the program behind a storage on a server, `try` the test of a storage, `files` the files as the panel sees them, `move`, `care` with the backups, `objectsapi` the operations. `objectstest` has fakes of all seams.
