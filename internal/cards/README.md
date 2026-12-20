# cards

The pages of the cards Popcan shows in a chat (MCP Apps, DECISIONS 137). `make web` builds each `web/src/cards/*.entry.tsx` with `web/cards.build.ts` into one self-contained `static/<name>.html`, which git ignores and the binary embeds; `internal/mcp` serves them as `ui://popcan/<name>`.

## Guarantees

- `HTML` answers only the names in the package's list, so a resource address never becomes a file path. Without `make web` it answers a page that says so.
- A page loads nothing: script, styles and strings are inline, pictures arrive with the tool's result as `data:` URLs, and its own CSP closes every outside address even under a host that allows them. The build fails on `@import`, `@font-face` or an outside `url()`, on a second script file, above 1 MiB, and on an npm package missing from the panel's licence report.
- A page holds no data and no secrets: it is the same for every client, and what it draws comes from the result of a tool the client was allowed to call.

## Adding a card

1. A React component over `CardProps` in `web/src/cards`, its `<name>.entry.tsx`, a line in `CARDS` of `web/cards.build.ts` and one in `web/src/cards/chat-cards.tsx`, so the panel's chat draws it too.
2. Its name in this package.
3. `Card: &toolbox.CardSpec{Name, Calls}` on the tool and `Result.Card` in its answer; the text must say everything the card shows. A tool only the card may call gets `Group: toolbox.GroupCard` and, like any tool, its own scope.

## The sign-in card

It shows fields only when the page has `crypto.subtle`, the host calls tools and the result brought an answer code; otherwise the link to the panel. `web/src/cards/hpke.ts` seals the values (DECISIONS 138). It uses no `<form>`: a host's sandbox may block forms, and a browser would offer to keep the password.

## The ask card

A question, a confirmation or a payment (DECISIONS 139). Its buttons need the code beside the result and a host that calls tools; otherwise it shows the link to the Inbox. The amount and recipient come from the request; the title and text are quoted under the name of who asks. After a refused try the code is gone, so only the link stays.

## The run card

It reads its run again with `runs_card` (`web/src/cards/run-model.ts`: 3 s, then 10 s, not while the page is hidden, until the run ends, half an hour or three failures) and stops it with `runs_stop`. A state that may have changed is grey and says when it was read (DECISIONS 144).

## The wallet and skill-diff cards

They only show. A code appears only on a loyalty card; a diff is cut by the server and the card says so.

## The code, diff and repair cards

They only show (DECISIONS 209).

- `code` (`workspace_read`): the file as text, at most 24 KiB of it, from the line it was read at, and whether it came from main or the agent's draft. The panel highlights it with the kit's grammars and can copy it where the browser has a clipboard (not on plain HTTP); `nextLine` is where the card's lines stop, which is before the read's own end when the card cut them; the page for hosts shows it plain, because highlighting does not fit 1 MiB.
- `diff` (`workspace_edit`): the files that call named, as patches against main, word by word, unified or side by side as the owner last picked (kept in the browser when the host allows it), with the draft's problems and conflicts. Hosts get the same card without the patches (`Brief`).
- `repair` (`repair_verdict`, and `repair_card` that only the card calls, `skills.read`): the repair of the chat the card is in, with the server's status apart from the agent's verdict and whether the fix broke again. `repair_card` answers only in that chat (`chatref`), so a host outside it sees the card as it was.

Strings of a card are named whole (`t("cards.run.lost")`, a map for a set): the page carries only the keys found in its script.
