# deviceapitest

An in-process device protocol server with scripted state, used by tests and by the fake devices provider (`popcan server` with `devices.provider = fake`).

- `New(State)` serves `hello` and the methods the server uses: displays (create, list, remove, screenshot as generated PNG frames that change on every call), input, `ui.tree` / `ui.find` / `ui.act` over the scripted windows, apps and icons, `display.launch` and tasks, packages (list, install from uploads, uninstall, uploads, discard), notifications, device settings, location, sensors, camera status and browser windows. Unknown methods answer `unknown_method`, a line that is not JSON `bad_request`.
- Shared storage: an in-memory tree seeded with `DCIM/Camera`, `Download/notes.txt`, `Documents`, `Pictures/frame.png` and `Android/data|obb`, served through `files.list`, `files.stat`, `files.mkdir`, `files.move`, `files.delete` and the built-in `files` side socket (`@popcan.files` reads and writes, 64 MiB per write). Paths the protocol refuses answer `rejected`. `PutFile` and `FileData` seed and inspect it; `HandleSocket("files", …)` replaces the socket.
- `ServeUpload` speaks the `@popcan.packages` upload protocol; an install of a completed upload emits `packages.installed` after its reply.
- `Handle` replaces any method (for errors such as `unsupported`), `Emit` sends an event to every connection, `Calls` lists the methods received (capped at 10000), `State` and `SetState` read and replace the state (deep copies).
- Replies on one connection come in request order, as on a device.
