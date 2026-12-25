# apphistory

Who did what in an app, and when: one line per use, install, update, removal or changed rule, for the owner, the built-in agent, a skill, an API client or Popcan itself.

- `Use` keeps one line per app and work (`internal/work`), or per sitting of the owner (a new line after 10 minutes), and only moves its end, at most every 30 seconds. `Record` adds a single event.
- `List` merges these events with what the audit log keeps about the package (launches, stops, permission changes, removals through the API), newest first, 30 a page and 100 at most. The cursor is opaque. The audit log names a copy as `com.pkg@10`, so a copy and the main app each show their own events.
- `StartedBy` says what began a run or a chat: the owner, an agent, a client, a task, a hook, a widget, a page or a Wallet item, as a name from a fixed list. What a hook began keeps `hook` when it goes on after an answer.
- SEC-3: an event holds ids, the name of the agent, skill or client, an action from a fixed list and a code of letters and digits. Never a title of a chat, a text, a screen or an error message.
- Kept for 180 days and at most 100000 events (`Prune`); the audit log keeps its own year.
