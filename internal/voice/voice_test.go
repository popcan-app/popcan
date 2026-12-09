package voice

import (
	"strings"
	"testing"
	"time"
)

func good() Account {
	return Account{ID: "tr_1", Host: "sip.example.com", Port: 5060, Transport: UDP, Username: "alex", Password: "pw"}
}

func TestAccountValidate(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Account)
		ok   bool
	}{
		{"good", func(*Account) {}, true},
		{"ip host", func(a *Account) { a.Host = "192.0.2.1" }, true},
		{"secure tls", func(a *Account) { a.Secure, a.Transport = true, TLS }, true},
		{"secure udp", func(a *Account) { a.Secure = true }, false},
		{"endpoint id", func(a *Account) { a.ID = EndpointAccount }, false},
		{"empty id", func(a *Account) { a.ID = "" }, false},
		{"bad host", func(a *Account) { a.Host = "sip example" }, false},
		{"host injection", func(a *Account) { a.Host = "a.example;transport=tcp" }, false},
		{"user crlf", func(a *Account) { a.Username = "a\r\nVia: x" }, false},
		{"user at", func(a *Account) { a.Username = "a@b" }, false},
		{"port", func(a *Account) { a.Port = 70000 }, false},
		{"transport", func(a *Account) { a.Transport = "sctp" }, false},
		{"long password", func(a *Account) { a.Password = strings.Repeat("x", 257) }, false},
		{"expiry", func(a *Account) { a.Expiry = 48 * time.Hour }, false},
		{"bad domain", func(a *Account) { a.Domain = "-x.example" }, false},
	}
	for _, c := range cases {
		a := good()
		c.edit(&a)
		if err := a.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: err %v", c.name, err)
		}
	}
}

func TestConfigValidate(t *testing.T) {
	c := Config{Trunks: []Account{good()}, Endpoint: Endpoint{Users: []User{{Name: "desk", Password: "pw"}}}, Media: Media{PortMin: 20000, PortMax: 20100}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	dup := c
	dup.Trunks = []Account{good(), good()}
	if dup.Validate() == nil {
		t.Error("duplicate trunk accepted")
	}
	users := c
	users.Endpoint.Users = []User{{Name: "desk", Password: "a"}, {Name: "desk", Password: "b"}}
	if users.Validate() == nil {
		t.Error("duplicate user accepted")
	}
	nopw := c
	nopw.Endpoint.Users = []User{{Name: "desk"}}
	if nopw.Validate() == nil {
		t.Error("user without password accepted")
	}
	ports := c
	ports.Media = Media{PortMin: 80, PortMax: 90}
	if ports.Validate() == nil {
		t.Error("privileged ports accepted")
	}
	many := Config{}
	for range MaxTrunks + 1 {
		many.Trunks = append(many.Trunks, good())
	}
	if many.Validate() == nil {
		t.Error("too many trunks accepted")
	}
}

func TestValidDigit(t *testing.T) {
	for _, r := range "0123456789*#ABCD" {
		if !ValidDigit(r) {
			t.Errorf("%q refused", r)
		}
	}
	for _, r := range "aE \n+" {
		if ValidDigit(r) {
			t.Errorf("%q accepted", r)
		}
	}
}

func FuzzValidHost(f *testing.F) {
	f.Add("sip.example.com")
	f.Add("a..b")
	f.Fuzz(func(t *testing.T, s string) {
		if ValidHost(s) && strings.ContainsAny(s, " ;\r\n@:<>") && !strings.Contains(s, ":") {
			t.Fatalf("accepted %q", s)
		}
	})
}
