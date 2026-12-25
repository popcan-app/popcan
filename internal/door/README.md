# door

The contract of the way from a browser to the page of a server app (MOD-1): `Service` for the operation `door-enter`, and the four things the door asks others. The door itself is still to come. It is behind `serverapps.enabled`, as in `internal/serverapps`.

| Seam     | Question                           | Who answers                                                               |
| -------- | ---------------------------------- | ------------------------------------------------------------------------- |
| `Names`  | which app is this host name        | whoever gives apps their addresses                                        |
| `Apps`   | what page has it, can it be opened | the service of server apps, from the plan that runs                       |
| `Rights` | may this person open it            | `DoorOwnerMay` for the owner, `DoorMemberMay` for a member                |
| `Dialer` | a connection to the app            | the machine of the app; whatever it needs first is said before it answers |

What the door must do:

- `Rights` is asked on every request, and every 30 seconds while a connection stays open.
- `door-enter` answers an address with a code that works once, for 30 seconds, for the browser that holds the nonce behind the hash, for this app and this session. Codes are in memory only.
- A door session is a row of `door_sessions` with exactly one of the owner's and the member's session. It goes with that session, and with the app.
- The door knows no route and no cookie of the panel, and takes both off what it hands on.

`doortest` has fakes of all four.
