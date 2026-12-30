# tickets

Letters from the owner to the support of popcan.app and what came back. What travels is `contracts/tickets`; `internal/link` seals, signs and
opens, so that the 12 words and the keys stay there. `internal/help` is something else, the link for a helper.

## Rules

- **Stored first, sent afterwards.** `Open`, `Write`, `CloseTalk` and `DeleteTalk` store a letter; `Run` sends it. A repeat has the same id, time and
  content. Only a letter that was never sent gets an earlier time, after a clock that was ahead.
- **Written once.** A page gives each letter a random word (`once`). Asked again with the same word and text, as after an answer that was lost, nothing new is
  written; another text under a used word is refused.
- **A letter is done when a box lists it.** Until then it goes out again after 15 minutes, 1 hour, 6 hours, then daily, for 30 days. One of the newest 50
  (`Watched`) of these days that an older box listed and the present one does not goes out again too: popcan.app lost it.
- **Listed with a reason: never sent again.** The same for one an edge cannot read (`edge`).
- **`hello`** goes out before the first letter and whenever a wanted box is missing, expired, older than the last one or does not open. **A receipt** goes
  out after messages with `new` were stored, until none is new. Both repeat at the times above.
- **The box is read** every 5 minutes while a talk is open or something is on its way, at once when Help is opened (at most once a minute) or the state
  says `waiting`, else daily while it is wanted, else never. It is wanted while a talk is open, a letter is younger than 30 days or `waiting` is set. A server that never looked for its
  ID looks once when Help is opened, since another one with the same words may have talks.
- **A box is taken over in one transaction.** A lower revision is refused, the same one changes nothing. A message is never removed because a box
  no longer has it.
- **A talk deleted by the owner** is erased here at once, texts and messages, and stays so whatever a later box says. One that popcan.app deleted keeps its copy and takes no
  text. An open talk that a box no longer has is closed as `lost`, unless a text of the last 30 days brings it back.
- **Waits.** Letters and boxes have a wait each, stored, and neither is the wait of news. A wrong clock is tried hourly. `merged` and `deleted` end
  everything for this ID.
- **The ID.** Every transaction compares the ID of the rows with that of `link_identity` and erases everything when they differ, so nothing of one ID is shown or sent under
  another. An ID that cannot be opened for a while erases nothing.
- **Deleting the ID** (`link_deletions`): 202 means only that an edge has the request. It is repeated at the times above until an edge answers `deleted`; meanwhile no letter leaves. Then
  everything here is erased. It goes on for an ID that was replaced or forgotten, whose words stay in Stash until then.
- A server without the link, or one made from a backup that waits for the owner's word (`Options.Held`), sends and reads nothing.
- **The Inbox and the menu.** `Options.Unseen` is told where the newest message is that the owner has not seen: after messages came, and after some were seen or erased. It never gets a word of them. `Unread` is the mark in the menu.
- **Checks of a topic** come from `Options.Checks` (`internal/doctor/topics.go`) and are for the owner's eyes. A letter takes only what the page sends back in `about`: ids and results, never a `detail`.

## Safety

- Only what `OpenBox` gave is stored as a message of support. No other package writes these tables.
- The routes have no scope and ask for the owner's session, so no token, agent, skill or MCP client gets in.
- Texts are plain text. Logs carry the number of a talk, kinds and codes, never a text or a topic.

## Tables

`ticket_threads`, `ticket_letters`, `ticket_messages`, `ticket_box` and `ticket_draft` are in every backup. `ticket_threads.state` has one word of its own, `sending`, for a talk no
box has shown yet, and `closed_by` has `lost`. The tests run against the fake edge and desk of `contracts/contractstest` over HTTP.
