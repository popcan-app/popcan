# contacts

The address book: contacts kept by Popcan, imported from vCard files and mirrored from device address books.

- Contacts are listed by lower-cased name, then id, with keyset paging; `q` matches name, organisation, title, phones (also by digits only) and emails. At most 20 000 contacts (`ErrFull`); every field is cleaned and capped with `textcap`.
- `Import` parses with `internal/vcard` (its caps apply) and upserts by vCard UID, or by a hash of name, phones and emails when there is none, so importing the same file twice updates instead of duplicating. One transaction per import.
- Device sync goes through the `Sync` interface (nil-safe: `ErrUnavailable`, 503). `SyncNow` pulls every device's book and mirrors it: device contacts are keyed by (device, UID), updated in place (keeping the owner's favourite mark) and removed when the device no longer has them. Local and imported contacts are never touched by a sync. `PushToDevice` adds one contact to a device. `FakeSync` serves tests.
- `Export` writes every contact as vCard 4.0, in list order.
