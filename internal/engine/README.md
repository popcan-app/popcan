# engine

The client of a container engine: Podman over Docker's API (v1.43, or the engine's minimum when that is newer) and over its own API where a call names `/libpod/`. Plain `net/http` over a unix socket, no SDK. It knows nothing of phones, agents or apps; `internal/devices/docker` is the first package on it.

- `New(socket)` takes a path, `unix://` or, in tests, `http://`. Nothing is asked before the first call. An `Engine` shares its connections with nobody and is safe for concurrent use.
- `Over(dial)` is the same over a socket the caller opens itself. `Pull` downloads an image and tells how far it is; `PullQuietly` does so without a line for each layer in the log of Podman's machine. `Frames` reads a log line by line and tells the two outputs apart.
- The version is read once from `/version`, a probe that gives up after 10 s, so that an engine that stops answering is `ErrUnavailable` instead of holding every caller.
- Errors: `ErrUnavailable` (no answer or none that can be read), `ErrInvalid` (not a request), `ErrMissing` (404, and every `/libpod/` call at another engine), `ErrConflict` (409), `ErrNotModified` (304), `*Error` with the engine's own words for every other refusal, and the error of the context. The words are untrusted and never shown as they are.
- An answer is read up to 4 MiB, one line of `Stream` up to 1 MiB, the words of a refusal up to 64 KiB.
- `Duplex` is a stream both sides write to, after what the engine reads first as JSON when the call has any. Where the socket can, `CloseWrite` ends one direction. Only closing it ends it; its context counts until it is open.
- `Unframe` joins the two outputs of a log. A container with a terminal has no frames, and its bytes come back as they are.
