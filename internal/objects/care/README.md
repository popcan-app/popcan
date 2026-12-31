# care

Keeps the buckets on servers of the owner with the backups, brings them back with their app, and looks after the storages. Each minute it goes round once.

- **A bucket is one thing in the backups**, named by `spec.BucketOf`, and follows the plan of its app. It is copied after each new copy of the app, so every file the database names is in it. It is read where the bucket lies when its turn comes. A copy that would leave less than the floor of the storages and 1 GiB free is not made. One that failed rests for 6 hours or until the next copy of the app.
- **With a copy of an app goes the first copy of its bucket made after it**, or the newest when there is none.
- **A restore** brings the copy beside the bucket while the app goes on, holds the writes, exchanges the two folders and lets the writes go on. Each step can be repeated and goes back with the app. On the same server the files come only when the owner asks. Those whose files are gone, as on another server, always come, and are gone again when the restore is undone.
- **The copy before a restore** is made once while the app runs and again after it stopped. No other bucket is copied in between.
- `DropBuckets` deletes what restores left beside the buckets of an app that is removed or put away.
- **Refused** while a bucket moves or can still go back.
- **Buckets at a provider are in no backup.** The panel says so.
- `Backed` is what the page of the storages says, `Forget` deletes the copies of a bucket that was deleted with its files.
- After a move Popcan itself is backed up, since an older backup names the side that was left.
- Uploads nobody finished for 7 days are ended once a day, unless the clocks of the two servers differ by more than an hour or the clock here jumped.
- The owner hears once about a disk that gets full or is, a storage that is away for 10 minutes, a bucket whose files are gone, and old files a month after a move. The first three and the bucket are taken back when they are over or what they were about is deleted.
