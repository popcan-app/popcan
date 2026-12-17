# declare

Reads what a skill's declaration files (`stash.ts`, `network.ts`, `media.ts`, `backup.ts`) export and says it in plain words. It does no I/O.

- `Parse` takes the JSON the SDK's `define…` functions returned. It is untrusted: unknown fields, other apps than the skill's own, paths with `..`, hidden segments or an unknown root, and anything over the caps are refused as a whole.
- `Words` is what the owner reads before approval. `Missed` are the lines among them that the device image cannot do yet.
- `Widens` compares two declarations: a new slot, title, place, field, exit or path waits for the owner, and so does dropping a limit (an app that was offline, a camera that was off).
- `Encode` and `Decode` are the form kept with an approval. `Match` matches storage patterns, where `**` stands for any number of folders.

The same key in two skills is the same slot in Stash.
