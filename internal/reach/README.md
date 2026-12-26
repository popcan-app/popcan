# reach

How the owner's browser reaches this server from outside (DECISIONS 273): the handler of the port for published pages, and the check of the panel's and the pages' address.

`PagesHandler` is all that port serves: the check, and the handler it is given for everything else, which is `internal/publish`. It gets no authenticator, so it cannot accept a session. `internal/app/reach.go` opens the port and keeps the two addresses apart.

`Keep` stores the result of the last check of each address; `Last` gives it only while the address is the same. `SetPlace` tells where the server itself listens and `SetBefore` the panel's earlier address while it still works; `address-get` answers all of it to the owner (DECISIONS 337).

`RegisterApps` adds `address-apps`: how the apps on the server get their names, what is missing, and each app with its address and last check. `internal/app/appnames.go` answers it. The kind of a check of an app is `app:` and its id, and its port is `Apps`.

The way `ports` is a port for each app at the address of the panel in the home network, with `Example` for it. `ports` and `public` among the problems say why there is none: the machine keeps the numbers shut (`Used` is the one that is taken), or this address is open to the internet over http.

A check: `Start` makes a ticket that lives a minute and names a WebSocket at `CheckPath` under the saved address. `Door` stands in front of both ports, before the check of host names, and notes what arrives with a known ticket: which port, which host name, through which proxy, and whether the browser's message came through. `Result` turns that into problems, the most important first. Requests without a known ticket go on as if there were no check. An address under `.localhost` needs no TLS, and neither does one of an app: over http it opens in the home network alone. The host name in a result comes from a proxy or a visitor and is cut to printable ASCII.
