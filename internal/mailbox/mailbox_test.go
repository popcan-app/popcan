package mailbox

import "testing"

func TestServerValid(t *testing.T) {
	cases := []struct {
		s    Server
		want bool
	}{
		{Server{Host: "imap.example.com", Port: 993, Security: SecurityTLS}, true},
		{Server{Host: "localhost", Port: 1143, Security: SecurityNone}, true},
		{Server{Host: "", Port: 993, Security: SecurityTLS}, false},
		{Server{Host: "a b", Port: 993, Security: SecurityTLS}, false},
		{Server{Host: "user@host", Port: 993, Security: SecurityTLS}, false},
		{Server{Host: "imap.example.com", Port: 0, Security: SecurityTLS}, false},
		{Server{Host: "imap.example.com", Port: 70000, Security: SecurityTLS}, false},
		{Server{Host: "imap.example.com", Port: 993, Security: "ssl"}, false},
	}
	for _, c := range cases {
		if got := c.s.Valid(); got != c.want {
			t.Errorf("%+v: %v", c.s, got)
		}
	}
	if (Server{Host: "::1", Port: 25}).Addr() != "[::1]:25" {
		t.Fatal("addr")
	}
}
