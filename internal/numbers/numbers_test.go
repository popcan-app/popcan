package numbers

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/twilio"
	"github.com/popcan-app/popcan/internal/telephony/zadarma"
)

var twSID = "AC" + strings.Repeat("e", 32)

const (
	zdKey    = "zd-key"
	zdSecret = "zd-secret"
	twToken  = "tw-token"
)

var (
	clock     = time.Unix(1_800_000_000, 0)
	ownerView = Viewer{Owner: true}
)

var twPN = "PN" + strings.Repeat("1", 32)

type providerFake struct {
	mu         sync.Mutex
	sent       []url.Values
	inbox      []map[string]string
	calls      []map[string]string
	released   []string
	failStatus int
	nullPrice  bool
	lookup     string
	lookups    int
}

func (f *providerFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasPrefix(r.URL.Path, "/v1/"):
		var params url.Values
		if r.Method == http.MethodGet {
			params = r.URL.Query()
		} else {
			b, _ := io.ReadAll(r.Body)
			params, _ = url.ParseQuery(string(b))
		}
		if r.Header.Get("Authorization") != zdKey+":"+zadarma.Sign(zdSecret, r.URL.Path, params) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"status":"error"}`)
			return
		}
		switch r.URL.Path {
		case "/v1/direct_numbers/":
			_, _ = io.WriteString(w, `{"status":"success","info":[{"number":"442038085555"}]}`)
		case "/v1/sms/send/":
			f.mu.Lock()
			f.sent = append(f.sent, params)
			f.mu.Unlock()
			_, _ = io.WriteString(w, `{"status":"success","messages":1}`)
		}
	case strings.HasPrefix(r.URL.Path, "/2010-04-01/"):
		if u, p, _ := r.BasicAuth(); u != twSID || p != twToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{}`)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/IncomingPhoneNumbers.json"):
			_, _ = io.WriteString(w, `{"incoming_phone_numbers":[{"sid":"`+twPN+`","phone_number":"+15550101","capabilities":{"sms":true,"voice":true}}]}`)
		case strings.HasSuffix(r.URL.Path, "/IncomingPhoneNumbers/"+twPN+".json") && r.Method == http.MethodDelete:
			f.mu.Lock()
			f.released = append(f.released, twPN)
			f.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/Calls.json"):
			f.mu.Lock()
			calls := append([]map[string]string(nil), f.calls...)
			f.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"calls": calls, "next_page_uri": nil})
		case strings.HasSuffix(r.URL.Path, "/Balance.json"):
			_, _ = io.WriteString(w, `{"balance":"12.50","currency":"USD"}`)
		case strings.HasSuffix(r.URL.Path, "/Usage/Records/ThisMonth.json"):
			_, _ = io.WriteString(w, `{"usage_records":[{"price":"7.42","price_unit":"usd"}]}`)
		case strings.HasSuffix(r.URL.Path, "/Messages.json") && r.Method == http.MethodPost:
			_ = r.ParseForm()
			f.mu.Lock()
			f.sent = append(f.sent, r.Form)
			fail, n, null := f.failStatus, len(f.sent), f.nullPrice
			f.mu.Unlock()
			if fail != 0 {
				w.WriteHeader(fail)
				_, _ = io.WriteString(w, `{}`)
				return
			}
			out := map[string]any{"sid": fmt.Sprintf("SM%032x", n), "price": "-0.0079", "price_unit": "USD"}
			if null {
				out["price"] = nil
			}
			_ = json.NewEncoder(w).Encode(out)
		case strings.Contains(r.URL.Path, "/Messages/SM"):
			f.mu.Lock()
			f.lookups++
			out := map[string]any{"price": nil, "price_unit": "USD"}
			if f.lookup != "" {
				out["price"] = f.lookup
			}
			f.mu.Unlock()
			_ = json.NewEncoder(w).Encode(out)
		case strings.HasSuffix(r.URL.Path, "/Messages.json"):
			f.mu.Lock()
			msgs := append([]map[string]string(nil), f.inbox...)
			f.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": msgs, "next_page_uri": nil})
		}
	default:
		http.NotFound(w, r)
	}
}

func zadarmaHook(result string) (url.Values, string) {
	m := hmac.New(sha1.New, []byte(zdSecret))
	m.Write([]byte(result))
	return url.Values{"event": {"SMS"}, "result": {result}}, base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(m.Sum(nil))))
}

type settingsFake struct {
	mu sync.Mutex
	m  map[string]string
}

func (f *settingsFake) Get(_ context.Context, key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.m[key]; ok {
		return v
	}
	return defaults[key]
}

func (f *settingsFake) set(key, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.m[key] = value
}

type testEnv struct {
	a     *apitest.Env
	svc   *Service
	sec   *memory.Store
	fake  *providerFake
	set   *settingsFake
	inbox *inbox.Service
	news  []NewSMS
}

func setup(t *testing.T) *testEnv {
	a := apitest.New(t)
	fake := &providerFake{}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	sec := memory.New()
	set := &settingsFake{m: map[string]string{}}
	ib := inbox.New(a.Store.Q, func() time.Time { return clock }, store.NopLogger())
	svc := New(Options{
		Store: a.Store, Secrets: sec, Settings: set, Approvals: ib, Now: func() time.Time { return clock },
		Providers: []telephony.Provider{zadarma.New(srv.URL, srv.Client()), twilio.New(srv.URL, srv.Client())},
	})
	ib.OnResolved(Asker, inbox.CallbackFunc(svc.Resolved))
	e := &testEnv{a: a, svc: svc, sec: sec, fake: fake, set: set, inbox: ib}
	svc.OnNew(func(_ context.Context, m NewSMS) { e.news = append(e.news, m) })
	Register(a.API, svc, func(context.Context) string { return "https://popcan.example.com" })
	a.Start()
	a.Owner()
	return e
}

func (e *testEnv) postHook(t *testing.T, path string, form url.Values, header http.Header) (int, string) {
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, e.a.Server.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	maps.Copy(req.Header, header)
	res, err := e.a.Server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestZadarmaEndToEnd(t *testing.T) {
	e := setup(t)
	code, body := e.a.Do(http.MethodPost, "/api/v1/numbers/accounts", `{"provider":"zadarma","name":"Zadarma","account":"zd-key","secret":"wrong"}`)
	if code != 422 || e.sec.Len() != 0 {
		t.Fatalf("bad credentials %d %s, secrets %d", code, body, e.sec.Len())
	}
	code, body = e.a.Do(http.MethodPost, "/api/v1/numbers/accounts", `{"provider":"zadarma","name":"Zadarma","account":"zd-key","secret":"zd-secret"}`)
	if code != 200 || strings.Contains(body, "zd-secret") {
		t.Fatalf("connect %d %s", code, body)
	}
	var acc NumbersAccount
	_ = json.Unmarshal([]byte(body), &acc)
	if acc.Polls || !acc.HasSecret || !strings.HasPrefix(acc.HookPath, HookPath) {
		t.Fatalf("account %+v", acc)
	}
	_, body = e.a.Do(http.MethodGet, "/api/v1/numbers", "")
	var ov NumbersOverview
	_ = json.Unmarshal([]byte(body), &ov)
	if len(ov.Lines) != 1 || ov.Lines[0].Number != "+442038085555" || len(ov.Lines[0].Caps) != 2 {
		t.Fatalf("overview %s", body)
	}
	line := ov.Lines[0]

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.a.Server.URL+acc.HookPath+"?zd_echo=check42", nil)
	res, err := e.a.Server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	echo, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if string(echo) != "check42" {
		t.Fatalf("echo %q", echo)
	}

	form, sig := zadarmaHook(`{"caller_id":"79001234567","caller_did":"442038085555","text":"Your Greenleaf code is 739 204."}`)
	if c, _ := e.postHook(t, acc.HookPath, form, http.Header{"Signature": {sig}}); c != 200 {
		t.Fatalf("hook %d", c)
	}
	if c, _ := e.postHook(t, acc.HookPath, form, http.Header{"Signature": {sig}}); c != 200 {
		t.Fatalf("replay %d", c)
	}
	attacks := map[string]struct {
		path string
		form url.Values
		h    http.Header
		want int
	}{
		"no signature":  {acc.HookPath, form, nil, 401},
		"forged":        {acc.HookPath, url.Values{"event": {"SMS"}, "result": {`{"caller_id":"1","caller_did":"442038085555","text":"x"}`}}, http.Header{"Signature": {sig}}, 401},
		"unknown hook":  {HookPath + "nope", form, http.Header{"Signature": {sig}}, 404},
		"other account": {HookPath + strings.Repeat("a", 43), form, http.Header{"Signature": {sig}}, 404},
	}
	for name, at := range attacks {
		if c, _ := e.postHook(t, at.path, at.form, at.h); c != at.want {
			t.Errorf("%s: %d, want %d", name, c, at.want)
		}
	}
	unknownLine, sig2 := zadarmaHook(`{"caller_id":"79001234567","caller_did":"15550999","text":"not mine"}`)
	if c, _ := e.postHook(t, acc.HookPath, unknownLine, http.Header{"Signature": {sig2}}); c != 200 {
		t.Fatalf("other number %d", c)
	}

	_, body = e.a.Do(http.MethodGet, "/api/v1/numbers/threads", "")
	var tl SmsThreadList
	_ = json.Unmarshal([]byte(body), &tl)
	if len(tl.Items) != 1 || tl.Items[0].Peer != "+79001234567" || tl.Items[0].Unread != 1 || !tl.Items[0].HasCode || len(e.news) != 1 || e.news[0].ID == "" || e.news[0].Code == "" || e.news[0].From != "+79001234567" || e.news[0].Number == "" {
		t.Fatalf("threads %s, news %v", body, e.news)
	}
	th := tl.Items[0]
	_, body = e.a.Do(http.MethodGet, "/api/v1/numbers/threads/"+th.ID, "")
	var d SmsThreadDetail
	_ = json.Unmarshal([]byte(body), &d)
	if len(d.Messages) != 1 || d.Messages[0].Code != "739 204" || d.Messages[0].Source != "hook" {
		t.Fatalf("thread %s", body)
	}

	code, body = e.a.Do(http.MethodPost, "/api/v1/numbers/send", `{"line":"`+line.ID+`","to":"+7 900 123-45-67","text":"Thanks"}`)
	if code != 200 {
		t.Fatalf("send %d %s", code, body)
	}
	var sr SmsSendResult
	_ = json.Unmarshal([]byte(body), &sr)
	if sr.Status != StatusSent || sr.Thread == nil {
		t.Fatalf("send result %s", body)
	}
	d = *sr.Thread
	if d.ID != th.ID || len(d.Messages) != 2 || d.Messages[1].Direction != "out" || d.LastDir != "out" {
		t.Fatalf("after send %s", body)
	}
	if len(e.fake.sent) != 1 || e.fake.sent[0].Get("number") != "79001234567" || e.fake.sent[0].Get("message") != "Thanks" {
		t.Fatalf("provider got %v", e.fake.sent)
	}

	if c, _ := e.a.Do(http.MethodPatch, "/api/v1/numbers/threads/"+th.ID, `{"unread":false}`); c != 204 && c != 200 {
		t.Fatalf("mark %d", c)
	}
	if e.svc.Unread(context.Background()) != 0 {
		t.Fatal("still unread")
	}
	if c, _ := e.a.Do(http.MethodPost, "/api/v1/numbers/blocked", `{"number":"+79001234567","blocked":true}`); c != 204 && c != 200 {
		t.Fatalf("block %d", c)
	}
	blockedForm, sig3 := zadarmaHook(`{"caller_id":"79001234567","caller_did":"442038085555","text":"again"}`)
	if c, _ := e.postHook(t, acc.HookPath, blockedForm, http.Header{"Signature": {sig3}}); c != 200 {
		t.Fatalf("blocked hook %d", c)
	}
	if e.svc.Unread(context.Background()) != 0 {
		t.Fatal("blocked number got through")
	}
	if c, b := e.a.Do(http.MethodPut, "/api/v1/numbers/lines/"+line.ID, `{"label":"UK number","accent":"danger","enabled":false}`); c != 200 || !strings.Contains(b, `"enabled":false`) {
		t.Fatalf("line %d %s", c, b)
	}
	if c, _ := e.a.Do(http.MethodPost, "/api/v1/numbers/send", `{"line":"`+line.ID+`","to":"+79001234567","text":"x"}`); c != 409 {
		t.Fatalf("send on a disabled line %d", c)
	}

	_, tok, _ := e.a.Auth.CreateAPIToken(context.Background(), "agent", []string{"numbers.read", "numbers.write"})
	owner := e.a.Token
	e.a.Token = tok
	e.set.set(KeySendSMS, SendNever)
	if c, _ := e.a.Do(http.MethodPost, "/api/v1/numbers/send", `{"line":"`+line.ID+`","to":"+79001234567","text":"x"}`); c != 403 && c != 409 {
		t.Fatalf("token sent sms %d", c)
	}
	if c, _ := e.a.Do(http.MethodGet, "/api/v1/numbers/threads", ""); c != 200 {
		t.Fatalf("token read %d", c)
	}
	e.a.Token = owner
	if c, _ := e.a.Do(http.MethodDelete, "/api/v1/numbers/accounts/"+acc.ID, ""); c != 204 && c != 200 {
		t.Fatalf("disconnect %d", c)
	}
	if e.sec.Len() != 0 {
		t.Fatal("secret left in Stash")
	}
	if ov, _ := e.svc.Overview(context.Background()); len(ov.Lines) != 0 || ov.Threads != 0 {
		t.Fatalf("left after disconnect %+v", ov)
	}
}

func TestTwilioWebhookAndPoll(t *testing.T) {
	e := setup(t)
	acc, err := e.svc.Connect(context.Background(), NumbersAccountInput{Provider: "twilio", Name: "Twilio", Account: twSID, Secret: twToken})
	if err != nil {
		t.Fatal(err)
	}
	if !acc.Polls {
		t.Fatal("twilio should poll")
	}
	form := url.Values{"MessageSid": {"SM1"}, "AccountSid": {twSID}, "From": {"+15550142"}, "To": {"+15550101"}, "Body": {"Are we still on for dinner tonight?"}}
	sig := twilio.Signature(twToken, "https://popcan.example.com"+acc.HookPath, form)
	if c, b := e.postHook(t, acc.HookPath, form, http.Header{"X-Twilio-Signature": {sig}}); c != 200 || !strings.Contains(b, "<Response>") {
		t.Fatalf("twilio hook %d %s", c, b)
	}
	wrongURL := twilio.Signature(twToken, "https://attacker.example.net"+acc.HookPath, form)
	if c, _ := e.postHook(t, acc.HookPath, form, http.Header{"X-Twilio-Signature": {wrongURL}}); c != 401 {
		t.Fatalf("signature for another URL: %d", c)
	}
	e.fake.inbox = []map[string]string{
		{"sid": "SM1", "from": "+15550142", "to": "+15550101", "body": "Are we still on for dinner tonight?", "direction": "inbound", "date_sent": clock.UTC().Format(time.RFC1123Z)},
		{"sid": "SM2", "from": "+15550150", "to": "+15550101", "body": "Code 551 090", "direction": "inbound", "date_sent": clock.UTC().Format(time.RFC1123Z)},
		{"sid": "SM3", "from": "+15550101", "to": "+15550150", "body": "outgoing", "direction": "outbound-api", "date_sent": clock.UTC().Format(time.RFC1123Z)},
	}
	e.svc.PollAll(context.Background())
	e.svc.PollAll(context.Background())
	tl, err := e.svc.Threads(context.Background(), ownerView, "", "", 0)
	if err != nil || len(tl.Items) != 2 {
		t.Fatalf("threads %+v %v", tl, err)
	}
	total := 0
	for _, th := range tl.Items {
		d, _ := e.svc.Thread(context.Background(), ownerView, th.ID)
		total += len(d.Messages)
		if th.Unread != 1 {
			t.Errorf("thread %s unread %d", th.Peer, th.Unread)
		}
	}
	if total != 2 {
		t.Fatalf("messages %d (dedupe between hook and poll)", total)
	}
	if a, _ := e.svc.Account(context.Background(), acc.ID); a.Error != "" || a.CheckedAt != clock.Unix() {
		t.Fatalf("account %+v", a)
	}
}

func TestValidation(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	bad := []NumbersAccountInput{
		{Provider: "nexmo", Name: "x", Account: "a", Secret: "s"},
		{Provider: "zadarma", Name: "", Account: "a", Secret: "s"},
		{Provider: "zadarma", Name: "x", Secret: "s"},
		{Provider: "zadarma", Name: "x", Account: "a"},
	}
	for i, in := range bad {
		if _, err := e.svc.Connect(ctx, in); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d: %v", i, err)
		}
	}
	if err := e.svc.Block(ctx, "\x00", true); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := e.svc.Threads(ctx, ownerView, "", "!!", 0); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if c, _ := e.svc.Calls(ctx, ownerView, 0); len(c) != 0 {
		t.Fatal("calls")
	}
	if got := PublicURL(httptest.NewRequest(http.MethodPost, "http://h.example/x?y=1", nil), ""); got != "http://h.example/x?y=1" {
		t.Fatal(got)
	}
}

func TestSIPAccountsAreLeftToCalls(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	q := e.a.Store.Q
	if err := q.TelAccountInsert(ctx, db.TelAccountInsertParams{ID: "ta_sip", Provider: "sip", Name: "Home SIP", HookID: "hook-sip", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := q.TelLineUpsert(ctx, db.TelLineUpsertParams{ID: "tl_sip", AccountID: "ta_sip", Number: "+15550101", Label: "Home", Accent: "ok", Caps: `["voice"]`, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := q.CallTrunkInsert(ctx, db.CallTrunkInsertParams{AccountID: "ta_sip", LineID: sql.NullString{String: "tl_sip", Valid: true}, Host: "sip.example.com", Username: "alex", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Refresh(ctx, "ta_sip"); err != nil {
		t.Fatal(err)
	}
	o, err := e.svc.Overview(ctx)
	if err != nil || len(o.Accounts) != 1 || o.Accounts[0].Provider != "sip" {
		t.Fatalf("%+v %v", o, err)
	}
	if e.svc.recordCall(ctx, "ta_sip", telephony.Call{From: "+15550142", To: "+15550101", Direction: telephony.In, Status: telephony.CallCompleted, RemoteID: "r1"}) {
		t.Fatal("provider call history duplicated a call the SIP line handles")
	}
	if _, err := e.svc.Send(ctx, ownerView, SmsSendInput{Line: "tl_sip", To: "+15550142", Text: "hi"}); !errors.Is(err, ErrNoSMS) {
		t.Fatalf("send from a voice-only line: %v", err)
	}
}
