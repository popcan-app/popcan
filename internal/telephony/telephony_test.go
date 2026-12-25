package telephony

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"+1 (555) 010-1":    "+15550101",
		"79001234567":       "+79001234567",
		" +44 7700 900456 ": "+447700900456",
		"Greenleaf":         "Greenleaf",
		"G-Leaf\u202e":      "G-Leaf",
		"12345":             "12345",
		"":                  "",
		"12":                "",
		"+1234567890123456": "",
		"\x00\x01":          "",
		"Very Long Sender Name That Goes On And On": "Very Long Sender Name That Goes",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func FuzzNormalize(f *testing.F) {
	for _, s := range []string{"+1 555", "abc", "\xff", "++1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if n := Normalize(s); len(n) > 40 {
			t.Fatalf("too long: %q", n)
		}
	})
}

func TestParseMoney(t *testing.T) {
	cases := []struct {
		in, cur string
		want    Money
		ok      bool
	}{
		{"7.42", "usd", Money{7_420_000, "USD"}, true},
		{"-0.00750", "USD", Money{-7_500, "USD"}, true},
		{"-3.20", "USD", Money{-3_200_000, "USD"}, true},
		{"-0.5", "EUR", Money{-500_000, "EUR"}, true},
		{"+1", "USD", Money{1_000_000, "USD"}, true},
		{" -12.5 ", "usd", Money{-12_500_000, "USD"}, true},
		{"-", "USD", Money{}, false},
		{"--1", "USD", Money{}, false},
		{"+-1", "USD", Money{}, false},
		{"1-", "USD", Money{}, false},
		{"garbage", "USD", Money{}, false},
		{"0.0333000012", "EUR", Money{33_300, "EUR"}, true},
		{"12", "", Money{12_000_000, ""}, true},
		{".5", "dollars", Money{500_000, ""}, true},
		{"", "USD", Money{}, false},
		{"1e5", "USD", Money{}, false},
		{"1.2.3", "USD", Money{}, false},
		{"99999999999999999999", "USD", Money{}, false},
		{"NaN", "USD", Money{}, false},
	}
	for _, c := range cases {
		got, ok := ParseMoney(c.in, c.cur)
		if ok != c.ok || got != c.want {
			t.Errorf("ParseMoney(%q, %q) = %+v %v", c.in, c.cur, got, ok)
		}
	}
}

func TestMoneyAbs(t *testing.T) {
	if got := (Money{-7_500, "USD"}).Abs(); got != (Money{7_500, "USD"}) {
		t.Fatal(got)
	}
	if got := (Money{3, ""}).Abs(); got != (Money{3, ""}) {
		t.Fatal(got)
	}
}

func TestAmount(t *testing.T) {
	var v struct {
		A Amount `json:"a"`
		B Amount `json:"b"`
		C Amount `json:"c"`
	}
	if err := json.Unmarshal([]byte(`{"a":10.34,"b":"0.05","c":null}`), &v); err != nil || v.A != "10.34" || v.B != "0.05" || v.C != "" {
		t.Fatalf("%v %+v", err, v)
	}
}

func TestSortCalls(t *testing.T) {
	calls := make([]Call, MaxCalls+3)
	for i := range calls {
		calls[i] = Call{RemoteID: string(rune('a' + i%26)), At: time.Unix(int64(len(calls)-i), 0)}
	}
	got := SortCalls(calls)
	if len(got) != MaxCalls || got[0].At.Unix() != 4 || got[len(got)-1].At.Unix() != int64(MaxCalls+3) {
		t.Fatalf("%d %v %v", len(got), got[0].At, got[len(got)-1].At)
	}
}

func FuzzParseMoney(f *testing.F) {
	for _, s := range []string{"1.00", "-0.0075", "9999999999.999999", "x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if m, ok := ParseMoney(s, "usd"); ok && (m.Micros < -maxMoney || m.Micros > maxMoney || m.Abs().Micros < 0) {
			t.Fatalf("out of range: %d", m.Micros)
		}
	})
}

func TestOnlyAFailedDialIsCertain(t *testing.T) {
	get := func(url string) error {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		_, _, err := Do(t.Context(), http.DefaultClient, req)
		return err
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		c, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			_ = c.Close()
		}
	}))
	if err := get(srv.URL); !errors.Is(err, ErrUnsure) || !errors.Is(err, ErrConnect) {
		t.Fatal("the server had the request", err)
	}
	srv.Close()
	if err := get(srv.URL); !errors.Is(err, ErrConnect) || errors.Is(err, ErrUnsure) {
		t.Fatal("nobody answered the dial", err)
	}
}

func TestEmergencyNumbersHoweverTheyAreWritten(t *testing.T) {
	t.Parallel()
	for typed, want := range map[string]bool{
		"112": true, "9 1 1": true, "+1 911": true, "0044 112": true, "*31#112": true, "112#": true, "+112": true, "1911": true,
		"+1 415 555 0142": false, "+1 911 555 0142": false, "+15550142": false, "62266": false, "": false,
	} {
		if got := IsEmergency(DialKeys(typed), false); got != want {
			t.Errorf("%q: %v", typed, got)
		}
	}
}

func FuzzIsEmergency(f *testing.F) {
	for _, s := range []string{"112", "*31#+49112", "0011911", "+1", "****", "9999999999999999"} {
		f.Add(s, false)
	}
	f.Fuzz(func(t *testing.T, s string, own bool) {
		if len(s) > 64 {
			return
		}
		if n := DialKeys(s); IsEmergency(n, own) != IsEmergency(n+"#", own) {
			t.Fatal("a hash at the end changes what is dialled")
		}
	})
}
