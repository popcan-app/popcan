package autofill

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/popcan-app/popcan/internal/vault"
)

// query is the identity the device computed for a caller. Every field here comes from the device event; nothing an app
// or agent controls reaches it.
type query struct {
	pkg     string
	user    int
	signers []string
	host    string // the verified https host, empty for an app-only (no trusted webDomain) caller
	reg     string // its registrable domain, empty when the host has none (an IP or an unlisted suffix)
}

// candidate is a record that matched, with the app binding to bind on first use (empty when the match was by site or the
// binding already had a cert).
type candidate struct {
	rec        vault.AutofillRecord
	bindTarget string
	bindCert   string
	// target is the package or the site it matched by. It is one the owner bound the login to, never just what the device
	// said, so that there are only as many as the owner made.
	target string
}

// parseQuery turns a decoded event into the trusted matching inputs. A webDomain is honoured only when it is an https
// URL; an http or schemeless one yields no host, so it can never match a site binding.
func parseQuery(pkg string, user int, signers []string, webDomain string) query {
	q := query{pkg: pkg, user: user, signers: slices.Clone(signers)}
	if h, ok := httpsHost(webDomain); ok {
		q.host = h
		q.reg = registrable(h)
	}
	return q
}

func httpsHost(webDomain string) (string, bool) {
	if webDomain == "" {
		return "", false
	}
	u, err := url.Parse(webDomain)
	if err != nil || u.Scheme != "https" {
		return "", false
	}
	h := strings.ToLower(u.Hostname())
	if h == "" {
		return "", false
	}
	return h, true
}

func normalizeHost(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			return strings.ToLower(u.Hostname())
		}
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if h, _, ok := strings.Cut(s, ":"); ok {
		s = h
	}
	return s
}

func registrable(host string) string {
	d, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return ""
	}
	return d
}

// match returns the entries to offer, in the records' given order. A record matches when it is bound to the app (package
// and a stored cert among the device's signers, or no cert yet on first use) or, for a trusted-for-site caller, to the
// site (exact host or same registrable domain), unless its apps are all in other profiles. A record with only a web binding never matches an app-only caller.
func match(q query, recs []vault.AutofillRecord) []candidate {
	out := make([]candidate, 0, len(recs))
	for _, r := range recs {
		target, cert, ok := appMatch(q, r)
		if ok {
			out = append(out, candidate{rec: r, bindTarget: target, bindCert: cert, target: q.pkg})
			continue
		}
		if r.For(q.pkg, q.user) && siteMatch(q, r) {
			out = append(out, candidate{rec: r, target: cmp.Or(q.reg, q.host)})
		}
	}
	return out
}

// appMatch reports whether the app is bound to the record. When it matches a binding that has no cert yet, it returns the
// target and the cert to remember (the smallest signer, chosen for a stable, deterministic result).
func appMatch(q query, r vault.AutofillRecord) (target, cert string, ok bool) {
	if q.pkg == "" || len(q.signers) == 0 {
		return "", "", false
	}
	for _, b := range r.Apps {
		if b.Package != q.pkg || (b.User != 0 || b.Main) && b.User != q.user {
			continue
		}
		if b.Cert != "" {
			if slices.Contains(q.signers, b.Cert) {
				return "", "", true
			}
			continue
		}
		return b.Target, slices.Min(q.signers), true
	}
	return "", "", false
}

func siteMatch(q query, r vault.AutofillRecord) bool {
	if q.host == "" {
		return false
	}
	for _, s := range r.Sites {
		h := normalizeHost(s)
		if h == "" {
			continue
		}
		if h == q.host {
			return true
		}
		if q.reg != "" && registrable(h) == q.reg {
			return true
		}
	}
	return false
}

// at says whether the login is for this very host. With near, a host above or below it counts as well, but not one beside it:
// two services of one company may know the same name with different passwords.
func (q query) at(r vault.AutofillRecord, near bool) bool {
	host := strings.TrimPrefix(q.host, "www.")
	return host != "" && slices.ContainsFunc(r.Sites, func(s string) bool {
		h := strings.TrimPrefix(normalizeHost(s), "www.")
		return h == host || near && h != "" && (strings.HasSuffix(h, "."+host) || strings.HasSuffix(host, "."+h))
	})
}
