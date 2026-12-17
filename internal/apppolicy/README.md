# apppolicy

The owner's rules per app (DECISIONS 156): what agents (the built-in agent, MCP clients, skills and scripts) may do in it. Four acts of `internal/asks`, `open`, `send`, `pay` and `delete`, each `allow`, `ask`, `never` or empty, which follows the server's settings.

- This package only stores. Whether something goes ahead is decided by `internal/asks`; the panel session of the owner is the only one that writes (`apps-rules-set`, and `agents` of `devices-apps-policy-set`, which is `open` as allow or never).
- A rule belongs to one app target (`"com.pkg"` or `"com.pkg@<user>"` for profile `1..999`, parsed via `deviceapi.ParseAppTarget`; `ErrInvalid` otherwise) and survives reinstalls of the app. A copy takes the app's own rule wherever it has none of its own.
- Migration 00300 turned "agents blocked" into `open: never`, so no stored choice was lost.
- `Guarded` lists at most 5000 targets whose `open` is not simply allowed. The agent device layer (`internal/app/agentdevices.go`) uses it: launching such an app is denied or asked first, and so is any screenshot, UI tree, input or text sent while it is the top task of the display (or, for text, of any display). When the phone cannot say what is on top, the call is denied too.
