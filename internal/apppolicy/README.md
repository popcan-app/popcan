# apppolicy

Per-app rules the owner sets on the Apps page for the phone (`fleet.PhoneID`). Today one rule: whether agents (the built-in agent, MCP clients, skills and scripts) may use an app.

- Every app is allowed until the owner blocks it; a rule belongs to one app target (`"com.pkg"` or `"com.pkg@<user>"` for profile `1..999`, parsed via `deviceapi.ParseAppTarget`) and survives reinstalls of the app.
- Blocking `"com.pkg"` blocks `"com.pkg"` and inherits to `"com.pkg@<user>"`; blocking `"com.pkg@<user>"` applies only to that profile.
- `AgentsAllowed` and `SetAgentsAllowed` refuse targets that fail `deviceapi.ParseAppTarget` (`ErrInvalid`).
- `Blocked` lists at most 5000 blocked targets.
- Enforcement lives in the agent device layer (`internal/app/agentdevices.go`): launching a blocked app is denied, and so is any screenshot, UI tree, input or text sent while a blocked app is the top task of the display (or, for text, of any display). When the phone cannot say what is on top, the call is denied too.
