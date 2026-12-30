# objectstest

Fakes of every seam of `objects`, all in memory.

- `Store` is a storage: an `objects.Client` with fingerprints, conditions, parts and old versions of nothing. Its `Faults` are what real storages do wrong: a write that happens after its error, a list that comes late, fingerprints of another form, a slow `Complete`, no answer.
- `World` holds storages, buckets and keys, and is `Table`, `Storages`, `Clients` and `Desk`.
- `Gate` watches, holds and switches like the real one and counts nothing else. `Inside` writes through it.
- `ForApps` and `Inward` note what they were asked.

A fake is not the judge of the real part: signatures, bodies on the wire and flushing are not in it.
