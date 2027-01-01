# door

The way from a browser to the page of a server app: the port 8082, or one for each app at home, which knows no route and no cookie of the panel, and the operation `door-enter` (`Service`) that lets a browser in (DECISIONS 380, 383). It is behind `serverapps.enabled`, as in `internal/serverapps`.

| Seam     | Question                           | Who answers                                                                                          |
| -------- | ---------------------------------- | ---------------------------------------------------------------------------------------------------- |
| `Names`  | which app is this host name        | `Stored`, below the address given to it                                                              |
| `Apps`   | what page has it, can it be opened | `Stored`, from the plan that runs, the state and the running job                                     |
| `Rights` | may this person open it            | `Stored`: the owner everything, a member the apps in `people_apps`                                   |
| `Ports`  | which app is this port             | `Stored`, from the column `port` and `server_app_page_ports`, while `Home` says that apps have ports |
| `Dialer` | a connection to the app            | the machine of the app; whatever it needs first is said before it answers                            |

## Several pages

An app may have pages beside its main one (`spec.Plan.Pages`, DECISIONS 551). `Names`, `Apps`, `Ports` and `Service` know a page by its key, `films` or `films/series`; only `spec.PageKey` and `spec.PageOf` make and read one. `Page.Service` is empty for the main page.

- **By app:** the right, the keys of devices, wrong keys and wrong sign-ins, the 240 places, the rows of `door_sessions`, the names in `door_cookies` and `door_paths`. Whoever may open the app may open all of its pages.
- **By page:** the address, the code, the nonce and `popcan_door`, the origin of a change, the tags of cookies. A browser is let in at each page by itself, also at ports, since only then the storage there is emptied for the next person.
- A further page always asks for the sign-in with Popcan. It has no path without one, is told to no `Seen`, answers no app that asks who somebody is, and nobody is signed in to it.
- With a domain it opens at `<app>-<service>`. An app of that name, or one that asked for it, wins, and the page moves to `<app>-<service>-page`. Longer than 63 signs, or taken too, it has no address.
- When one of several pages is ill (`failing`), all stay open, and the one that does not answer says so.

## The way in

1. An app's address without its cookie sets `popcan_nonce` and sends the browser to `<panel>/open/<app>?n=<hash of the nonce>`, a further page to `/open/<app>?page=<service>&n=…`. Only what a browser opens as a page goes there; the rest gets 401.
2. That page of the panel asks `door-enter` with the hash and goes to the `url` it answers.
3. `/.popcan/in?c=<code>` takes the code, sets `popcan_door` and answers a small page, which empties the storage of the browser at this address when somebody else was here before and goes to where the visitor wanted. A code works once, for 30 seconds, for this nonce, app and session, and is in memory only; a session has 8 at most.

`popcan_door` is a row of `door_sessions` with the session behind it: 30 days, and gone with that session or the app. A session has 100 at most, over all apps and browsers; the one used longest ago goes. Over https both cookies are `__Host-`.

## In a frame of the panel

An app whose recipe says `frame` opens inside the panel. Where a browser takes the two addresses for one site (`SameSite`), such as two ports of one host, its cookies are the usual ones. Otherwise the frame keeps only cookies with `Secure; SameSite=None; Partitioned` (DECISIONS 563):

- **Over https** every cookie of the app gets these words.
- **At `localhost` and names below it over http** only a browser in the frame gets them, since Chrome and Firefox keep such cookies there and Safari does not. The token of `popcan_door` begins with `frame-` then, and a session that is valid says which cookies an answer gets. Without one `Sec-Fetch-Dest: iframe` does, unless a page of the app itself asks for that frame. In a tab the cookies stay as they are. No cookie has `__Host-` there: Chrome refuses it over http.
- **Anywhere else over http** no browser keeps a cookie in the frame, so `door-open` says `frame: false` and the panel offers a tab. It says so too when the page that asks is not the panel the door knows.

The entry page of a frame leads to `/.popcan/enter?kept=<path>`, which goes on to the app when `popcan_door` came back, and otherwise says that the app needs a tab of its own, with a button. So a browser that keeps nothing sees neither an empty frame nor a loop.

Where the two are different sites, pictures, scripts and frames that a page of another site asks for are refused, in a tab as well.

What stays open over http: a hostile app at a name beside this one can plant a `popcan_door` of a person it knows the session of, since the cookie has no `__Host-`.

`frames_test.go` has the table of addresses and browsers with what comes of each.

## Who is there

An app that signs people in with Popcan sends the browser to `/.popcan/signin` at its own address (`signin_oidc.go`). The door asks session and right as for every request, and `internal/oidc` for the answer; the browser goes back to the app and sees no page. When the app does not take the answer again and again, or nobody is signed in this way now, a page says so, and leads the owner to the app's own form for the password. `/.popcan/out` is where the app sends the browser after a sign-out; it ends nothing in Popcan. A page the owner opens tells `Seen` the address of the app.

Some apps know one way back alone (`oidc.Place.Fixed`, asked of `Places`). At home such an app may be opened at the IP address while its sign-in comes back to a name, where the browser has none of its cookies. So a page visit at another address than the known one goes there first, with its path, while the sign-in is on (`known.go`, DECISIONS 560). Only what a browser opens as a page moves, and only at ports: with a domain each app has one address. Who was let in at this address already stays, until they open the app's own form for the sign-in. In a frame a page offers a tab, since the panel cannot show the other address there.

## A key instead of the browser

A request with `X-Popcan-Key` comes from a device or a program (`key.go`, `Options.Keys`, `internal/devicekeys`). The key counts before every cookie, opens this one app and is taken off before the app sees the request. Such a request needs no origin, since no page can send that head to another address, and its cookies get no tags: the app of a phone knows them by their own names. A wrong key gets 401 and never leads to a page. A right one works while others at the same address are stopped.

## Wrong sign-ins

Where the app itself is the lock (`signin: app`, open paths, outside), the door counts sign-ins to it (`tries.go`, `internal/attempts`, DECISIONS 531 to 533): 20 different wrong ones in ten minutes for each visitor and app, 60 of any end, three times as many for an IPv6 /56. Then sign-ins of this visitor get 429 with `Retry-After`; everything else passes. Wrong keys are counted the same way, apart from these. A sign-in is known by its address, a password in the query or `Basic`. Bodies are summed up while they pass and never held back.

The visitor is `api.VisitorOf`, which believes `X-Forwarded-For` only from a trusted proxy. A browser with a door session of the owner is not counted, one of a member is counted as that member. What a page of another address makes a browser ask is counted apart, so that it does not spend the tries of whoever opened that page.

## A port for each app

At home without a domain every page has a port of its own beside the panel's (`AtPort`, 8100 to 8163), and `Ports` says which app that is. Where apps have names, the port answers with a link to the name.

- **Only from home.** `Host` has to be an address of a private network or a local name with this very port, and the other end of the connection an address of a private network. A request with `X-Forwarded-For`, `Via` or their like is refused, since anybody can send them. Over http nothing opens at a public address, and on a machine whose panel has one the ports let nobody in, however he calls it.
- **The way in is the same**, with the panel under the host the visitor came to. `popcan_door` and `popcan_nonce` have the app in their name there, and those of a further page its service too.
- **A browser gives the cookies of one host to all of its ports**, so every cookie of an app travels as `pa-<tag>.<name>` (`tags.go`). The two tags of a page and a person are made with a key only the server has, so a restart changes nothing: one for cookies the app hides from scripts (`HttpOnly`), one for the others. The door keeps the names that were once hidden in `door_cookies` and takes those only with the first tag, in every spelling some app reads as the same name (`plainName`). A cookie without a tag of this app is dropped.
- **A page gets a script** (`script.go`) as the first thing in its head, so that `document.cookie` shows and sets the cookies of this app alone, under their own names. The tag stands in the page and not in `/.popcan/c.js`, which a neighbour can load too. The nonce of the page's policy goes along. Only what a browser opens as a page is changed, piece by piece as it comes, and no browser keeps it for later.
- `Referrer-Policy: no-referrer` becomes `same-origin`. Otherwise a form says `Origin: null`, and over http nothing else tells where it came from: a browser sends `Sec-Fetch-Site` only over https and at localhost, `popcan_door` comes along from a page of a neighbour too, and a page can hide its origin on purpose. So such a form is never taken, and the script turns the same word in a `<meta>` of the page into `same-origin`.

Where apps have names, the cookies of one person go when the next one comes in at the same browser. The door sees only those for `/` then, so it keeps the name and path of every deeper one in `door_paths`. Where the panel is another site, a browser keeps `Lax` and `Strict` cookies back at the way in. So the entry page, which knows from the storage that somebody else was here, leads to `/.popcan/enter?kept=<path>&others`, where the door sees them all and ends those it did not give this visitor. Only the entry page may ask for that, by `Sec-Fetch-Site`.

What stays open: a hostile app can read cookies of its neighbours that are not `HttpOnly`, plant such ones, and sign people out by filling the jar, of the panel too. A name is protected only after the app has hidden it once. A page whose policy allows neither its own address nor a nonce gets no script; when it says `no-referrer` in a `<meta>` it cannot send forms.

## Every request

`ServeHTTP` asks in this order: the name (421), the page, the key or the sign-in and the right, the origin of a change or a WebSocket (403), the state (503 with a page in plain words), the limit on sign-ins to the app, the 240 places of the app. While the request lasts, `still` asks page, state and right again every 30 seconds, and at once after `Recheck`, and ends it when one is gone. An app that is starting is open too (`Page.Young`): whoever gets no answer from it reads that it starts.

`out` takes Popcan's cookies and everything off that an app could take for the word of a proxy, and writes `X-Forwarded-For`, `-Proto`, `-Host`, `-Port` and `Host`. FreshRSS takes the port from `-Port` alone and gives readers wrong addresses for its icons without it. The heads come from `spec.Web.Forwarded`, which every try of Popcan itself uses too. `back` takes `Domain`, `Clear-Site-Data`, `Alt-Svc`, orders to a proxy in front (`X-Accel-Redirect`, `X-Sendfile`) and cookies with Popcan's names off the answer and adds `Secure`. Where the file gives a page a host name (`Web.Host`), `Location` with that name leads to the address of the page instead; any other one passes. `Page.Inner` is what the app hears as `Host` when it refuses its own address, and `Web.Unforwarded` leaves the `X-Forwarded` heads out. Bodies pass unchanged and without a limit, but for the script above.

`Serve` gives heads 30 seconds and 64 KiB, and ends a connection after 5 minutes in which nothing went either way. The port takes 1024 connections.

Every answer of an app is for the browser alone (`Cache-Control: private`, `CDN-Cache-Control: no-store`): a proxy or Cloudflare that kept one would give it to people the door never saw.

`Stored.Labels` are the names all apps should have, for the tunnel, which makes them. `Leads` keeps an app without an address until its name is there.

`doortest` has fakes of all four seams.
