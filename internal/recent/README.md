# recent

The one list of agent chats and skill runs, newest first, that the Tasks page shows and turns the pages of.

- `Service.Page` reads one page of each and merges them by time and then id. A chat stands at its last change, a run at the time it was queued. `Page.Next` is the place after the last item; asking with it goes on from there, whatever came meanwhile. A chat that moved up between two pages can be in both.
- It has no rights of its own. Chats need `agent.read` and runs `skills.read`, as in `agent-chats` and `runs-list`, and a token sees only the runs it started. A token without one of the two gets the other half. Whether a chat waits for the owner is said only to a caller with `inbox.read`.
- An item names what a row shows. Steps, logs, results and messages stay with `runs-get` and `agent-chat-get`.
