# agentpolicy

The owner's answers about what agents may do, and the one place that decides by them (DECISIONS 303). It reads nothing itself: `From` takes the settings, and an answer it cannot read is the strictest of its question.

| Setting         | Answers                                                                                       | New owners |
| --------------- | --------------------------------------------------------------------------------------------- | ---------- |
| `agents.work`   | off stops every agent                                                                         | on         |
| `agents.read`   | `nothing`, `codes`, `all`                                                                     | `codes`    |
| `agents.phone`  | `look`, `yes`                                                                                 | `yes`      |
| `agents.signIn` | `never`, `ask`, `saved`                                                                       | `ask`      |
| `agents.send`   | `never`, `ask`, `limit` with `agents.smsDay` and `agents.mailDay`                             | `ask`      |
| `agents.spend`  | `never`, `ask`, `limit` with `agents.payLimit`, `agents.payDayLimit` and `agents.payCurrency` | `ask`      |
| `agents.delete` | `never`, `ask`, `yes`                                                                         | `ask`      |

- `Decide` answers `Go`, `AskOwner` or `Refuse` for an act. Calls and publishing always ask. A step no question names (`Step`) goes ahead only when agents both send and delete on their own.
- `server.run` is a `Step`: installing, starting and stopping apps on the server ask by default. What a file wants beyond the plan that runs needs the owner's own yes in any case, which `internal/serverapps` checks.
- Contacts hold no codes, so they need `all`.
- Payments go ahead alone only with both limits set.
- `paths.go` names the act behind every scope (`OfScope`) and behind every operation and tool that needs an answer beside its scope's (`OfStep`). What is not listed there is refused, and a test in `internal/app` names it.

Who asks it: `toolbox.Box` before a tool is listed and called, `api.Server` for tokens (`Limit`), `skills` for every call into the host (`Deps.May`), `asks` for what sends, pays, deletes and signs in, `signin` for sign-ins, `sendlimits.Gate` in `internal/app` for a message. The owner's own session is free of it. A run of a skill is not, whoever starts it; one the owner starts themselves only reads what they can read.

An app's rule, a login's rule and the rights of a token are applied beside it, and the strictest wins (`Strictest`).

An agent that uses an app can also send, pay or delete by tapping, and nothing here sees that.
