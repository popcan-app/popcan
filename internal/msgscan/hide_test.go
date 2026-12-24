package msgscan

import (
	"strings"
	"testing"
)

func TestHide(t *testing.T) {
	long := strings.Repeat("Nothing to see here.\n", 600)
	cases := []struct {
		name, text, code string
		wide             bool
		want             string
	}{
		{"code and link", "Your code is 482 113, or open https://shop.example/v/Ab12Cd?t=secret now", "482 113", true, "Your code is <code 6>, or open https://shop.example/… now"},
		{"any scheme", "Open shopapp://verify?token=secret", "", true, "Open shopapp://verify/…"},
		{"upper case and markup", `<a href="HTTPS://Shop.example/verify/secret">go</a>`, "", true, `<a href="https://Shop.example/…">go</a>`},
		{"without a scheme", "Go to shop.example/verify/secret or www.shop.example/x or www.shop.example?t=secret", "", true, "Go to shop.example/… or www.shop.example/… or www.shop.example/…"},
		{"a code inside a link", "Your code is 482913, or open https://shop.example/verify?code=482913&token=secret now", "482913", true, "Your code is <code 6>, or open https://shop.example/… now"},
		{"a port or no path", "Go to shop.example:8443/verify/secret or shop.example?t=secret", "", true, "Go to shop.example:8443/… or shop.example/…"},
		{"credentials", "https://me:secret@shop.example/", "", true, "https://shop.example"},
		{"broken address", "see https://%zz/secret", "", true, "see <link>"},
		{"a receipt keeps its numbers", "Order 48291, 1299 EUR. Log in to see it.", "", false, "Order 48291, 1299 EUR. Log in to see it."},
		{"a receipt with a code", "Order 48291. Your code is 739204.", "739204", false, "Order 48291. Your code is <code 6>."},
		{"an address of mail stays", "Write to ann@example.org and/or call", "", true, "Write to ann@example.org and/or call"},
		{"a code far down", long + "Your code is 739204", "", true, long + "Your code is <code 6>"},
	}
	for _, c := range cases {
		if got, _ := Hide(c.text, c.code, c.wide); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

func TestSite(t *testing.T) {
	for in, want := range map[string]string{
		"www.Shop.example.": "shop.example", "a.shop.co.uk": "shop.co.uk", "other.co.uk": "other.co.uk", "ann.github.io": "ann.github.io",
		"192.0.2.7": "192.0.2.7", "2001:db8::1": "2001:db8::1", "localhost": "localhost", "": "",
	} {
		if got := Site(in); got != want {
			t.Errorf("Site(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRisk(t *testing.T) {
	cases := []struct {
		text string
		link Link
		want string
	}{
		{"Welcome to Greenleaf\nConfirm your email address to finish signing up.", Link{URL: "https://greenleaf.example/verify?t=1", Kind: LinkConfirm}, ""},
		{"Sign in to Greenleaf\nHere is your link.", Link{URL: "https://greenleaf.example/magic?token=1", Kind: LinkMagic}, ""},
		{"Подтвердите адрес почты", Link{URL: "https://greenleaf.example/confirm/1", Kind: LinkConfirm}, ""},
		{"Hello", Link{URL: "https://greenleaf.example/x", Kind: LinkReset}, RiskReset},
		{"Choose another password", Link{URL: "https://greenleaf.example/confirm/1", Kind: LinkConfirm}, RiskReset},
		{"Восстановление доступа", Link{URL: "https://greenleaf.example/confirm/1", Kind: LinkConfirm}, RiskReset},
		{"Confirm your payment of 20 EUR", Link{URL: "https://bank.example/confirm/1", Kind: LinkConfirm}, RiskPayment},
		{"Please confirm", Link{URL: "https://bank.example/confirm/transfer/1", Kind: LinkConfirm}, RiskPayment},
		{"A sign-in from a new device: approve it", Link{URL: "https://bank.example/confirm/1", Kind: LinkConfirm}, RiskDevice},
		{"Neue Anmeldung bestätigen", Link{URL: "https://bank.example/confirm/1", Kind: LinkConfirm}, RiskDevice},
		{"Confirm your new email address", Link{URL: "https://bank.example/confirm/1", Kind: LinkConfirm}, RiskEmail},
		{"Confirm", Link{URL: "https://bank.example/confirm-email-change?t=1", Kind: LinkConfirm}, RiskEmail},
	}
	for _, c := range cases {
		if got := Risk(c.text, c.link); got != c.want {
			t.Errorf("%q %s: %q, want %q", c.text, c.link.URL, got, c.want)
		}
	}
}

func FuzzHide(f *testing.F) {
	f.Add("Your code is 482913 https://a.example/x?t=1", "482913")
	f.Add("www.a.example/\xff \x00://", "")
	f.Fuzz(func(t *testing.T, text, code string) {
		if len(text) > 4096 {
			return
		}
		out, _ := Hide(text, code, true)
		if strings.Contains(out, "://a.example/x") {
			t.Fatal("an address stayed")
		}
		_ = Risk(text, Link{URL: text})
		_ = Site(text)
	})
}
