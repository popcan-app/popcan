package msgscan

import "testing"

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
