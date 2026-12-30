# chathints

The words around a chat with an agent: its title and what the owner may want to say next. No I/O; `internal/agent` asks and stores.

- `FirstWords` is the title until a chat has a better one: the first sentence of the first message, 60 characters at most, cut at a word. Links, addresses, six and more digits in a row, long words that mix letters with digits and the owner's secrets become "…". A password in plain words cannot be recognised; the title shows no more than the chat.
- `Instructions`, `Schema` and `Material` are one small request to a model. It carries the owner's last message (1,500 characters) and the final answer (its first 1,000 and last 2,000), never what tools returned and never files. Both are framed as material, and neither can close its frame. `InText` is the same for an agent app, which takes no schema.
- `Read` checks the answer. Everything in it is untrusted text for display: one line, no control characters and no marks of direction. A title or reply is left out as a whole when it holds a link, an address, six digits in a row, a long grouped number, a word `askform.Secret` knows or a secret of the owner. A reply over 48 characters is left out too, a longer title is cut.

A planted sentence in an answer can still lead to a silly title or reply. A reply only fills the box of the panel; nothing here sends, approves or answers.

Tests: `TestFirstWords`, `TestTitlesOfAModel`, `TestRepliesOfAModel`, `TestRead`, `FuzzWords`, `FuzzRead`.
