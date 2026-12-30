# Plan

What is still open in this repository. What Popcan does today is in [ARCHITECTURE.md](ARCHITECTURE.md) and the package READMEs, why is in [DECISIONS.md](DECISIONS.md), and features of the panel with their status, with what of the first drawings is open, are in [COVERAGE.md](COVERAGE.md).

## Goals

One phone per server (DECISIONS 135) from `device:16`, driven only through the device API and always on (DECISIONS 274). Agents work in parallel on virtual displays through MCP, typed skills, scripts, widgets and tools with scopes. The traffic of every app can be read unless the owner keeps an app private (DECISIONS 117). Every screen works against the real server.

## Non-goals

- adb and Frida; several devices or linked servers (DECISIONS 135); more than one owner; a hosted relay (DECISIONS 275).
- Sign-ins of VPN providers; Tailscale as an exit (DECISIONS 77).
- Reading HTTP/2 in the proxy. An app that also speaks HTTP/1.1 is read through that, one that speaks only HTTP/2 passes through undecrypted and is shown so.
- A general command sandbox for the built-in agent (DECISIONS 281). External agents have a shell in a container of its own (DECISIONS 225).

## Open work

1. **Internet.** The rule dialog has no "Destination country": a public-domain source exists, but the sidecars need the country tables (DECISIONS 80). UDP other than DNS is rejected for routed apps until an exit can carry it (`internal/netapply/README.md`). OpenVPN exits use the DNS servers of the profile, not the ones the server pushes. No page lists recent connections; `traffic-flows` answers them.
2. **Phone.** Following the device log live over `@popcan.logs`; today the newest entries are read on demand.
3. **Skills.** Pages for the drafts of agents, for what they applied on their own (`skills-applies`) and for pinned tapes; the operations exist. Opening a problem at its line needs a line in the kit's editor.
4. **Usage and tasks.** Use per hour, so that Today is more than one bar; a token budget per task instead of the one all agents share.
5. **popcan.app.** The final root key (`RootID` in `internal/link/root.go`) when the maintainer publishes it; figures and levels for Support and Achievements (QUESTIONS 15). The pages for statistics, the 12 words, model prices and advice are there; the operations behind them that still answer `not-built` are the rows `partial` with DECISIONS 461 in COVERAGE.md.
6. **Updates.** The Updates section stays hidden until popcan.app publishes releases.
7. **Design.** The rows `planned`, `partial` and `todo-external` in COVERAGE.md. The git mirror's deploy key is shown on the Skills page, not under Settings as in the design.
