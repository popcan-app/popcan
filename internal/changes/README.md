# changes

Which events and contacts changed since a moment, deleted ones included, so that a program that keeps a copy can ask for the difference.

- A collection is a calendar (`Calendar(source, name)`) or the address book (`Contacts`). Its counter grows with every change of an object in it, never goes back, and is taken from one counter for all, so a collection that was gone and came back never repeats a number.
- Nobody has to remember to count: triggers in the database (migration 00422) note an event or contact that is added, deleted, moved to another calendar or gets another ETag. A write that changes no byte of the object changes no counter.
- `Since` lists each changed object once, in the order of its latest change, at most 1000 at a time; `Page.State` is what to ask with next, also when there is `More`. After 0 it lists all that is there at once and no deleted ones: a state in the middle of that list could be from before deletions that are forgotten.
- Deleted objects are remembered for 90 days and at most 100,000 of them (`Prune`, called by `internal/housekeeping`). A state from before that, or one that was never given, is `ErrStale`: the asker reads everything again.
- A restored backup brings an older counter back. Whoever hands these states to other programs has to make them unlike the ones from before.
