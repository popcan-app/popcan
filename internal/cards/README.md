# cards

The pages of the cards Popcan shows in a chat (MCP Apps, DECISIONS 137). `make web` builds each `web/src/cards/*.entry.tsx` with `web/cards.build.ts` into one self-contained `static/<name>.html`, which git ignores and the binary embeds; `internal/mcp` serves them as `ui://popcan/<name>`.

## Guarantees

- `HTML` answers only the names in the package's list, so a resource address never becomes a file path. Without `make web` it answers a page that says so.
- A page loads nothing: script, styles and strings are inline, pictures arrive with the tool's result as `data:` URLs, and its own CSP closes every outside address even under a host that allows them. The build fails on `@import`, `@font-face` or an outside `url()`, on a second script file, above 1 MiB, and on an npm package missing from the panel's licence report.
- A page holds no data and no secrets: it is the same for every client, and what it draws comes from the result of a tool the client was allowed to call.

## Adding a card

1. A React component over `CardProps` in `web/src/cards`, its `<name>.entry.tsx`, a line in `CARDS` of `web/cards.build.ts` (`plain: true` to show Markdown's code without grammars) and one in `web/src/cards/chat-cards.tsx`, so the panel's chat draws it too.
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

## The widget and page cards

Live views of what exists (DECISIONS 212), for the owner's session and `dev` tokens: a lite token or a client chat is never offered their tools, so it has neither the tools nor the pages.

- `widget` (`widget_show`, `widgets.read`): a widget as the Overview draws it now, in one size, from `widgets.Render` (the phone snapshot: the tree without secrets, the ids of its taps, its version). Who sees which widget is `widget_preview`'s rule: the maker, the owner, and agents of the owner for a widget a skill draws.
- `page` (`page_show`, `data.read`): a page a skill draws, with its params, from `pages.Get` for the owner's session (a set never drawn answers `waiting`) and `pages.Peek` for everyone else (a set not kept drawn is refused, DECISIONS 214). Pictures are swapped for data URLs block by block, so a widget deep in tabs keeps its own depth budget. Text, headings, pictures, buttons, grids, tabs and widgets are drawn; tables, questions to the agent, captures and buttons that take fields or picked rows say to open the page in Popcan.
- Both read themselves again every 15 s while they can be seen, for half an hour or until three reads fail (`watchLive`), and say when they were read; a card hidden past its half hour stops without another read.
- A widget button that takes fields is not pressed in a card: the widget card says to open Overview in Popcan, a widget inside a page card to open the page (`cardPress`).
- Presses: `widget_tap` and `page_press` (`GroupCard`, `widgets.write` and `data.write`) call `widgets.Tap` and `pages.Press` only for the owner's own session (`ErrOwnerPresses` for anyone else, DECISIONS 141), with a key per press; a press that opens a page answers its address. The panel's chat draws the same components (`LiveWidgetView`, `LivePageView`) but reads and presses through `widgets-render`, `widgets-tap`, `pages-get` and `pages-tap` with the panel's session, since a card's tool there runs as the agent.
- The ids of presses are the real ones only in the card of the owner's session; the text for the model and everyone else's card have numbered ones when the widget holds a hidden value, and always for a page.
- Pictures under `/media/` come as `data:` URLs beside the answer, as for `widget_preview`.
- Size: the page card's Markdown shows code plain, without the grammars and the code block's tabs (`plain` in `CARDS`, `web/src/cards/plain-code.tsx`, which keeps the kit's line cap and takes its words from the page), or it would not fit 1 MiB beside the widget kit; its tabs are plain buttons for the same reason. The page card is about 22 KiB under the cap, so growth of the widget kit or of Markdown breaks its build first (DECISIONS 214).

## The variants card

`variants` (`variants_propose`, `variants_list`, DECISIONS 217, 220): each variant's note, every size of its widgets and its pages (drawn still, nothing to press) from the fixture, or its problems. Its buttons call `variants_choose` with the variant's commit and appear only when the result says the caller is the owner's session (`canChoose`) and never on a broken or unnamed variant; otherwise it says to open the module in Skills. After a choice the card tells the model through `ui/message`. The panel's chat chooses through `skills-variant-choose` and then sends the chat a message as the owner, so the agent goes on; Skills shows every waiting set of a module above its History and says whose draft the choice became.

Strings of a card are named whole (`t("cards.run.lost")`, a map for a set): the page carries only the keys found in its script.
