# browsersessions

The separate sign-in sessions of the phone's browser (DECISIONS 449). Without a name everything uses the one shared session of the phone; a name keeps another set of cookies, for a second account at a site. This package keeps the list, says who may use what, and removes on the phone what is over. It drives the phone through `deviceapi` (`browser.sessions.*`, feature `browserSessions`), which agents cannot call.

- **Names.** Callers and the owner see the name they chose. The phone gets a random profile name for each session, so a new one is always empty, a name is free as soon as its session is removed, and two runs can use the same name without sharing anything. `display_*` and `default` are refused (`agenttools.Session`).
- **Scope.** `Begin` puts one run, task or chat turn into the context; the lease of an MCP client is one too. A session kept for `run` belongs to its scope alone and goes with it, also after a crash: a scope this process did not begin is over. Agents outside it neither see nor reach its pages (`Others`).
- **How long.** `run`, 1 to 365 days without use, or `always`; 30 days when a call says nothing. A later call can only lengthen it. `Keep` is the owner's word, and no call changes it afterwards.
- **`Open` makes a session, `Ask` never does.** At most 16 (`Max`); past that the error names those there are. A session whose first page did not open is given up.
- **Nothing in use is removed.** A scope holds what it used until it ends, a single call until it returns. `Remove` and a full `Clear` then answer `ErrInUse`; signing out of one site is allowed.
- **Removal is written down first.** `Tidy` deletes marked sessions on the phone, now or once it is on. When the phone comes up, and each hour, it also compares: a profile nobody lists is removed, never the shared one, and an entry whose profile the phone has missed for an hour is dropped.
- **The API is the owner's** (`/api/v1/browser-sessions`): list, keep, clear, show, remove, remove unused. Sites are host names of the cookie store; cookies never leave the phone. Titles and addresses of pages are untrusted and capped (`textcap`).

Tests use a faked clock and the fake phone of `deviceapitest`.
