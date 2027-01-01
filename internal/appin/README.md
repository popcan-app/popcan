# appin

What the two ways of an app into Popcan share, `internal/appmsg` for messages and `internal/appmail` for mail.

- `Line` is the listener of one way. `Take` has the form the gate hands connections over in (`objects.Inward`) and does not wait for their end; `App` says whose an accepted connection is. That name comes from the socket of the app and from nothing the app says.
- One app has 20 connections on a line at most (`MostConns`). One more is closed without a word, and the other apps do not notice. `Close` ends all of them.
- `Title` and `Text` make words of an app fit a post: UTF-8 without control characters, signs that turn the direction of a text and signs nobody sees, cut at the limits of `appposts`. Empty lines in a row become one.
- `Links` lists the addresses of a post in their order, each once, 40 at most: the ones from a field or an anchor first, then those in the text. What counts as an address is decided by `internal/msgscan`. Which of them leads to the app is the store's to say.

Words that went through here pass `appposts.Post.Check`, whatever they were (fuzzed: `FuzzWords`).
