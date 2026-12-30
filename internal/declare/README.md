# declare

Reads what a skill's declaration files (`stash.ts`, `network.ts`, `media.ts`, `backup.ts`, `tasks.ts`) export and says it in plain words. It does no I/O.

- `Parse` takes the JSON the SDK's `define…` functions returned. It is untrusted: unknown fields, other apps than the skill's own, paths with `..`, hidden segments or an unknown root, and anything over the caps are refused as a whole.
- `Words` is what the owner reads before approval. `Missed` are the lines among them that the device image cannot do yet.
- `Widens` compares two declarations: a new slot, title, place, field, exit or path waits for the owner, and so does dropping a limit (an app that was offline, a camera that was off).
- `Encode` and `Decode` are the form kept with an approval. `Match` matches storage patterns, where `**` stands for any number of folders.

The same key in two skills is the same slot in Stash.

`tasks.ts` declares hooks (DECISIONS 151): `hooks.onMail({ run, from, words })` and the like start a function of `index.ts`. A filter that is not narrow, an app that is not the skill's and the same hook twice are refused. `from: settings.ref("sender")` and `words: settings.ref("words")` take the value of a setting: `DeclaredHook.With` puts it in, and `Waits` says that it is empty and the hook is off. `DeclaredHook.Key` leaves the senders and words out, so the owner's choice to turn a hook off outlives an edit of them.
