# door

The way from a browser to the page of a server app: the port 8082, which knows no route and no cookie of the panel, and the operation `door-enter` (`Service`) that lets a browser in (DECISIONS 380, 383). It is behind `serverapps.enabled`, as in `internal/serverapps`.

| Seam     | Question                           | Who answers                                                               |
| -------- | ---------------------------------- | ------------------------------------------------------------------------- |
| `Names`  | which app is this host name        | `Stored`, below the address given to it                                   |
| `Apps`   | what page has it, can it be opened | `Stored`, from the plan that runs, the state and the running job          |
| `Rights` | may this person open it            | `Stored`: the owner everything, a member the apps in `people_apps`        |
| `Dialer` | a connection to the app            | the machine of the app; whatever it needs first is said before it answers |

## The way in

1. An app's address without its cookie sets `popcan_nonce` and sends the browser to `<panel>/open/<app>?n=<hash of the nonce>`. Only what a browser opens as a page goes there; the rest gets 401.
2. That page of the panel asks `door-enter` with the hash and goes to the `url` it answers.
3. `/.popcan/in?c=<code>` takes the code, sets `popcan_door` and goes to where the visitor wanted. A code works once, for 30 seconds, for this nonce, app and session, and is in memory only; a session has 8 at most.

`popcan_door` is a row of `door_sessions` with the session behind it: 30 days, and gone with that session or the app. A session has 100 at most, over all apps and browsers; the one used longest ago goes. Over https both cookies are `__Host-`.

## Every request

`ServeHTTP` asks in this order: the name (421), the page, the sign-in and the right, the origin of a change or a WebSocket (403), the state (503 with a page in plain words), the 240 places of the app. While the request lasts, `still` asks page, state and right again every 30 seconds, and at once after `Recheck`, and ends it when one is gone. An app that is starting is open too (`Page.Young`): whoever gets no answer from it reads that it starts.

`out` takes Popcan's cookies and everything off that an app could take for the word of a proxy, and writes `X-Forwarded-For`, `-Proto`, `-Host` and `Host`. `back` takes `Domain`, `Clear-Site-Data`, `Alt-Svc`, orders to a proxy in front (`X-Accel-Redirect`, `X-Sendfile`) and cookies with Popcan's names off the answer and adds `Secure`. Bodies pass unchanged and without a limit.

`Serve` gives heads 30 seconds and 64 KiB, and ends a connection after 5 minutes in which nothing went either way. The port takes 1024 connections.

Every answer of an app is for the browser alone (`Cache-Control: private`, `CDN-Cache-Control: no-store`): a proxy or Cloudflare that kept one would give it to people the door never saw.

`Stored.Labels` are the names all apps should have, for the tunnel, which makes them. `Leads` keeps an app without an address until its name is there.

`doortest` has fakes of all four seams.
