package deviceapi_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestPasskeyMethods(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	var synced deviceapi.Passkeys
	var answered deviceapi.PasskeyResponse
	srv.Handle("passkeys.sync", func(c *deviceapitest.Call) (any, error) {
		_ = json.Unmarshal(c.Params, &synced)
		return map[string]int{"count": len(synced.Passkeys)}, nil
	})
	srv.Handle("passkeys.list", func(*deviceapitest.Call) (any, error) {
		return deviceapi.Passkeys{Passkeys: []deviceapi.Passkey{{ID: "a", RPID: "example.com", UserName: "ada", UserHandle: "h"}}}, nil
	})
	srv.Handle("passkey.respond", func(c *deviceapitest.Call) (any, error) {
		_ = json.Unmarshal(c.Params, &answered)
		return map[string]bool{"answered": true}, nil
	})
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	n, err := c.PasskeysSync(t.Context(), deviceapi.Passkeys{Passkeys: []deviceapi.Passkey{{ID: "a", RPID: "example.com", UserName: "ada", UserHandle: "h"}}})
	if err != nil || n != 1 {
		t.Fatalf("sync n=%d err=%v", n, err)
	}
	if len(synced.Passkeys) != 1 || synced.Passkeys[0].RPID != "example.com" {
		t.Fatalf("synced %+v", synced)
	}

	list, err := c.PasskeysList(t.Context())
	if err != nil || len(list) != 1 || list[0].ID != "a" {
		t.Fatalf("list %+v err=%v", list, err)
	}

	if err := c.PasskeyRespond(t.Context(), deviceapi.PasskeyResponse{RequestID: "r1", Signature: "sig"}); err != nil {
		t.Fatal(err)
	}
	if answered.RequestID != "r1" || answered.Signature != "sig" {
		t.Fatalf("answered %+v", answered)
	}
}

func TestPasskeysSyncNilIsEmptyArray(t *testing.T) {
	srv := deviceapitest.New(deviceapitest.Default())
	var raw json.RawMessage
	srv.Handle("passkeys.sync", func(c *deviceapitest.Call) (any, error) {
		raw = c.Params
		return map[string]int{"count": 0}, nil
	})
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.PasskeysSync(t.Context(), deviceapi.Passkeys{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"passkeys":[]`) {
		t.Fatalf("want empty array, got %s", raw)
	}
}

func TestDecodePasskeyCreate(t *testing.T) {
	good := `{"requestId":"r1","rp":{"id":"example.com","name":"Example"},"user":{"id":"dXNlcg","name":"ada","displayName":"Ada"},"origin":"https://example.com","package":"com.example","clientDataHash":"aGFzaA","pubKeyCredParams":[{"type":"public-key","alg":-7}],"attestation":"none"}`
	p, err := deviceapi.DecodePasskeyCreate([]byte(good))
	if err != nil || p.RequestID != "r1" || p.RP.ID != "example.com" || p.User.ID != "dXNlcg" {
		t.Fatalf("p=%+v err=%v", p, err)
	}
	if len(p.PubKeyCredParams) != 1 || p.PubKeyCredParams[0].Alg != -7 {
		t.Fatalf("params %+v", p.PubKeyCredParams)
	}
	for _, bad := range []string{``, `{}`, `{"rp":{"id":"x"}}`, `[1,2]`, `not json`} {
		if _, err := deviceapi.DecodePasskeyCreate([]byte(bad)); err == nil {
			t.Fatalf("want error for %q", bad)
		}
	}
	big := `{"requestId":"r","clientDataHash":"` + strings.Repeat("a", 20<<10) + `"}`
	if _, err := deviceapi.DecodePasskeyCreate([]byte(big)); err == nil {
		t.Fatal("want oversize error")
	}
}

func TestDecodePasskeyGetCapsAndHash(t *testing.T) {
	hash := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	good := `{"requestId":"r1","credentialId":"cred","rpId":"example.com","origin":"https://example.com","clientDataHash":"` + hash + `","userVerification":"required"}`
	p, err := deviceapi.DecodePasskeyGet([]byte(good))
	if err != nil || p.CredentialID != "cred" || p.RPID != "example.com" {
		t.Fatalf("p=%+v err=%v", p, err)
	}
	b, ok := p.Hash()
	if !ok || string(b) != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("hash %q ok=%v", b, ok)
	}
	if _, err := deviceapi.DecodePasskeyGet([]byte(`{}`)); err == nil {
		t.Fatal("want error for missing requestId")
	}
}

func TestDecodeRequestRef(t *testing.T) {
	r, err := deviceapi.DecodeRequestRef([]byte(`{"requestId":"r1"}`))
	if err != nil || r.RequestID != "r1" {
		t.Fatalf("r=%+v err=%v", r, err)
	}
	if _, err := deviceapi.DecodeRequestRef([]byte(`{}`)); err == nil {
		t.Fatal("want error")
	}
}

func FuzzDecodePasskeyCreate(f *testing.F) {
	f.Add([]byte(`{"requestId":"r1","rp":{"id":"example.com"},"user":{"id":"u"},"pubKeyCredParams":[{"type":"public-key","alg":-7}]}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		p, err := deviceapi.DecodePasskeyCreate(data)
		if err != nil {
			return
		}
		if len(p.PubKeyCredParams) > 16 || len(p.ExcludeCredentials) > 64 || len(p.Package) > 255 {
			t.Fatal("caps exceeded")
		}
		_, _ = p.Hash()
	})
}

func FuzzDecodePasskeyGet(f *testing.F) {
	f.Add([]byte(`{"requestId":"r1","rpId":"example.com","clientDataHash":"aGFzaA"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		p, err := deviceapi.DecodePasskeyGet(data)
		if err != nil {
			return
		}
		if len(p.Package) > 255 {
			t.Fatal("package cap")
		}
		_, _ = p.Hash()
	})
}

func FuzzDecodeRequestRef(f *testing.F) {
	f.Add([]byte(`{"requestId":"r1"}`))
	f.Fuzz(func(t *testing.T, data []byte) { _, _ = deviceapi.DecodeRequestRef(data) })
}
