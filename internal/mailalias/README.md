# mailalias

Pure helpers for Mail aliases: naming new aliases, reading the alias domains setting and telling whether a sender belongs to the site an alias was made for. No I/O; randomness comes from the caller's `io.Reader` (crypto/rand in production).

- `Local(naming, site, r)` builds the local part: `site` gives the site's slug plus a dot and four random letters or digits (`greenleaf.k7q2`), `words` two words from the embedded list plus two digits (`amber.otter42`), `letters` twelve random letters. Choices are unbiased (rejection sampling); a reader that runs dry or keeps returning rejected bytes gives `ErrRandom`. Every result passes `ValidLocal` (lowercase letters, digits, `.`, `-`, `_`, at most 64 bytes).
- `Slug(site)` keeps at most 20 lowercase ASCII letters and digits: the first word of a name, or the registrable label of a domain or URL.
- `SiteDomain(site)` returns the host of a domain, URL or address (lowercased, without `www.`, port, user or path) when it is a valid DNS name and not an IP address; otherwise "".
- `ParseDomains(s)` reads a comma, space or semicolon separated list, drops invalid and repeated names and keeps at most 10.
- `SameSite(a, b)` compares registrable domains (the last two labels, or three under short second levels like `co.uk`). It has no public suffix list, so it errs towards "different site", which only makes a leak warning more likely, never hides mail.
