package msgscan

import (
	"strings"
	"testing"
)

func TestCode(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Use 482 113 to sign in. It expires in 10 minutes.", "482 113"},
		{"Your Greenleaf code is 739204. Don't share it.", "739204"},
		{"Test Shop: confirm your phone with 551-090.", "551 090"},
		{"G-123456 is your Google verification code.", "123456"},
		{"Ваш код: 4821", "4821"},
		{"Your code for 2026 is 5512", "5512"},
		{"Receipt: €9.99 charged to your card ending 4242.", ""},
		{"Your parcel arrives today between 16:00 and 18:00.", ""},
		{"Call +1 555 0101 to confirm", ""},
		{"Hi Alex, the room was taken, so we start a bit later.", ""},
		{"Your verification code is 12", ""},
		{"Your order 123456789012 is confirmed", ""},
		{"Login code 1234abc", ""},
		{"code 12.50 total", ""},
		{"Your Greenleaf sign-in code: A7K9QX", "A7K9QX"},
		{"Verification code\n\n  4KP2ZR7  \n\nIt expires soon.", "4KP2ZR7"},
		{"Use code ABCDEFG to save 10%", ""},
		{"Your code is ab12cd", ""},
		{"Your code was sent to user@EXAMPLE1.test", ""},
		{"Order XK2291PQ shipped", ""},
		{"Your login code is in the app. Ticket ref Q7Z8X9Y1 was opened earlier this week by the help desk", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := Code(c.in); got != c.want {
			t.Errorf("Code(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestLure(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"Your account is locked! Verify at example.test/now", true},
		{"You won a prize, claim at https://deals.example.org", true},
		{"Are we still on for dinner tonight?", false},
		{"Your account is locked. Call the bank.", false},
		{"See example.test for the menu", false},
		{"Mail me at a@b.example, urgent", false},
	}
	for _, c := range cases {
		if got := Lure(c.in); got != c.want {
			t.Errorf("Lure(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestLinks(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		anchors []Anchor
		url     string
		kind    string
	}{
		{"confirm path", "Confirm your address: https://greenleaf.example/verify?t=abc123.", nil, "https://greenleaf.example/verify?t=abc123", LinkConfirm},
		{"magic sign-in", "", []Anchor{{URL: "https://app.example.com/auth/magic?token=zz", Text: "Sign in"}}, "https://app.example.com/auth/magic?token=zz", LinkMagic},
		{"button text on a tracked link", "", []Anchor{{URL: "https://click.example.net/ls/q1w2e3", Text: "Confirm email"}}, "https://click.example.net/ls/q1w2e3", LinkConfirm},
		{"token after the hash", "Verify your email: https://app.example.com/#/verify?token=ab%2Fcd", nil, "https://app.example.com/#/verify?token=ab%2Fcd", LinkMagic},
		{"key after the hash", "", []Anchor{{URL: "https://app.example.com/verify?t=1#key=zz", Text: "Verify"}}, "https://app.example.com/verify?t=1#key=zz", LinkConfirm},
		{"reset", "Reset it here https://shop.example.org/password/reset/9f8e7d", nil, "https://shop.example.org/password/reset/9f8e7d", LinkReset},
		{"unsubscribe is cut", "", []Anchor{{URL: "https://news.example.com/unsubscribe?code=1", Text: "Unsubscribe"}}, "", ""},
		{"confirm unsubscribe is cut", "", []Anchor{{URL: "https://news.example.com/confirm?list=1", Text: "Confirm unsubscribe"}}, "", ""},
		{"privacy page", "Read https://greenleaf.example/privacy for more", nil, "", ""},
		{"image is cut", "", []Anchor{{URL: "https://cdn.example.com/verify.png", Text: "verify"}}, "", ""},
		{"plain link", "See https://greenleaf.example/menu today", nil, "", ""},
		{"credentials in url", "", []Anchor{{URL: "https://user:pw@greenleaf.example/verify", Text: "Verify"}}, "", ""},
		{"escapes make it too long", "", []Anchor{{URL: "https://greenleaf.example/verify/" + strings.Repeat("\u00e9", 900), Text: "Verify"}}, "", ""},
		{"javascript scheme", "", []Anchor{{URL: "javascript:alert(1)", Text: "Confirm"}}, "", ""},
		{"best of two", "Unsubscribe: https://greenleaf.example/unsubscribe", []Anchor{{URL: "https://greenleaf.example/activate/abc", Text: "Activate"}}, "https://greenleaf.example/activate/abc", LinkConfirm},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l, ok := BestLink(c.text, c.anchors)
			if ok != (c.url != "") || l.URL != c.url || ok && l.Kind != c.kind {
				t.Fatalf("got %+v %v, want %q %q (all %+v)", l, ok, c.url, c.kind, Links(c.text, c.anchors))
			}
		})
	}
}

func TestMaskURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://greenleaf.example/verify?t=abc123&u=7", "https://greenleaf.example/…"},
		{"https://greenleaf.example/reset/0123456789abcdef0123", "https://greenleaf.example/…"},
		{"https://greenleaf.example/a/b", "https://greenleaf.example/…"},
		{"https://greenleaf.example/", "https://greenleaf.example"},
		{"https://user:pw@greenleaf.example/v/Ab12Cd", "https://greenleaf.example/…"},
		{"https://greenleaf.example/a#token=abc", "https://greenleaf.example/…"},
		{"not a url", ""},
	}
	for _, c := range cases {
		if got := MaskURL(c.in); got != c.want {
			t.Errorf("MaskURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func FuzzLinks(f *testing.F) {
	for _, s := range []string{"https://a.example/verify?x=1", "http://\xff/confirm", "https://[::1]:80/login", "https://a.example/%zz"} {
		f.Add(s, "Confirm")
	}
	f.Fuzz(func(t *testing.T, text, label string) {
		ls := Links(text, []Anchor{{URL: text, Text: label}})
		if len(ls) > MaxLinks {
			t.Fatal(len(ls))
		}
		for _, l := range ls {
			if l.Score < 0 || l.Score > 1 || len(l.URL) > 2*maxURL {
				t.Fatalf("%+v", l)
			}
			_ = MaskURL(l.URL)
		}
	})
}

func FuzzCode(f *testing.F) {
	for _, s := range []string{"code 482 113", "otp 1-2-3-4", "pin \xff 9999", "код 12345678 9"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c := Code(s)
		if len(c) > 10 {
			t.Fatalf("code too long: %d", len(c))
		}
		_ = Lure(s)
	})
}
