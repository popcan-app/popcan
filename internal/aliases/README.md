# aliases

Email aliases from a service the owner has an account at: SimpleLogin or addy.io, or none. Popcan makes no aliases of its own (DECISIONS 308). `internal/app` puts it behind `mail_address` for agents and clients and `codes.address` for skills.

- `Connect(service, key)` asks the service for its domains, and keeps the key only when that works. The key lies sealed in Stash like Popcan's other keys, is read by this package alone and never appears in an answer, an error or a log. `Disconnect` deletes it; the aliases stay at the service.
- `Domains` lists what the account can make aliases on, `SetDomain` picks one. Without a choice the account's own default counts: SimpleLogin's random alias, addy.io's default domain and format.
- `Find(host, site)` is an alias that is on and belongs to the site: first the one Popcan made for it (`alias_sites`), then one whose note, name or description at the service names a host of the site, then for SimpleLogin the one it says was used on that host. The one Popcan made also counts while the service does not answer or is no longer connected; one that is off or gone there is forgotten.
- `Make(host, site)` makes one with the note `Made by Popcan for <site>`, so that it is found again even if Popcan lost the answer. Nothing is tried twice by itself. On a SimpleLogin domain without random endings the name gets one of Popcan's, so that `shop.example` and `shop.example.org` do not ask for the same address.
- What a service refuses comes back as one of this package's errors, never in the service's words. `Status` names the last refusal (`problem`, `problemAt`) until the service works again; one from making an alias stays until another alias was made, and one about the domain also goes when another domain is chosen.

Limits: an answer 1 MiB, 20 seconds, 100 domains, 5 pages of SimpleLogin's search and one page of 100 at addy.io. No redirect is followed, and only public addresses are reached (`dialguard.Public`).

The service learns the site's host. Only the two hosted services are supported, not copies people run themselves.

`aliasestest` answers for both services as their public documentation describes them ([SimpleLogin](https://github.com/simple-login/app/blob/master/docs/api.md), [addy.io](https://app.addy.io/docs/)). No test reaches the real ones.
