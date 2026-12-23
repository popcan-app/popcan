# gateway

The server's side of the agents' network: one listener on the address containers of external agents see (port 7330).

## Guarantees

- `/mcp` answers only to a token made by `Open` for one run. Tokens are 256 bits, kept as SHA-256, and stop working when the run ends, with their sessions and calls in flight.
- A run sees the tools its `mcp.RunTools` lists and nothing of the API, the panel or the owner's own `/mcp`.
- The proxy takes `CONNECT` to port 443 with a password that stands for one list of hosts (`ProxyURL`), or to another port when the list names it with its host (`npm.example.com:8443`, a registry of the owner), and refuses every other name and any address written as numbers. An empty list allows any name. It resolves names itself and dials only addresses `Allow` accepts: no private or local address, no network the server is on, no subnet the owner listed as LAN. At most 64 tunnels are open.
- It refuses to listen on an unspecified address.
