# Open Popcan from anywhere with your own domain

You bring a name and TLS: a reverse proxy, or a tunnel. Popcan has two ports, and each gets a host name of its own.

| Port | What is there                                                                                                                | Example name        |
| ---- | ---------------------------------------------------------------------------------------------------------------------------- | ------------------- |
| 8080 | the panel, the API and `/mcp`                                                                                                | `panel.example.com` |
| 8081 | published pages only, never a session; it answers 404 to everything but the links you made, and only under the pages address | `pages.example.com` |

You can leave out the second name until you want to publish pages. On a machine whose panel opens at `localhost`, such as a Mac or a server you reach through an SSH tunnel, pages then have the address `http://pages.localhost:8081` by themselves. Its links open on that computer only, also in Safari from macOS 26 on. An older Safari does not find names under `.localhost`; use another browser there.

## Three settings

In Settings → Address → Your own domain, which also has a guide with ready files for Caddy, nginx and a tunnel of your own:

- **Address of Popcan:** the `https://` address of the panel. Popcan answers under any IP address, `localhost`, names of the local network (a name without a dot, `.local`, `.lan`, `.home`, `.internal`, `.home.arpa`) and this one, and refuses every other name with 421. After a change the earlier address goes on working until you have opened the new one and are signed in there. If you open the setup link under your own domain, that domain becomes this address. If you set a wrong one and are locked out, open the panel by the server's IP address and correct it there. After changing it to `https://` you may have to sign in once more.
- **Address of published pages:** an `https://` address with another host name, or `http://` with a name that ends in `.localhost` for this computer alone. The panel is never shown under it, even if a proxy sends it to port 8080 by mistake.
- **Trusted proxy:** needed only for a proxy on another machine or in a container. It is one IP address, the one the proxy's requests come from; the check below names it. Popcan believes `X-Forwarded-For` and `X-Forwarded-Proto` from this address and from the server's own host, from nobody else, and only the last value of each. Without it everything works, but everybody behind the proxy counts as one visitor when wrong passwords are limited.

What the proxy must do: pass the `Host` header on, let WebSocket upgrades through, and write `X-Forwarded-For` and `X-Forwarded-Proto` itself instead of handing on what a visitor sent.

With the proxy on the same host, publish Popcan on the loopback address only: set `LISTEN=127.0.0.1:8080` in `/etc/conf.d/popcan` and run `popcan-server`. Port 8081 follows. A proxy on another machine speaks plain HTTP to Popcan, so keep the way between them inside your own network or a VPN.

## Caddy

```
panel.example.com {
	reverse_proxy 127.0.0.1:8080
}

pages.example.com {
	reverse_proxy 127.0.0.1:8081
}
```

Caddy gets the certificates and sends all the headers by itself.

## nginx

```nginx
map $http_upgrade $connection_upgrade {
	default upgrade;
	''      close;
}

server {
	listen 443 ssl;
	server_name panel.example.com;
	ssl_certificate     /etc/ssl/panel.example.com/fullchain.pem;
	ssl_certificate_key /etc/ssl/panel.example.com/privkey.pem;

	client_max_body_size 0;

	location / {
		proxy_pass http://127.0.0.1:8080;
		proxy_http_version 1.1;
		proxy_set_header Host $http_host;
		proxy_set_header Upgrade $http_upgrade;
		proxy_set_header Connection $connection_upgrade;
		proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
		proxy_set_header X-Forwarded-Proto $scheme;
		proxy_buffering off;
		proxy_request_buffering off;
		proxy_read_timeout 1h;
	}
}
```

Add the same block for `pages.example.com` with its certificate and `proxy_pass http://127.0.0.1:8081;`.

## A tunnel that Popcan makes

With a domain in your own Cloudflare account, Settings → Address → Cloudflare tunnel does all of it: no open port, no certificate, no proxy.

1. After a page about what Cloudflare can read, open the form for an API token there. Check that it has these rights, create it and paste it: **Cloudflare Tunnel: Edit** (account), **DNS: Edit** and **Zone: Read** (zone). You may limit it to one domain and give it an end date.
2. Choose the domain, a name for the panel and one for published pages. Popcan stops if a name has a DNS record already. Names have one part, because Cloudflare's free certificate covers no more.
3. Popcan makes a tunnel and the names in your account, starts the helper and sets both addresses.

**Cloudflare can read everything that passes, passwords included.** Protect that account with a second factor. If you do not want this, use your own domain and TLS as described below.

The helper is Cloudflare's own program `cloudflared`, downloaded at a fixed version. It has no network: it reaches Cloudflare and the three ports of Popcan through the server, and nothing in your home network, even if somebody changes the tunnel in your Cloudflare account.

Disconnect deletes the tunnel and the names Popcan made, never another record, and puts the earlier addresses back. Popcan keeps the token for this, encrypted in Stash. If the token was deleted or has expired, paste a new one, or forget the tunnel in Popcan and delete it at Cloudflare yourself. Then delete the token there too. If you opened the panel through the tunnel, go on at the server's own address. A reset of Popcan stops the helper but deletes nothing at Cloudflare: disconnect first.

Limits of Cloudflare's free plan: 100 MB per upload, and about 100 seconds until an answer has to start. Live connections may be cut when Cloudflare restarts its servers; the panel connects again. A backup that you restore on a second machine brings the tunnel along: disconnect on one of them before both run.

## A tunnel you make yourself

A tunnel needs no open port. With `cloudflared` on the server and a domain in your own Cloudflare account:

```yaml
tunnel: <tunnel id>
credentials-file: /etc/cloudflared/<tunnel id>.json
ingress:
  - hostname: panel.example.com
    service: http://127.0.0.1:8080
  - hostname: pages.example.com
    service: http://127.0.0.1:8081
  - service: http_status:404
```

Do not set `httpHostHeader`: it changes the host name. TLS ends at the tunnel's operator, who can read everything that passes, passwords included, so protect that account with a second factor. An upload there may be limited in size (100 MB in Cloudflare's free plan). A login page of the operator in front of the panel also keeps claude.ai and other clients out.

## The apps on your server

[Apps on the server](SERVER-APPS.md) are new and off at first; Settings → Advanced turns them on.

At home you need nothing for them. Each app opens at the address of the panel with a number of its own at the end, for example `http://192.168.1.20:8101`, on every device in your home network. The page of the app has this address to copy and as a QR code for the phone, and Popcan names one before you install anything.

- **Outside your home** this address does not open. For that, give the apps names, as below.
- **Some apps need a secure address**, one that begins with `https://`, because browsers keep parts of a page off without it. Popcan does not install such an app before there is one, and its page leads you to Settings → Address.
- **On a server with a public address and no `https://`** apps stay closed, because others could read your passwords on the way.
- **Your home network can read along.** The way to these addresses is not encrypted, as with the panel itself. For a network you share with people you do not trust, use a name with `https://`.
- **If the server gets another address**, so do the apps, and bookmarks and sign-ins are lost. Popcan tells you the new one in the Inbox. To keep the address, open the page of your router, look for the list of devices or for “DHCP”, choose the server and tell the router to always give it the same address. A VPN on the server does not change its address at home.

### Names for them

With a domain, a tunnel or `localhost`, every app with a page has a host name of its own, so that no app can read what another one or the panel keeps in your browser. Settings → Address → Your apps says how yours are reached, what is missing, and checks the way to each from your browser. Whoever opens such an address signs in at the panel first, and only you get in until you let somebody else in.

| Way                            | Name of an app                     | What it needs                                                    |
| ------------------------------ | ---------------------------------- | ---------------------------------------------------------------- |
| A tunnel that Popcan makes     | `notes.example.com`                | one click, no port                                               |
| Your own domain                | `notes.apps.example.com`           | `*.apps.example.com` in the DNS, a certificate for it, port 8082 |
| A browser on the same computer | `http://notes.apps.localhost:8082` | port 8082, and a panel that opens at `localhost`                 |

- **Through the tunnel** Popcan makes one DNS record for each app when it is installed and deletes it when the app is removed. A name you use for something else is left alone: the app gets its own name in place of the one it asked for, or none, and the page says so. If you have a record for all names (`*.example.com`), Popcan cannot see which of them you use, and an app of that name takes it over. The names are beside the panel's, one part long, because Cloudflare's free certificate covers no more. An upload is limited to 100 MB there.
- **With your own domain** set the address below which apps get their names, for example `https://apps.example.com`. Send every name below it to port 8082 with the `Host` header as it came. The port is closed at first: set `APPS_PORT=8082` in `/etc/conf.d/popcan` and run `popcan-server`.
- **At home without a domain** each app, and each further page of one, has a number of its own at the address of the panel, for example `http://192.168.1.20:8101`, between 8100 and 8163. It works on every device in the home network and nowhere else: over a public address, or behind a proxy, these ports stay shut. Popcan keeps the hidden sign-ins of the apps apart there, but a hostile app can read what the pages of others keep in cookies for their scripts, and others in your network can read along, as they can with the panel itself. Do not put a proxy in front of these ports; give the apps names instead. `APP_PORTS=8100-8163` in `/etc/conf.d/popcan` opens them, and an empty value closes them.
- **Inside the panel** an app opens where the browser keeps its sign-in there: with https, at one host name or one domain, and at `localhost` in Chrome, Edge and Firefox. Everywhere else, and in Safari at `localhost`, it opens in a tab of its own.

With Caddy, a certificate for all names needs a plugin for your DNS provider; without one, name each app:

```
notes.apps.example.com, photos.apps.example.com {
	reverse_proxy 127.0.0.1:8082
}
```

With nginx, add the block from above with `server_name *.apps.example.com;`, its certificate and `proxy_pass http://127.0.0.1:8082;`.

An app beside the panel under one domain can set cookies for the whole domain. It cannot take over your sign-in, but a second domain for the apps keeps them apart entirely.

## The check

Settings → Address checks both saved addresses from your browser, right after you save them and whenever you ask, and says what to mend and how. It finds out whether

- the request arrives at this server at all, so DNS, the certificate and the forwarding are right,
- each name leads to its own port,
- the host name arrives unchanged,
- a live connection (WebSocket) works,
- the proxy says who visits, and Popcan believes it.

The result comes from what arrived at your server, not from what the address answered. It speaks only for the network your browser is in: from home, a router may take a shorter way than visitors do, so repeat it over mobile data.

## Connect claude.ai and other programs

Claude's servers call Popcan, so the panel's address must be reachable from the internet over `https://` on port 443. Settings → Address → Connect other programs shows the address, makes a key and lists the steps. It does the same for any other program that speaks MCP and can send a key, and lists the programs that have one, each with a way to take it back:

1. In Claude, open the connectors, choose Add, then Add custom connector, and paste the URL that ends in `/mcp`.
2. Choose API key, paste the key and send it as `Authorization: Bearer`. If Claude does not offer that, choose No sign-in and add a request header named `authorization` with the value `Bearer <key>`.
3. Add the connector and turn it on in a new chat with the + button.

The key is an everyday one: it runs the skills you approved and gives tasks to your agent, which asks you before payments and risky steps. It works as long as it is used. It ends after the token lifetime in Settings → API and MCP access, 90 days at most, without any use. Claude cannot change a saved key, so remove the connector then and add it again with a new key. What Claude reads through Popcan goes to Anthropic.

The names of the buttons are from Claude's [documentation](https://claude.com/docs/connectors/custom/add-unlisted.md) of December 2026.
