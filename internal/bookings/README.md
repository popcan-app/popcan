# bookings

Free times in the owner's calendar and bookings of them, for pages for visitors and skills (DECISIONS 301). `internal/skills` offers it as the module `calendar`, `internal/publish` serves `Serve` on the port for pages, and `internal/app/bookings.go` is the `Desk` in front of the owner's Inbox.

- **`Options`** say when bookings are open: a zone, weekdays, a window of one day, a length, and optionally a gap, a notice, how far ahead (30 days by default, at most 180) and how many a day. `ParseOptions` refuses everything else and names what is wrong. The window is that of the clocks in the zone: a time the clocks skip is not offered, and a slot whose clock would end at or before the window's begin is left out.
- **`Free`** answers starts and nothing else: no title, no guest, no reason. Busy are all events of the calendar, the phone's too, and all bookings that wait. An all-day event closes its day in the zone unless `allDayFree` is set. A calendar too large to read in full is an error, never a guess.
- **`Book`** claims a time in one immediate transaction that looks at the calendar again, so of many at once one gets it and the others get `taken`, also across pages. Only a start that `Free` would offer can be claimed.
- **The owner confirms** unless the options say `confirm: false`. A claim holds its time for a day (`MaxWait`) or until it would begin; then the time is free again. The phone's calendar is read again right before a time is confirmed, by the owner or by itself. When it cannot be read, a booking that would confirm itself waits for the owner, and the owner's own yes counts and is followed by a notice that says so.
- **Limits** for strangers: `MaxWaiting` for a page, `MaxWaitingAll` together, `MaxMade` in 24 hours for a page, cancelled ones counted. Over a limit nothing is free.
- **The page of a booking** is `<pages address>/b/<key>/`; the key is 32 random bytes and kept as a hash. It shows the title of the page, the time and what became of it, never a name or a note. `booking.ics` is there once it is confirmed; `POST cancel` works until it begins. `GET` changes nothing, so previews of messengers are harmless. A wrong key, a booking that is over and a wrong method are the same 404.
- **The owner's calendar leads.** A confirmed booking is an event of the calendar "Bookings". Moved there, it shows its new time under the link; deleted there, it is cancelled. The visitor is not told: Popcan has no address of theirs.
- Rows are dropped 30 days after their time.

A name and a note are a stranger's words (SEC-2). They are cut and cleaned here, and agents see them only inside the frame of `internal/toolbox`. Fuzz target: `FuzzParseOptions`.
