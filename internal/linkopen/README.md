# linkopen

Opens a link from a message in the phone's browser for the task that claimed it with `codes_wait`. The tool is `link_open`, and skills reach it as `codes.open`. The agent gets the name of the site and never the address.

`Opener.Open` goes through these rules in this order; when in doubt nothing opens (SEC-9):

1. The link belongs to the caller's work or to a later work of the same chat (`signals.Link`), and the owner still lets the caller read that channel.
2. It was not opened before. `signals.OpenLink` uses it up in one statement right before the browser gets it, so of two calls one opens it.
3. Only `https`, no credentials, and no address of this machine or a home network: addresses, local names, and names that resolve to one. The server looks the name up and never fetches the link, because that could use it up. The phone looks the name up again by itself.
4. The site is one the task worked with before the message came: it asked `mail_address` for an address there, opened it with `web_navigate` or in an app by its address, or its app sent a sign-in there. A link to another site opens only when the message came to an address made for this task.
5. A link that may reset a password, confirm a payment, let a new device in or change an email address waits for the owner (`msgscan.Risk`). No setting and no standing grant answers for them.
6. The page must end on a site from rule 4, on `https` and not at home. The address is read when the page has loaded and once more after 1.5 seconds. On another site the page is closed and the owner is asked; after their yes the link opens once more and may end there. It may be used up by then.

The owner's yes covers the site of the link and the site it ended on.

The parts of an opened address that look like a token are hidden from everything agents read for a day (`Opener.Hide`), since the page or the traffic may show them.

`Opener.OpenFor` opens the link of a mail the owner chose in the panel, in a page of its own, by rule 3 alone; a page that ends without `https` or at home is closed.

Not covered: a page that goes on to another site later than 1.5 seconds after it loaded, and addresses the browser passes on the way.
