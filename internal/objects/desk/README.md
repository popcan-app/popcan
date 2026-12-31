# desk

Storages, buckets and keys: the tables `storage_*`, what the gate reads from memory, and what the panel sees of storages and buckets. The tables are read once; after that memory and disk change together, and a change is on the disk before it answers.

- **A bucket has two names.** The app knows `<app>-<slot>`, which never changes. The one there is the same on a storage of the owner; at a provider, where names are taken worldwide, it gets a random ending. A name that turns out to hold files of somebody is left alone and another one is taken.
- **What is made is written down first.** A bucket or a storage that was cut in the making is gone on with by `Run`, never made twice.
- **`Switch` is one transaction** with what the mover adds, then a flush, then memory. When nobody knows whether it is on the disk, the gate finds no bucket, so nothing is read or changed there until a flush and a new read succeeded.
- **`Run` looks after each storage alone**, so one that hangs keeps no other waiting: it starts the program that does not run, brings the image of this release and goes back when that one does not work, asks for signs of life, measures, and flushes the disk after writes. A storage of the owner is asked every 30 s, a provider every 6 hours and every 5 minutes while it is away, since each question costs there.
- **A bucket is full** when its storage has less than `own.Floor` free. Reading and deleting go on.
- **A test of a storage runs beside the request** and is kept in memory for an hour. Only one that passed can be added, with exactly the keys it was made with. New keys have to open every bucket that is there.
- **Another server after a restore:** buckets are `unseen` there and closed until the owner says which side holds the files. The mark an ended move left (`Moved`) tells where they went. Until then none of its files count as old. When the owner says that the new side holds, the other one is listed among the old files like one a move left.
- **An app that is put away takes its buckets and keys along**: `internal/serverapps` hands the rows over with its own, and `owners` reads them again where the desk needs to know whose they are.
- **Two storages with one address outside are one place** (`objects.SamePlace`): a real bucket belongs to one app through either, and a second key for the same single bucket is refused.
- **A bucket that was never made ready** goes without its files: they are not from an app.
- `HasBucket` keeps backups out of the buckets of apps, `Options.InBackups` the apps out of those of backups.
- The runtime has to be able to flush its disk (`Flushes`); where it is not, no storage is made.

`real_test.go` runs against the real program from `mise.toml`: from the test to the end, full, slow, gone, back, and against servers that are no storage.
