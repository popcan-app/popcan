# files

The files of a bucket as the panel sees them: lists, uploads in parts that go on after a cut, deleting, small pictures. Everything goes through `Gate.Inside`, so a move sees it like a write of the app.

- **Folders are only names with a slash.** Deleting one walks its files again, so what came meanwhile goes too.
- **Whether a file is there is asked before a write and is no condition.** A condition would mark the bucket as one that needs a storage with conditions, for good.
- **An upload is in memory** and goes on where it stopped for a day. After a restart of Popcan it begins anew; its parts stay in the storage until the bucket is removed, as nothing looks for them yet.
- The mark a move leaves is not shown and cannot be written.
