# apppolicy

Per-device, per-app rules the owner sets on the Apps page. Today one rule: whether agents (the built-in agent, MCP clients, skills and scripts) may use an app.

- Every app is allowed until the owner blocks it; a rule belongs to one device and one package and survives reinstalls of the app.
- `AgentsAllowed` and `SetAgentsAllowed` refuse an empty or over-long device id and package names that fail `deviceapi.ValidPackage` (`ErrInvalid`).
- `Blocked` lists at most 5000 blocked packages of a device.
- Enforcement lives in the agent device layer (`internal/app/agentdevices.go`): launching a blocked app is denied, and so is any screenshot, UI tree, input or text sent while a blocked app is the top task of the display (or, for text, of any display). When the device cannot say what is on top, the call is denied too.
