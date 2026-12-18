package calls

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/voice"
)

type env struct {
	a       *apitest.Env
	st      *store.Store
	svc     *Service
	phone   *fakePhone
	soft    *fakeSoft
	set     *settingsFake
	sec     *memory.Store
	notices chan Notice
	clock   atomic.Int64
}

var apiMu sync.Mutex

func setup(t *testing.T) *env { return build(t, false) }

func setupHTTP(t *testing.T) *env { return build(t, true) }

func build(t *testing.T, withHTTP bool) *env {
	e := &env{phone: newPhone(), soft: newSoft(), set: &settingsFake{m: map[string]string{}}, sec: memory.New(), notices: make(chan Notice, 8)}
	if withHTTP {
		apiMu.Lock()
		e.a = apitest.New(t)
		apiMu.Unlock()
		e.st = e.a.Store
	} else {
		st, err := store.Open(context.Background(), ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		e.st = st
	}
	e.clock.Store(1_800_000_000)
	e.svc = New(Options{
		Store: e.st, Secrets: e.sec, Phone: e.phone, Softphone: e.soft, Settings: e.set, Dir: t.TempDir(),
		Now:    func() time.Time { return time.Unix(e.clock.Load(), 0) },
		Names:  func(context.Context) map[string]string { return map[string]string{"+15550142": "Mira Okafor"} },
		Notify: func(_ context.Context, n Notice) { e.notices <- n },
	})
	e.svc.ringFor.Store(int64(300 * time.Millisecond))
	if withHTTP {
		apiMu.Lock()
		Register(e.a.API, e.svc)
		apiMu.Unlock()
		e.a.Start()
		e.a.Owner()
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go e.svc.serve(ctx)
	return e
}

func (e *env) trunk(t *testing.T, in SipTrunkInput) SipTrunk {
	t.Helper()
	if in.Name == "" {
		in = SipTrunkInput{Name: "Home SIP", Host: "sip.example.com", Username: "alex", Password: "pw", Number: "+1 555 0101"}
	}
	tr, err := e.svc.CreateTrunk(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (e *env) waitStatus(t *testing.T, status string) db.TelCall {
	t.Helper()
	var c db.TelCall
	waitFor(t, "status "+status, func() bool {
		rows, _ := e.st.Q.CallLogPage(context.Background(), db.CallLogPageParams{Lim: 1})
		if len(rows) == 0 {
			return false
		}
		c = rows[0]
		return c.Status == status
	})
	return c
}

func frame(c voice.Codec, phase int) []byte {
	return audio.Encode(audio.Codec(c), audio.Tone(440, voice.FrameSamples, 0.5, phase*voice.FrameSamples), nil)
}

func TestTrunkLifecycle(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	tr := e.trunk(t, SipTrunkInput{Name: "Home SIP", Host: "sip.example.com", Port: 5060, Username: "alex", Password: "pw", Number: "+1 555 0101"})
	if tr.Line == "" || tr.State != "registered" {
		t.Fatalf("%+v", tr)
	}
	line, err := e.st.Q.TelLineGet(ctx, tr.Line)
	if err != nil || line.Number != "+15550101" || line.Sms != 0 || line.Caps != `["voice"]` {
		t.Fatalf("%+v %v", line, err)
	}
	cfg := e.phone.config()
	if len(cfg.Trunks) != 1 || cfg.Trunks[0].Password != "pw" || cfg.Trunks[0].Secure || cfg.Endpoint.Listen != "" {
		t.Fatalf("%+v", cfg)
	}

	e.set.set(KeyEncryption, "true")
	e.svc.Apply(ctx)
	if c := e.phone.config(); c.Trunks[0].Transport != voice.TLS || !c.Trunks[0].Secure || !c.Endpoint.Secure || c.Trunks[0].Port != 0 {
		t.Fatalf("encryption not applied: %+v", c)
	}
	applied := e.phone.applied
	e.svc.Apply(ctx)
	if e.phone.applied != applied {
		t.Fatal("unchanged config applied again")
	}

	if _, err := e.svc.CreateTrunk(ctx, SipTrunkInput{Name: "Again", Host: "sip.example.org", Username: "bob", Password: "x", Line: tr.Line}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("second trunk on one line: %v", err)
	}
	sms := e.smsLine(t)
	att := e.trunk(t, SipTrunkInput{Name: "Voice for SMS line", Host: "sip.example.org", Username: "bob", Password: "x", Line: sms})
	if att.Line != sms {
		t.Fatalf("attach: %+v", att)
	}
	routes, _ := e.svc.Routes(ctx)
	voiced := 0
	for _, r := range routes {
		if r.Voice {
			voiced++
		}
	}
	if voiced != 2 {
		t.Fatalf("voice lines: %+v", routes)
	}

	if _, err := e.svc.UpdateTrunk(ctx, tr.ID, SipTrunkInput{Name: "Renamed", Host: "sip2.example.com", Username: "alex"}); err != nil {
		t.Fatal(err)
	}
	for _, a := range e.phone.config().Trunks {
		if a.ID == tr.ID && (a.Host != "sip2.example.com" || a.Password != "pw") {
			t.Fatalf("update lost the password or host: %+v", a)
		}
	}

	if err := e.svc.DeleteTrunk(ctx, att.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.Q.TelLineGet(ctx, sms); err != nil {
		t.Fatal("deleting an attached trunk removed the SMS line")
	}
	if err := e.svc.DeleteTrunk(ctx, tr.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.Q.TelLineGet(ctx, tr.Line); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("the trunk's own line survived")
	}
	if len(e.phone.config().Trunks) != 0 {
		t.Fatal("removed trunk still configured")
	}
	if err := e.svc.DeleteTrunk(ctx, tr.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func (e *env) smsLine(t *testing.T) string {
	t.Helper()
	ctx := t.Context()
	if err := e.st.Q.TelAccountInsert(ctx, db.TelAccountInsertParams{ID: "ta_tw", Provider: "twilio", Name: "Twilio", HookID: "hook-tw", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Q.TelLineUpsert(ctx, db.TelLineUpsertParams{ID: "tl_sms", AccountID: "ta_tw", Number: "+15550177", Label: "US", Accent: "primary", Caps: `["sms"]`, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	return "tl_sms"
}

func TestTrunkInputRefused(t *testing.T) {
	t.Parallel()
	e := setup(t)
	cases := map[string]SipTrunkInput{
		"no password":   {Name: "a", Host: "sip.example.com", Username: "u"},
		"no name":       {Host: "sip.example.com", Username: "u", Password: "p"},
		"host inject":   {Name: "a", Host: "sip.example.com;transport=tcp", Username: "u", Password: "p"},
		"user crlf":     {Name: "a", Host: "sip.example.com", Username: "u\r\nVia: x", Password: "p"},
		"bad transport": {Name: "a", Host: "sip.example.com", Username: "u", Password: "p", Transport: "ws"},
		"unknown line":  {Name: "a", Host: "sip.example.com", Username: "u", Password: "p", Line: "tl_none"},
	}
	for name, in := range cases {
		if _, err := e.svc.CreateTrunk(t.Context(), in); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if n, _ := e.st.Q.CallTrunkCount(t.Context()); n != 0 {
		t.Fatalf("%d trunks stored", n)
	}
}

func TestUsersAndRoutes(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	tr := e.trunk(t, SipTrunkInput{})
	u, err := e.svc.CreateUser(ctx, "Desk")
	if err != nil || u.Name != "desk" || len(u.Password) < 20 {
		t.Fatalf("%+v %v", u, err)
	}
	if c := e.phone.config(); c.Endpoint.Listen != ":5060" || len(c.Endpoint.Users) != 1 || c.Endpoint.Users[0].Password != u.Password {
		t.Fatalf("endpoint: %+v", c.Endpoint)
	}
	for _, bad := range []string{"", "a b", "x@y", "a%20b", strings.Repeat("a", 33)} {
		if _, err := e.svc.CreateUser(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("user %q: %v", bad, err)
		}
	}
	if _, err := e.svc.CreateUser(ctx, "desk"); !errors.Is(err, ErrInvalid) {
		t.Error("duplicate user accepted")
	}
	r, err := e.svc.SetRoute(ctx, tr.Line, CallRouteInput{Forwarding: true, ForwardTo: "user:desk", Voicemail: false})
	if err != nil || r.ForwardTo != "user:desk" || !r.Voice || r.Voicemail {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = e.svc.SetRoute(ctx, tr.Line, CallRouteInput{Forwarding: true, ForwardTo: "number:+1 (555) 0199", Voicemail: true}); err != nil || r.ForwardTo != "number:+15550199" {
		t.Fatalf("%+v %v", r, err)
	}
	for _, bad := range []string{"user:ghost", "number:abc", "shell:rm", "device:x", "panel:x"} {
		if _, err := e.svc.SetRoute(ctx, tr.Line, CallRouteInput{ForwardTo: bad}); !errors.Is(err, ErrInvalid) {
			t.Errorf("target %q: %v", bad, err)
		}
	}
	if _, err := e.svc.SetRoute(ctx, "tl_none", CallRouteInput{}); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if err := e.svc.DeleteUser(ctx, "desk"); err != nil {
		t.Fatal(err)
	}
	if c := e.phone.config(); c.Endpoint.Listen != "" {
		t.Fatal("endpoint listens without users")
	}
}

func caller(n string) voice.Party { return voice.Party{Number: n, Name: "Someone"} }

func TestBlockedAndSpamCalls(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	tr := e.trunk(t, SipTrunkInput{})
	if err := e.st.Q.TelBlock(ctx, db.TelBlockParams{Number: "+15550666", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		from   voice.Party
		spam   string
		reason string
		peer   string
	}{
		{"blocked", caller("+1 555 0666"), "false", "blocked", "+15550666"},
		{"anonymous", voice.Party{Anonymous: true, Number: "+15550123"}, "true", "spam", "anonymous"},
		{"verification failed", voice.Party{Number: "+15550124", Verified: voice.Failed}, "true", "spam", "+15550124"},
		{"garbage number", voice.Party{Number: "<script>"}, "true", "spam", "anonymous"},
	}
	for _, c := range cases {
		e.set.set(KeyBlockSpam, c.spam)
		o := newOffer(tr.ID, c.from, "x")
		e.phone.in <- o
		waitFor(t, c.name, func() bool { return o.rejection() != 0 })
		if o.rejection() != voice.RejectDecline {
			t.Errorf("%s: rejection %d", c.name, o.rejection())
		}
		got := e.waitStatus(t, "blocked")
		if got.BlockedReason != c.reason || got.Peer != c.peer || got.Source != "popcan" {
			t.Errorf("%s: %+v", c.name, got)
		}
		e.clock.Add(1)
	}
	e.set.set(KeyBlockSpam, "false")
	o := newOffer(tr.ID, voice.Party{Anonymous: true}, "x")
	e.phone.in <- o
	<-o.rang
	o.cancel()
	e.waitStatus(t, "missed")
	page, err := e.svc.List(ctx, ListInput{Filter: "blocked"})
	if err != nil || len(page.Items) != 4 {
		t.Fatalf("blocked filter: %d %v", len(page.Items), err)
	}
}

func TestUnknownTrunkRejected(t *testing.T) {
	t.Parallel()
	e := setup(t)
	o := newOffer("ta_forged", caller("+15550142"), "x")
	e.phone.in <- o
	waitFor(t, "reject", func() bool { return o.rejection() != 0 })
	if n, _ := e.svc.List(t.Context(), ListInput{}); len(n.Items) != 0 {
		t.Fatal("forged trunk call logged")
	}
}

func TestPausedLineMissed(t *testing.T) {
	t.Parallel()
	e := setup(t)
	tr := e.trunk(t, SipTrunkInput{})
	if _, err := e.st.Q.TelLineUpdate(t.Context(), db.TelLineUpdateParams{Label: "x", Accent: "ok", Enabled: 0, ID: tr.Line}); err != nil {
		t.Fatal(err)
	}
	o := newOffer(tr.ID, caller("+15550142"), "x")
	e.phone.in <- o
	waitFor(t, "reject", func() bool { return o.rejection() != 0 })
	if o.rejection() != voice.RejectUnavailable {
		t.Fatal(o.rejection())
	}
}

func TestVoicemail(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	tr := e.trunk(t, SipTrunkInput{})
	o := newOffer(tr.ID, caller("+15550142"), "x")
	e.phone.in <- o
	far := <-o.answered
	for range len(greeting(audio.PCMA)) + 1 {
		if _, err := far.ReadFrame(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 75 {
		if err := far.WriteFrame(frame(voice.PCMA, i)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	_ = far.Hangup(t.Context())
	c := e.waitStatus(t, "voicemail")
	waitFor(t, "media", func() bool {
		r, _ := e.svc.st.Q.CallLogGet(context.Background(), c.ID)
		c = r
		return r.Media == "voicemail"
	})
	if c.MediaSeconds < 1 || c.Peaks == "" {
		t.Fatalf("%+v", c)
	}
	n := <-e.notices
	if n.Kind != "voicemail" || n.Call != c.ID {
		t.Fatalf("%+v", n)
	}
	f, size, err := e.svc.Audio(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	pcm, err := audio.ReadWAV(f, 1<<20)
	_ = f.Close()
	if err != nil || len(pcm) < voice.SampleRate || size != int64(44+len(pcm)*2) {
		t.Fatalf("%d %d %v", len(pcm), size, err)
	}
	status, body := e.a.Do(http.MethodGet, "/api/v1/calls?filter=voicemail", "")
	if status != 200 || !strings.Contains(body, `"kind":"voicemail"`) || !strings.Contains(body, "Mira Okafor") {
		t.Fatalf("%d %s", status, body)
	}
	if status, _ := e.a.Do(http.MethodPost, "/api/v1/calls/"+c.ID+"/heard", ""); status != 204 {
		t.Fatal(status)
	}
	if status, _ := e.a.Do(http.MethodGet, "/api/v1/calls/"+c.ID+"/audio", ""); status != 200 {
		t.Fatal(status)
	}
}

func TestVoicemailOffMissed(t *testing.T) {
	t.Parallel()
	e := setup(t)
	tr := e.trunk(t, SipTrunkInput{})
	e.set.set(KeyVoicemail, "false")
	o := newOffer(tr.ID, caller("+15550142"), "x")
	e.phone.in <- o
	waitFor(t, "reject", func() bool { return o.rejection() != 0 })
	if o.rejection() != voice.RejectUnavailable {
		t.Fatal(o.rejection())
	}
	e.waitStatus(t, "missed")
	if n := <-e.notices; n.Kind != "missed" {
		t.Fatal(n)
	}
}

func TestShortVoicemailIsMissed(t *testing.T) {
	t.Parallel()
	e := setup(t)
	tr := e.trunk(t, SipTrunkInput{})
	o := newOffer(tr.ID, caller("+15550142"), "x")
	e.phone.in <- o
	far := <-o.answered
	_ = far.Hangup(t.Context())
	c := e.waitStatus(t, "missed")
	if c.Media != "" {
		t.Fatal("empty voicemail kept")
	}
	entries, _ := os.ReadDir(e.svc.dir)
	if len(entries) != 0 {
		t.Fatalf("leftover files: %d", len(entries))
	}
}

func dialWS(t *testing.T, e *env) *websocket.Conn {
	t.Helper()
	url := "ws" + strings.TrimPrefix(e.a.Server.URL, "http") + "/api/v1/calls/live"
	c, _, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + e.a.Token}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func readUntil(t *testing.T, c *websocket.Conn, f func(PanelOut) bool) PanelOut {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var m PanelOut
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if f(m) {
			return m
		}
	}
}

func send(t *testing.T, c *websocket.Conn, m PanelIn) {
	t.Helper()
	b, _ := json.Marshal(m)
	if err := c.Write(t.Context(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
}

func ringing(m PanelOut) bool {
	return m.Type == "state" && len(m.Calls) == 1 && m.Calls[0].Status == "ringing"
}

func TestPanelAnswersAndRecords(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	e.svc.ringFor.Store(int64(5 * time.Second))
	e.set.set(KeyRecord, "true")
	tr := e.trunk(t, SipTrunkInput{})
	ws := dialWS(t, e)
	other := dialWS(t, e)
	readUntil(t, ws, func(m PanelOut) bool { return m.Type == "state" })
	o := newOffer(tr.ID, caller("+15550142"), "x")
	e.phone.in <- o
	st := readUntil(t, ws, ringing)
	call := st.Calls[0]
	if call.Name != "Mira Okafor" || call.Peer != "+15550142" || call.Mine {
		t.Fatalf("%+v", call)
	}
	send(t, ws, PanelIn{Type: "answer", Call: call.ID, SDP: "offer-1"})
	ans := readUntil(t, ws, func(m PanelOut) bool { return m.Type == "answer" })
	if ans.SDP != "answer-for-offer-1" || ans.Call != call.ID {
		t.Fatalf("%+v", ans)
	}
	readUntil(t, ws, func(m PanelOut) bool {
		return m.Type == "state" && len(m.Calls) == 1 && m.Calls[0].Mine && m.Calls[0].Status == "active"
	})

	send(t, other, PanelIn{Type: "answer", Call: call.ID, SDP: "offer-2"})
	if m := readUntil(t, other, func(m PanelOut) bool { return m.Type == "error" }); m.Code != "gone" && m.Code != "taken" {
		t.Fatalf("second panel took the call: %+v", m)
	}
	send(t, other, PanelIn{Type: "hangup", Call: call.ID})
	if m := readUntil(t, other, func(m PanelOut) bool { return m.Type == "error" }); m.Code != "taken" {
		t.Fatalf("another panel hung up an active call: %+v", m)
	}

	browser := <-e.soft.legs
	far := <-o.answered
	for i := range 60 {
		_ = far.WriteFrame(frame(voice.PCMA, i))
		_ = browser.WriteFrame(frame(voice.PCMU, i))
	}
	f, err := browser.ReadFrame(t.Context())
	if err != nil || len(f) != voice.FrameSamples {
		t.Fatal(err)
	}
	want := audio.Convert(audio.PCMA, audio.PCMU, frame(voice.PCMA, 0))
	if string(f) != string(want) {
		t.Fatal("far audio not converted from PCMA to PCMU")
	}
	if _, err := far.ReadFrame(t.Context()); err != nil {
		t.Fatal(err)
	}
	send(t, ws, PanelIn{Type: "dtmf", Call: call.ID, Digit: "5"})
	select {
	case d := <-far.dtmf:
		if d != '5' {
			t.Fatal(d)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("dtmf not forwarded")
	}
	send(t, ws, PanelIn{Type: "dtmf", Call: call.ID, Digit: "x"})
	if m := readUntil(t, ws, func(m PanelOut) bool { return m.Type == "error" }); m.Code != "invalid" {
		t.Fatal(m)
	}
	time.Sleep(50 * time.Millisecond)
	e.clock.Add(42)
	_ = far.Hangup(t.Context())
	c := e.waitStatus(t, "completed")
	if c.Duration != 42 || c.HandledBy != "panel" {
		t.Fatalf("%+v", c)
	}
	waitFor(t, "recording", func() bool {
		r, _ := e.svc.st.Q.CallLogGet(context.Background(), c.ID)
		return r.Media == "recording"
	})
	readUntil(t, ws, func(m PanelOut) bool { return m.Type == "state" && len(m.Calls) == 0 })
}

func TestPanelDialsOut(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	tr := e.trunk(t, SipTrunkInput{})
	farCh := make(chan *pipeLeg, 1)
	e.phone.onDial = func(ctx context.Context, r voice.DialRequest) (voice.Leg, error) {
		if r.To == "+15550100" {
			return nil, voice.ErrBusy
		}
		ours, theirs := pair(voice.PCMU, voice.PCMU)
		farCh <- theirs
		return ours, nil
	}
	ws := dialWS(t, e)
	send(t, ws, PanelIn{Type: "dial", Line: tr.Line, To: "+1 555 0142", SDP: "offer"})
	ans := readUntil(t, ws, func(m PanelOut) bool { return m.Type == "answer" })
	if ans.Call == "" {
		t.Fatal(ans)
	}
	readUntil(t, ws, func(m PanelOut) bool {
		return m.Type == "state" && len(m.Calls) == 1 && m.Calls[0].Status == "active" && m.Calls[0].Direction == "out"
	})
	d := e.phone.dialed()
	if d[0].Account != tr.ID || d[0].To != "+15550142" || d[0].From != "+15550101" {
		t.Fatalf("%+v", d)
	}
	far := <-farCh
	send(t, ws, PanelIn{Type: "hold", Call: ans.Call, Held: true})
	readUntil(t, ws, func(m PanelOut) bool { return m.Type == "state" && len(m.Calls) == 1 && m.Calls[0].Status == "held" })
	send(t, ws, PanelIn{Type: "hangup", Call: ans.Call})
	select {
	case <-far.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("far leg not hung up")
	}
	e.waitStatus(t, "completed")
	e.clock.Add(1)

	send(t, ws, PanelIn{Type: "dial", Line: tr.Line, To: "+15550100", SDP: "offer"})
	e.waitStatus(t, "busy")

	for _, m := range []PanelIn{
		{Type: "dial", Line: tr.Line, To: "Bank & Co", SDP: "o"},
		{Type: "dial", Line: tr.Line, To: "+15550142"},
		{Type: "dial", Line: "tl_none", To: "+15550142", SDP: "o"},
		{Type: "nonsense"},
	} {
		send(t, ws, m)
		if r := readUntil(t, ws, func(m PanelOut) bool { return m.Type == "error" }); r.Code == "" {
			t.Fatal(r)
		}
	}
	if err := ws.Write(t.Context(), websocket.MessageText, []byte("{not json")); err != nil {
		t.Fatal(err)
	}
	if r := readUntil(t, ws, func(m PanelOut) bool { return m.Type == "error" }); r.Code != "invalid" {
		t.Fatal(r)
	}
}

func TestDialFromSMSOnlyLineRefused(t *testing.T) {
	t.Parallel()
	e := setup(t)
	sms := e.smsLine(t)
	p, err := e.svc.Attach()
	if err != nil {
		t.Fatal(err)
	}
	defer e.svc.Detach(p)
	if _, err := e.svc.Dial(t.Context(), p, sms, "+15550142", "o"); !errors.Is(err, ErrNoVoice) {
		t.Fatal(err)
	}
}

func TestForwardToNumber(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.svc.ringFor.Store(int64(5 * time.Second))
	tr := e.trunk(t, SipTrunkInput{})
	if _, err := e.svc.SetRoute(t.Context(), tr.Line, CallRouteInput{Forwarding: true, ForwardTo: "number:+15550199"}); err != nil {
		t.Fatal(err)
	}
	fwd := make(chan *pipeLeg, 1)
	e.phone.onDial = func(ctx context.Context, r voice.DialRequest) (voice.Leg, error) {
		ours, theirs := pair(voice.PCMU, voice.PCMU)
		fwd <- theirs
		return ours, nil
	}
	p, _ := e.svc.Attach()
	defer e.svc.Detach(p)
	o := newOffer(tr.ID, caller("+15550142"), "x")
	e.phone.in <- o
	far := <-o.answered
	fl := <-fwd
	d := e.phone.dialed()
	if len(d) != 1 || d[0].Account != tr.ID || d[0].To != "+15550199" || d[0].From != "+15550101" {
		t.Fatalf("%+v", d)
	}
	waitFor(t, "active", func() bool { l := e.svc.Live(nil); return len(l) == 1 && l[0].Status == "active" })
	if err := e.svc.Claim(t.Context(), p, e.svc.Live(nil)[0].ID, "o"); !errors.Is(err, ErrBusy) {
		t.Fatalf("panel claimed a forwarded call: %v", err)
	}
	_ = fl.Hangup(t.Context())
	<-far.Done()
	c := e.waitStatus(t, "completed")
	if c.HandledBy != "number" {
		t.Fatal(c.HandledBy)
	}
}

func TestRingsEndpointUsers(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.svc.ringFor.Store(int64(5 * time.Second))
	tr := e.trunk(t, SipTrunkInput{})
	if _, err := e.svc.CreateUser(t.Context(), "desk"); err != nil {
		t.Fatal(err)
	}
	e.phone.mu.Lock()
	e.phone.contacts = []voice.Contact{{User: "desk", Transport: voice.UDP}}
	e.phone.mu.Unlock()
	desk := make(chan *pipeLeg, 1)
	e.phone.onDial = func(ctx context.Context, r voice.DialRequest) (voice.Leg, error) {
		if r.Account != voice.EndpointAccount || r.To != "desk" {
			return nil, voice.ErrUnknown
		}
		ours, theirs := pair(voice.PCMU, voice.PCMU)
		desk <- theirs
		return ours, nil
	}
	o := newOffer(tr.ID, caller("+15550142"), "x")
	e.phone.in <- o
	<-o.answered
	dl := <-desk
	_ = dl.Hangup(t.Context())
	c := e.waitStatus(t, "completed")
	if c.HandledBy != "user" {
		t.Fatal(c.HandledBy)
	}
}

func TestDeskPhoneCallsOut(t *testing.T) {
	t.Parallel()
	e := setup(t)
	tr := e.trunk(t, SipTrunkInput{})
	far := make(chan *pipeLeg, 1)
	e.phone.onDial = func(ctx context.Context, r voice.DialRequest) (voice.Leg, error) {
		ours, theirs := pair(voice.PCMU, voice.PCMU)
		far <- theirs
		return ours, nil
	}
	o := newOffer(voice.EndpointAccount, caller("desk"), "+1 555 0142")
	e.phone.in <- o
	<-o.answered
	fl := <-far
	d := e.phone.dialed()
	if d[0].Account != tr.ID || d[0].To != "+15550142" {
		t.Fatalf("%+v", d)
	}
	_ = fl.Hangup(t.Context())
	c := e.waitStatus(t, "completed")
	if c.Direction != "out" || c.HandledBy != "user" {
		t.Fatalf("%+v", c)
	}
}

func TestCallerHangsUpWhileRinging(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.svc.ringFor.Store(int64(5 * time.Second))
	tr := e.trunk(t, SipTrunkInput{})
	o := newOffer(tr.ID, caller("+15550142"), "x")
	e.phone.in <- o
	<-o.rang
	o.cancel()
	e.waitStatus(t, "missed")
	if l := e.svc.Live(nil); len(l) != 0 {
		t.Fatal(l)
	}
}

func TestPrune(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	tr := e.trunk(t, SipTrunkInput{})
	for i, at := range []int64{e.clock.Load() - 100*86400, e.clock.Load() - 10} {
		id := "tc_" + string(rune('a'+i))
		e.svc.logCall(ctx, id, tr.Line, "+15550142", "in", "voicemail", "voicemail", "")
		if _, err := e.st.Q.CallLogSetMedia(ctx, db.CallLogSetMediaParams{Media: "voicemail", MediaSeconds: 1, MediaBytes: 100, Peaks: "[]", ID: id}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.st.DB.ExecContext(ctx, "UPDATE tel_calls SET at = ? WHERE id = ?", at, id); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(e.svc.mediaPath(id), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.svc.Prune(ctx)
	old, _ := e.st.Q.CallLogGet(ctx, "tc_a")
	fresh, _ := e.st.Q.CallLogGet(ctx, "tc_b")
	if old.Media != "" || fresh.Media != "voicemail" {
		t.Fatalf("%+v %+v", old, fresh)
	}
	if _, err := os.Stat(e.svc.mediaPath("tc_a")); !os.IsNotExist(err) {
		t.Fatal("old file kept")
	}
}

func TestAudioPathAttacks(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	for _, id := range []string{"tc_../../etc/passwd", "../x", "tc_a/b", "tc_" + strings.Repeat("a", 80), "x"} {
		if _, _, err := e.svc.Audio(t.Context(), id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	if status, _ := e.a.Do(http.MethodGet, "/api/v1/calls/tc_..%2F..%2Fx/audio", ""); status != 404 {
		t.Fatal(status)
	}
}

func TestPanelMessageCaps(t *testing.T) {
	t.Parallel()
	e := setup(t)
	p, _ := e.svc.Attach()
	defer e.svc.Detach(p)
	<-p.Out()
	for _, raw := range [][]byte{
		[]byte(strings.Repeat("x", MaxPanelMessage+1)),
		{0xff, 0xfe},
		[]byte(`{"type":"hangup","call":"` + strings.Repeat("a", 100) + `"}`),
		[]byte(`{"type":"dtmf","call":"tc_x","digit":"55"}`),
	} {
		e.svc.Handle(t.Context(), p, raw)
		var m PanelOut
		if err := json.Unmarshal(<-p.Out(), &m); err != nil || m.Type != "error" || m.Code != "invalid" {
			t.Fatalf("%+v %v", m, err)
		}
	}
	var ps []*Panel
	for range maxPanels - 1 {
		q, err := e.svc.Attach()
		if err != nil {
			t.Fatal(err)
		}
		ps = append(ps, q)
	}
	if _, err := e.svc.Attach(); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	for _, q := range ps {
		e.svc.Detach(q)
	}
}

func TestOwnerOnly(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	_, tok, err := e.a.Auth.CreateAPIToken(t.Context(), "agent", []string{"numbers.read", "numbers.write"})
	if err != nil {
		t.Fatal(err)
	}
	e.a.Token = tok
	for _, path := range []string{"/api/v1/calls", "/api/v1/calls/overview"} {
		if status, _ := e.a.Do(http.MethodGet, path, ""); status != 403 {
			t.Errorf("%s: %d", path, status)
		}
	}
}
