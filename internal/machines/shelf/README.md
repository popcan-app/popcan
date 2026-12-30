# shelf

A place for backups on another machine of the same Popcan, at `wire.PortShelf` in the tunnel. Not built yet: every call answers `ErrNotBuilt`, and nothing listens at that port.

What the machine with the shelf has to hold to, whatever the main one asks:

- It adds and reads. A file that is there is never replaced.
- What the main machine deletes moves aside and stays for `Stays` by the clock of this machine. Only locks go at once. No message changes that rule.
- One part in `FreePart` of its disk stays free.
- Leaving Popcan, or becoming the main machine, deletes no shelf.
- Its owner can write the shelf out as a folder at that machine, for a new server that has no link to it.
