# gateway

The server's side of the agents' network: one listener on the address containers of external agents see (port 7330).

## Guarantees

- `/mcp` answers only to a token made by `Open` for one run. Tokens are 256 bits, kept as SHA-256, and stop working when the run ends, with their sessions and calls in flight.
- A run sees the tools its `mcp.RunTools` lists and nothing of the API, the panel or the owner's own `/mcp`.
- The proxy takes `CONNECT` to port 443 with a password that stands for one list of hosts (`ProxyURL`), or to another port when the list names it with its host (`npm.example.com:8443`, a registry of the owner), and refuses every other name and any address written as numbers. An empty list allows any name. It resolves names itself and dials only addresses `Allow` accepts: no private or local address, no network the server is on, no subnet the owner listed as LAN. At most 64 tunnels are open for all CLIs together.
- A shell's door (`ShellURL`) is its own: one password per container that ends with it and its tunnels, one host, and 80 tunnels that do not count against the 64 (Bun opens 64 at once). The registry shares its addresses with other sites of its CDN, so the proxy reads the TLS client's first message before it dials: the server name must be the door's host (absent when that is an address), and a missing or encrypted name (ECH), another protocol or more than 64 KiB closes the tunnel. What is asked inside TLS is not seen.
- It refuses to listen on an unspecified address.
