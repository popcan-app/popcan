# gitssh/gitpack

Decodes what a git client pushes: the pack, commits and trees. Everything here is untrusted input.

- Reading a pack resolves deltas, also against objects the server already has (thin packs), and checks the pack's own sum. It stops at the first limit: bytes on the wire, bytes inflated, bytes kept, number of objects, size of one file. A delta that claims more than it makes, refers to nothing or forms a loop is an error, never a panic.
- `ParseCommit` (at most 64 KiB) and `ParseTree` are strict: unknown modes, names git would refuse, double entries and wrong order are errors. Objects are named by the SHA-1 computed here, not by what the client says.
- Nothing is written to a repository: the caller gets objects in memory and decides.

`FuzzRead`, `FuzzParseCommit` and `FuzzParseTree` cover the decoders.
