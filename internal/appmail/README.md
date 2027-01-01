# appmail

Takes the mail of apps on the server at `popcan.internal:9003` over SMTP and hands each to an `appposts.Taker` (DECISIONS 612, 615). `New` begins to serve, `Take` gets the connections of the gate, `Close` ends them. Nothing here can send: there is no way out.

- The recipients are those of `RCPT TO`. The line `To:` is never read. Each address counts once, and the answer is the same whether somebody here has it or not. Only what is no address at all gets 553.
- 250 after the mail means that it is stored. A mail that broke off is none. 452 means that the disk is nearly full or too much comes at once, 451 that the store did not keep it, 554 that it cannot be read, 552 that it is too large.
- An app that hangs up without `QUIT` after the answer has sent its mail, and one that only connects has sent nothing.
- There is no TLS. `AUTH PLAIN` and `AUTH LOGIN` are offered for apps that insist, and any name and password will do: the socket says which app it is.
- The text is that of the HTML part when it has words (`mailparse.ParseShown`), for some apps write a plain part nobody can read. HTML, pictures and attachments go no further.

Limits: 8 MiB for a mail and 16 MiB at a time for one app, 50 recipients, 1 MiB for a line, 30 seconds for a command or for the whole mail after `DATA`, 20 seconds for the store.

`testdata/*.smtp` is what real apps said, at the versions their packs pin, and `*.eml` the mail they sent, with invented names. Of the HTML only the words, links and paragraphs were kept, and every picture is one dot, since the templates belong to those apps. `posts.json` is what becomes of them (`-update`). Fuzzed: `FuzzConversation`, `FuzzRead`.
