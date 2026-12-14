package signals

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestScoring(t *testing.T) {
	at := clock
	sms := rec{kind: KindOTP, channel: ChannelSMS, at: at, sender: "Greenleaf", line: "tl_1", number: "+15550100", hasCode: true, addresses: []string{"+15550100"}}
	note := rec{kind: KindOTP, channel: ChannelNotification, at: at, sender: "Greenleaf", app: "com.greenleaf", hasCode: true}
	mail := rec{kind: KindLink, channel: ChannelMail, at: at, sender: "Greenleaf", mailbox: "ma_1", hasLink: true, addresses: []string{"me@example.com"}, hosts: []string{"greenleaf.example"}}
	smsOnly := Access{SMS: true}
	cases := []struct {
		name  string
		r     rec
		c     candidate
		score float64
	}{
		{"nothing", sms, candidate{access: smsOnly}, 0},
		{"leased app", note, candidate{apps: []string{"com.greenleaf"}}, 0.5},
		{"leased profile app", note, candidate{apps: []string{"com.greenleaf@10"}}, 0.5},
		{"other app", note, candidate{access: Access{Notifications: true}, apps: []string{"com.other"}}, 0},
		{"sender host in flows", mail, candidate{access: Access{Mail: true}, flows: []Flow{{Host: "api.greenleaf.example", Method: "GET", At: at.Add(-time.Hour)}}}, 0.4},
		{"typed number long ago", sms, candidate{access: smsOnly, typed: []typed{{value: "5550100", at: at.Add(-time.Hour)}}}, 0.4},
		{"typed number just now", sms, candidate{access: smsOnly, typed: []typed{{value: "15550100", at: at.Add(-time.Minute)}}}, 0.6},
		{"expectation", sms, candidate{access: smsOnly, expects: []expect{{q: Query{Channel: ChannelSMS, From: "green"}, at: at.Add(-time.Minute), until: at.Add(time.Minute)}}}, 0.3},
		{"expectation for mail", sms, candidate{access: smsOnly, expects: []expect{{q: Query{Channel: ChannelMail}, at: at, until: at.Add(time.Minute)}}}, 0},
		{"expectation ended", sms, candidate{access: smsOnly, expects: []expect{{q: Query{}, at: at.Add(-time.Hour), until: at.Add(-time.Second)}}}, 0},
		{"login post", sms, candidate{access: smsOnly, flows: []Flow{{Host: "x.example", Method: "POST", Path: "/api/login", At: at.Add(-30 * time.Second)}}}, 0.2},
		{"login post after", sms, candidate{access: smsOnly, flows: []Flow{{Host: "x.example", Method: "POST", Path: "/api/login", At: at.Add(time.Second)}}}, 0},
		{"everything is capped", note, candidate{
			apps: []string{"com.greenleaf"}, expects: []expect{{at: at, until: at.Add(time.Minute)}},
			flows: []Flow{{Host: "greenleaf.example", Method: "POST", Path: "/otp", At: at}},
		}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got, why := score(c.r, c.c); got != c.score {
				t.Fatalf("score %v %v, want %v", got, why, c.score)
			}
		})
	}
}

func TestRoute(t *testing.T) {
	r := rec{kind: KindOTP, channel: ChannelSMS, at: clock, line: "tl_1", number: "+15550100", hasCode: true, addresses: []string{"+15550100"}}
	typedNow := []typed{{value: "15550100", at: clock}}
	likely := candidate{work: "wk_a", access: Access{SMS: true}, typed: typedNow, expects: []expect{{at: clock, until: clock.Add(time.Minute)}}}
	maybe := candidate{work: "wk_b", access: Access{SMS: true}, typed: typedNow}
	weak := candidate{work: "wk_c", access: Access{SMS: true}, expects: []expect{{at: clock, until: clock.Add(time.Minute)}}}
	blind := candidate{work: "wk_d", typed: typedNow, expects: likely.expects}
	cases := []struct {
		name    string
		holders map[string]string
		cands   []candidate
		work    string
		score   float64
	}{
		{"line number held", map[string]string{"line:+15550100": "wk_x"}, []candidate{likely}, "wk_x", 1},
		{"line id held", map[string]string{"line:tl_1": "wk_y"}, nil, "wk_y", 1},
		{"other line held", map[string]string{"line:+15550199": "wk_x"}, nil, "", 0},
		{"best wins", nil, []candidate{maybe, likely}, "wk_a", 0.9},
		{"maybe alone", nil, []candidate{maybe}, "wk_b", 0.6},
		{"below maybe", nil, []candidate{weak}, "", 0},
		{"tie", nil, []candidate{maybe, {work: "wk_e", access: Access{SMS: true}, typed: typedNow}}, "", 0},
		{"not allowed", nil, []candidate{blind}, "", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := route(r, c.holders, c.cands)
			if got.work != c.work || got.score != c.score {
				t.Fatalf("got %+v", got)
			}
		})
	}
	mailRec := rec{channel: ChannelMail, mailbox: "ma_1", addresses: []string{"a@alias.example"}}
	if got := route(mailRec, map[string]string{"account:ma_1": "wk_m", "alias:a@alias.example": "wk_a"}, nil); got.work != "wk_a" {
		t.Fatalf("alias before mailbox: %+v", got)
	}
	if !slices.Equal(mailRec.keys(), []string{"alias:a@alias.example", "account:ma_1"}) {
		t.Fatal(mailRec.keys())
	}
}

func TestAddress(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Me@Example.com", "me@example.com"},
		{"+1 (555) 010-0100", "15550100100"},
		{"5550100", "5550100"},
		{"12345", ""},
		{"hello world", ""},
		{"a@b@c", ""},
		{"@example.com", ""},
		{"1234567890123456", ""},
		{strings.Repeat("\u023a", 120) + "@example.com", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := address(c.in); got != c.want {
			t.Errorf("address(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if !sameAddress("+15550100100", "5550100100") || sameAddress("a@example.com", "+15550100") {
		t.Fatal("sameAddress")
	}
	if !sameSite("mail.greenleaf.example", "api.greenleaf.example") || sameSite("greenleaf.example", "example") || sameSite("", "") {
		t.Fatal("sameSite")
	}
}

func FuzzAddress(f *testing.F) {
	for _, s := range []string{"+1 (555) 010-0100", "me@example.com", "a@b@c", "\xff@x", "12345678901234567890"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v := address(s)
		if len(v) > 254 {
			t.Fatal(len(v))
		}
		_ = sameAddress(v, s)
		_ = excerpt(s, v)
	})
}
