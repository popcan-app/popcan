package csvimport

import (
	"errors"
	"strings"
	"testing"
)

func TestParseFormats(t *testing.T) {
	cases := []struct {
		name, in  string
		want      int
		skipped   int
		firstName string
		err       error
	}{
		{"browser", "name,url,username,password,note\nShop,https://shop.example.com/login,me@example.com,correct-horse,hi\n", 1, 0, "Shop", nil},
		{"vault export", "folder,favorite,type,name,notes,fields,reprompt,login_uri,login_username,login_password,login_totp\n,,login,Mail,,,0,https://mail.example.org,me,pw1,JBSWY3DPEHPK3PXP\n", 1, 0, "Mail", nil},
		{"name from url", "\uFEFFurl,username,password\nhttps://user@app.example.net:8443/x,me,pw\n", 1, 0, "app.example.net:8443", nil},
		{"no password column", "name,user\na,b\n", 0, 0, "", ErrFormat},
		{"empty password skipped", "name,password\na,\nb,pw\n", 1, 1, "b", nil},
		{"empty", "", 0, 0, "", ErrFormat},
		{"ragged rows", "name,password,note\na,pw\nb\n", 1, 1, "a", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := Parse([]byte(c.in))
			if !errors.Is(err, c.err) {
				t.Fatalf("err %v", err)
			}
			if len(r.Logins) != c.want || r.Skipped != c.skipped {
				t.Fatalf("got %d logins, %d skipped", len(r.Logins), r.Skipped)
			}
			if c.want > 0 && r.Logins[0].Name != c.firstName {
				t.Fatalf("name %q", r.Logins[0].Name)
			}
		})
	}
}

func TestCaps(t *testing.T) {
	if _, err := Parse(make([]byte, MaxBytes+1)); !errors.Is(err, ErrTooLarge) {
		t.Fatal("size cap")
	}
	var b strings.Builder
	b.WriteString("name,password\n")
	for range MaxRows + 10 {
		b.WriteString("a,b\n")
	}
	r, err := Parse([]byte(b.String()))
	if err != nil || len(r.Logins) != MaxRows || r.Skipped != 10 {
		t.Fatalf("row cap: %d %d %v", len(r.Logins), r.Skipped, err)
	}
	long := strings.Repeat("é", MaxField)
	r, _ = Parse([]byte("name,password\nx," + long + "\n"))
	if len(r.Logins[0].Password) > MaxField {
		t.Fatal("field cap")
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte("name,url,username,password\na,https://example.com,u,p\n"))
	f.Add([]byte("password\n\"unterminated\n"))
	f.Add([]byte("\xff\xfe,password\n\x00,\x00\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		r, err := Parse(data)
		if err != nil {
			return
		}
		if len(r.Logins) > MaxRows {
			t.Fatal("row cap")
		}
		for _, l := range r.Logins {
			if l.Password == "" && l.TOTP == "" || l.Name == "" || len(l.Password) > MaxField {
				t.Fatalf("bad login")
			}
		}
	})
}

func TestACommaInsideAnAddressIsNoOtherSite(t *testing.T) {
	for in, want := range map[string]string{
		"https://shop.example/login?ids=1,bank.example":         "shop.example",
		"https://shop.example/a,b":                              "shop.example",
		"https://shop.example/?to=1,https://bank.example":       "shop.example",
		"https://shop.example, https://www.shop.example/log-in": "shop.example www.shop.example",
		"shop.example": "shop.example",
	} {
		if sites, _ := Places(in); strings.Join(sites, " ") != want {
			t.Errorf("%s: %q", in, sites)
		}
	}
}
