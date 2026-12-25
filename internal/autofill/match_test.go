package autofill

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/vault"
)

func TestHTTPSHost(t *testing.T) {
	cases := []struct {
		in   string
		host string
		ok   bool
	}{
		{"https://example.com", "example.com", true},
		{"https://login.example.com:8443/path", "login.example.com", true},
		{"https://EXAMPLE.com", "example.com", true},
		{"http://example.com", "", false},
		{"ftp://example.com", "", false},
		{"example.com", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		h, ok := httpsHost(c.in)
		if h != c.host || ok != c.ok {
			t.Errorf("httpsHost(%q) = %q,%v want %q,%v", c.in, h, ok, c.host, c.ok)
		}
	}
}

func rec(id string, sites []string, apps ...vault.AutofillAppBinding) vault.AutofillRecord {
	return vault.AutofillRecord{ID: id, Label: id, Sites: sites, Apps: apps}
}

func ids(cs []candidate) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.rec.ID
	}
	slices.Sort(out)
	return out
}

func TestMatchApp(t *testing.T) {
	recs := []vault.AutofillRecord{
		rec("certset", nil, vault.AutofillAppBinding{Target: "com.a", Package: "com.a", Cert: "C1"}),
		rec("wrongcert", nil, vault.AutofillAppBinding{Target: "com.a", Package: "com.a", Cert: "C2"}),
		rec("nocert", nil, vault.AutofillAppBinding{Target: "com.a", Package: "com.a"}),
		rec("otherpkg", nil, vault.AutofillAppBinding{Target: "com.b", Package: "com.b", Cert: "C1"}),
	}
	got := ids(match(parseQuery("com.a", 0, []string{"C1", "C3"}, ""), recs))
	if !slices.Equal(got, []string{"certset", "nocert"}) {
		t.Fatalf("app match offered %v", got)
	}
}

func TestMatchAppNoSignersNoMatch(t *testing.T) {
	recs := []vault.AutofillRecord{rec("nocert", nil, vault.AutofillAppBinding{Target: "com.a", Package: "com.a"})}
	if got := match(parseQuery("com.a", 0, nil, ""), recs); len(got) != 0 {
		t.Fatalf("a query without signers must not match any app binding: %v", ids(got))
	}
}

func TestMatchTOFUCertChoice(t *testing.T) {
	recs := []vault.AutofillRecord{rec("nocert", nil, vault.AutofillAppBinding{Target: "com.a", Package: "com.a"})}
	cs := match(parseQuery("com.a", 0, []string{"Cz", "Ca", "Cm"}, ""), recs)
	if len(cs) != 1 || cs[0].bindTarget != "com.a" || cs[0].bindCert != "Ca" {
		t.Fatalf("TOFU must bind the smallest signer deterministically: %+v", cs)
	}
}

func TestMatchUserScopedBinding(t *testing.T) {
	recs := []vault.AutofillRecord{rec("u2", nil, vault.AutofillAppBinding{Target: "com.a@2", Package: "com.a", User: 2, Cert: "C1"})}
	if got := match(parseQuery("com.a", 3, []string{"C1"}, ""), recs); len(got) != 0 {
		t.Fatalf("a binding scoped to profile 2 must not match profile 3: %v", ids(got))
	}
	if got := match(parseQuery("com.a", 2, []string{"C1"}, ""), recs); len(got) != 1 {
		t.Fatalf("a binding scoped to profile 2 must match profile 2: %v", ids(got))
	}
}

func TestALoginOfTheMainProfileIsNotOfferedInAnother(t *testing.T) {
	recs := []vault.AutofillRecord{rec("main", nil, vault.AutofillAppBinding{Target: "com.a@0", Package: "com.a", Main: true, Cert: "C1"})}
	for user, want := range map[int]int{0: 1, 10: 0} {
		if got := match(parseQuery("com.a", user, []string{"C1"}, ""), recs); len(got) != want {
			t.Errorf("profile %d: %v", user, ids(got))
		}
	}
}

func TestMatchSite(t *testing.T) {
	recs := []vault.AutofillRecord{
		rec("exact", []string{"example.com"}),
		rec("sub", []string{"login.example.com"}),
		rec("foreign", []string{"evil.example"}),
		rec("otheretld", []string{"example.org"}),
	}
	// Same registrable domain (example.com) matches exact and subdomain, not a foreign site.
	got := ids(match(parseQuery("com.chromium", 0, nil, "https://www.example.com"), recs))
	if !slices.Equal(got, []string{"exact", "sub"}) {
		t.Fatalf("site match offered %v", got)
	}
}

func TestMatchSiteNeedsTrustedWebDomain(t *testing.T) {
	recs := []vault.AutofillRecord{rec("site", []string{"example.com"})}
	// App-only caller (no webDomain): a web-only record is unbound and never offered.
	if got := match(parseQuery("com.a", 0, []string{"C1"}, ""), recs); len(got) != 0 {
		t.Fatalf("web-only record offered to an app-only caller: %v", ids(got))
	}
	// http webDomain is not https: no site match.
	if got := match(parseQuery("com.a", 0, nil, "http://example.com"), recs); len(got) != 0 {
		t.Fatalf("http webDomain produced a site match: %v", ids(got))
	}
}

func TestASiteOfferedOnlyInTheProfilesOfTheLogin(t *testing.T) {
	t.Parallel()
	sites := []string{"shop.example"}
	main := vault.AutofillAppBinding{Target: "com.a@0", Package: "com.a", Main: true}
	anywhere := vault.AutofillAppBinding{Target: "com.b", Package: "com.b"}
	recs := []vault.AutofillRecord{rec("main", sites, main), rec("site", sites), rec("both", sites, main, anywhere)}
	for _, c := range []struct {
		pkg  string
		user int
		want []string
	}{
		{"com.browser", 0, []string{"both", "main", "site"}},
		{"com.browser", 10, []string{"both", "site"}},
		{"com.a", 10, []string{"site"}},
	} {
		if got := ids(match(parseQuery(c.pkg, c.user, []string{"C1"}, "https://shop.example"), recs)); !slices.Equal(got, c.want) {
			t.Errorf("%s in %d: %v, want %v", c.pkg, c.user, got, c.want)
		}
	}
}
