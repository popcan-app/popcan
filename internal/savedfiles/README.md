# savedfiles

What Popcan knows of the files that apps of the phone saved, downloaded or printed: the app, the Android profile, the kind, the name, the type, the size and the time.

- `Hear` reads what the phone says it saved since the last time (`files.recent`), page by page, and tells `news` of each new file once. A file heard on the very first look, or after the phone began to count anew, is kept and is no news: it was there before.
- A file that an app writes again and again (`saved`, the same app) is news once. A print or a download under a name that is there already is news again.
- Files Popcan wrote itself (`own`, or `Ours`) are neither kept nor news, so nothing Popcan does starts itself again.
- `Moved` keeps what is known when Popcan renames or moves a file or a folder. `Forget` drops it with the file.
- `Anew` is for a reset of the server: everything is forgotten, a look that goes on meanwhile writes nothing more, and the next one is the first again. The phone keeps its files, so `internal/app` looks at once.
- The store keeps `Max` files (5000). The oldest go first; a file without a row is only a file whose app is not known.

Names and types come from apps and are untrusted: they are capped, and a path has to pass `deviceapi.CleanPath`. The package reads no content. `internal/app` feeds it, `internal/api/filesapi` shows it.
