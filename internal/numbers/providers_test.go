package numbers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/plivo"
	"github.com/popcan-app/popcan/internal/telephony/vonage"
)

const plAuthID = "MAEXAMPLE0000000000A"

func newProviderEnv(t *testing.T) (*testEnv, *memory.Store) {
	a := apitest.New(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch {
		case r.URL.Path == "/account/numbers":
			if r.Form.Get("api_key") != "vn-key" || r.Form.Get("api_secret") != "vn-secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, `{"count":1,"numbers":[{"country":"GB","msisdn":"447700900123","features":["SMS"]}]}`)
		case r.URL.Path == "/sms/json":
			_, _ = io.WriteString(w, `{"messages":[{"status":"0","message-id":"p1","message-price":"0.0333"},{"status":"5","error-text":"Internal error"}]}`)
		case strings.HasPrefix(r.URL.Path, "/v1/Account/"+plAuthID+"/Number/"):
			if u, p, _ := r.BasicAuth(); u != plAuthID || p != "pl-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, `{"meta":{"next":null},"objects":[{"number":"14155550101","sms_enabled":true,"voice_enabled":false}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	sec := memory.New()
	set := &settingsFake{m: map[string]string{}}
	svc := New(Options{
		Store: a.Store, Secrets: sec, Settings: set, Now: func() time.Time { return clock },
		Providers: []telephony.Provider{vonage.New(srv.URL, srv.Client()), plivo.New(srv.URL, srv.Client())},
	})
	Register(a.API, svc, func(context.Context) string { return "https://popcan.example.com/" })
	a.Start()
	a.Owner()
	return &testEnv{a: a, svc: svc, sec: sec, set: set}, sec
}

func TestVonageSignatureSecretInStash(t *testing.T) {
	e, sec := newProviderEnv(t)
	ctx := context.Background()
	if _, err := e.svc.Connect(ctx, NumbersAccountInput{Provider: "vonage", Name: "Vonage", Account: "vn-key", Secret: "vn-secret"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("vonage without a signature secret: %v", err)
	}
	if _, err := e.svc.Connect(ctx, NumbersAccountInput{Provider: "vonage", Name: "Vonage", Account: "vn-key", Secret: "vn-secret", SigSecret: "a\nb"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("newline in the signature secret: %v", err)
	}
	acc, err := e.svc.Connect(ctx, NumbersAccountInput{Provider: "vonage", Name: "Vonage", Account: "vn-key", Secret: "vn-secret", SigSecret: "sig-secret"})
	if err != nil || acc.PublicKey != "" || acc.SignsURL {
		t.Fatalf("%v %+v", err, acc)
	}
	r, _ := e.a.Store.Q.TelAccountGet(ctx, acc.ID)
	if r.PublicKey != "" {
		t.Fatal("signature secret stored outside Stash")
	}
	cred, err := e.svc.creds(ctx, r)
	if err != nil || cred.Secret != "vn-secret" || cred.Key != "sig-secret" {
		t.Fatalf("creds %+v", cred)
	}
	if _, err := e.svc.UpdateAccount(ctx, acc.ID, NumbersAccountInput{Name: "Vonage 2", Account: "vn-key", SigSecret: "sig-2"}); err != nil {
		t.Fatal(err)
	}
	if cred, _ := e.svc.creds(ctx, r); cred.Secret != "vn-secret" || cred.Key != "sig-2" {
		t.Fatalf("update lost a part %+v", cred)
	}
	if _, err := e.svc.UpdateAccount(ctx, acc.ID, NumbersAccountInput{Name: "Vonage 3", Account: "vn-key"}); err != nil {
		t.Fatal(err)
	}
	if cred, _ := e.svc.creds(ctx, r); cred.Secret != "vn-secret" || cred.Key != "sig-2" {
		t.Fatalf("an empty update changed the secrets %+v", cred)
	}
	if sec.Len() != 1 {
		t.Fatalf("stash entries %d", sec.Len())
	}

	now := strconv.FormatInt(clock.Unix(), 10)
	ps := map[string]string{"msisdn": "15550150", "to": "447700900123", "messageId": "m1", "text": "hello", "type": "text", "timestamp": now, "api-key": "vn-key"}
	ps["sig"] = vonage.Signature("sig-2", ps)
	q := url.Values{}
	for k, v := range ps {
		q.Set(k, v)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, e.a.Server.URL+acc.HookPath+"?"+q.Encode(), nil)
	res, err := e.a.Server.Client().Do(req)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("vonage hook %v %d", err, res.StatusCode)
	}
	_ = res.Body.Close()
	if e.svc.Unread(ctx) != 1 {
		t.Fatal("vonage message not stored")
	}
}

func TestPlivoHookUsesServerOrigin(t *testing.T) {
	e, _ := newProviderEnv(t)
	ctx := context.Background()
	acc, err := e.svc.Connect(ctx, NumbersAccountInput{Provider: "plivo", Name: "Plivo", Account: plAuthID, Secret: "pl-token"})
	if err != nil || !acc.SignsURL || !acc.Releases || !acc.Calls {
		t.Fatalf("%v %+v", err, acc)
	}
	form := map[string]string{"From": "15550150", "To": "14155550101", "Text": "hi", "Type": "sms", "MessageUUID": "u1"}
	v := url.Values{}
	for k, x := range form {
		v.Set(k, x)
	}
	for name, base := range map[string]string{"local host": e.a.Server.URL, "origin": "https://popcan.example.com"} {
		sig := plivo.Signature("pl-token", base+acc.HookPath, "n1", form)
		code, _ := e.postHook(t, acc.HookPath, v, http.Header{"X-Plivo-Signature-V3": {sig}, "X-Plivo-Signature-V3-Nonce": {"n1"}})
		want := 401
		if name == "origin" {
			want = 200
		}
		if code != want {
			t.Errorf("%s: %d, want %d", name, code, want)
		}
	}
	if e.svc.Unread(ctx) != 1 {
		t.Fatal("plivo message not stored")
	}
}

func TestSettingsDefsMatchAndAreOwnerOnly(t *testing.T) {
	found := 0
	for _, d := range settings.Builtin {
		want, ok := defaults[d.Key]
		if !ok {
			continue
		}
		found++
		if d.Default != want || !d.Owner || d.Validate(want) != nil {
			t.Errorf("%s: default %q owner %v", d.Key, d.Default, d.Owner)
		}
	}
	if found != len(defaults) {
		t.Fatalf("settings defines %d of %d numbers keys", found, len(defaults))
	}
}

func TestVonagePartialSendIsBooked(t *testing.T) {
	e, _ := newProviderEnv(t)
	ctx := context.Background()
	if _, err := e.svc.Connect(ctx, NumbersAccountInput{Provider: "vonage", Name: "Vonage", Account: "vn-key", Secret: "vn-secret", SigSecret: "sig"}); err != nil {
		t.Fatal(err)
	}
	ov, _ := e.svc.Overview(ctx)
	if _, err := e.svc.Send(ctx, ownerView, SmsSendInput{Line: ov.Lines[0].ID, To: "+15550142", Text: strings.Repeat("long ", 80)}); !errors.Is(err, ErrPartial) {
		t.Fatalf("partial send: %v", err)
	}
	if c, _ := e.a.Do(http.MethodPost, "/api/v1/numbers/send", `{"line":"`+ov.Lines[0].ID+`","to":"+15550143","text":"x"}`); c != 502 {
		t.Fatalf("api %d", c)
	}
	th, _ := e.a.Store.Q.TelThreadByPeer(ctx, db.TelThreadByPeerParams{LineID: ov.Lines[0].ID, Peer: "+15550142"})
	d, _ := e.svc.Thread(ctx, ownerView, th.ID)
	if len(d.Messages) != 1 || d.Messages[0].Status != StatusPartial {
		t.Fatalf("partial message not stored %+v", d.Messages)
	}
	u, _ := e.svc.Usage(ctx)
	if u.Sent != 2 || len(u.Spend) != 1 || u.Spend[0] != (NumbersMoney{Micros: 66_600, Currency: "EUR"}) || u.Accounts[0].PriceUnknown {
		t.Fatalf("partial cost not booked %+v", u)
	}
}
