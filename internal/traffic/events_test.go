package traffic

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestEventRoundTrip(t *testing.T) {
	f := Flow{
		Device: "d1", Package: "com.example.shop", UID: 10123, Host: "api.example.com", Dst: "203.0.113.7:443", Decrypted: true, Reason: "always",
		Method: "GET", URL: "https://api.example.com/v1", Status: 200, ReqHead: map[string]string{"Accept": "*/*"}, ReqBody: []byte("q"), RespBody: bytes.Repeat([]byte("x"), BodyCap+10),
		Start: time.Unix(1_700_000_000, 0).UTC(), Duration: time.Second,
	}
	line, err := EncodeEvent(Event{Flow: &f})
	if err != nil || !bytes.HasSuffix(line, []byte("\n")) {
		t.Fatal(err)
	}
	e, err := DecodeEvent(bytes.TrimSpace(line))
	if err != nil || e.Flow == nil {
		t.Fatal(err)
	}
	if e.Flow.Host != f.Host || string(e.Flow.ReqBody) != "q" || len(e.Flow.RespBody) != BodyCap || e.Flow.ID != 0 {
		t.Fatalf("%+v", e.Flow)
	}
	line, err = EncodeEvent(Event{Alert: &Alert{Package: "com.example.bank", UID: 10200, Host: "bank.example.com", Code: 48}})
	if err != nil {
		t.Fatal(err)
	}
	if e, err := DecodeEvent(line[:len(line)-1]); err != nil || e.Alert == nil || e.Alert.Code != 48 {
		t.Fatal(e, err)
	}
	if _, err := EncodeEvent(Event{}); err == nil {
		t.Fatal("empty event encoded")
	}
}

func TestDecodeEventRefusesHostileInput(t *testing.T) {
	for _, in := range []string{
		"",
		"{}",
		`{"flow":{},"alert":{}}`,
		`{"alert":{"host":"` + strings.Repeat("a", 300) + `"}}`,
		`{"alert":{"uid":-5}}`,
		`{"flow":{"status":1000}}`,
		`{"flow":{"duration":-1}}`,
		`{"flow":{"url":"` + strings.Repeat("u", 9000) + `"}}`,
		`{"flow":{"host":"\xff"}}`,
		strings.Repeat(" ", MaxEventLine+1),
	} {
		if _, err := DecodeEvent([]byte(in)); err == nil {
			t.Errorf("accepted %.40q", in)
		}
	}
	hs := make([]string, 70)
	for i := range hs {
		hs[i] = `"h` + itoa(i) + `":"v"`
	}
	many := `{"flow":{"reqHeaders":{` + strings.Join(hs, ",") + "}}}"
	if _, err := DecodeEvent([]byte(many)); err == nil {
		t.Error("accepted 70 headers")
	}
}

func FuzzDecodeEvent(f *testing.F) {
	f.Add([]byte(`{"flow":{"host":"a.example","reqBody":"cQ=="}}`))
	f.Add([]byte(`{"alert":{"package":"p","host":"h","code":42}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		e, err := DecodeEvent(b)
		if err != nil {
			return
		}
		if e.Flow != nil && (len(e.Flow.ReqBody) > BodyCap || len(e.Flow.RespBody) > BodyCap) {
			t.Fatal("body over cap")
		}
		if _, err := EncodeEvent(e); err != nil && e.Flow == nil && e.Alert == nil {
			t.Fatal(err)
		}
	})
}
