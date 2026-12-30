package speech_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"

	wire "github.com/popcan-app/contracts/speech"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/speech"
	"github.com/popcan-app/popcan/internal/speech/hear"
	"github.com/popcan-app/popcan/internal/speech/local"
)

type uses struct {
	call, phone atomic.Bool
	// session is the one with a call.
	session string
}

type says string

func (s says) Transcribe(context.Context, []int16) (string, error) { return string(s), nil }

func (u *uses) MayCall(context.Context) bool  { return u.call.Load() }
func (u *uses) MayPhone(context.Context) bool { return u.phone.Load() }

func (u *uses) CallEars(_ context.Context, session string) (hear.Transcriber, error) {
	if !u.call.Load() || session != u.session {
		return nil, hear.ErrConsent
	}
	return says("the other side"), nil
}

type shelf struct {
	dir string
	o   local.Offered
}

const (
	workerSum = "1111111111111111111111111111111111111111111111111111111111111111"
	plainSum  = "2222222222222222222222222222222222222222222222222222222222222222"
	modelSum  = "3333333333333333333333333333333333333333333333333333333333333333"
	clipSum   = "4444444444444444444444444444444444444444444444444444444444444444"
)

func newShelf(t *testing.T) *shelf {
	t.Helper()
	s := &shelf{dir: t.TempDir()}
	for sum, b := range map[string]string{workerSum: "worker", plainSum: "program", modelSum: "0123456789", clipSum: "clip"} {
		if err := os.WriteFile(filepath.Join(s.dir, sum), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s.o = local.Offered{
		Worker:   &local.Asset{File: "hear.js", Bytes: 6, SHA256: workerSum},
		Programs: []local.Build{{Asset: local.Asset{File: "hear-simd.wasm", Bytes: 7, SHA256: plainSum}, Needs: []string{}, Probe: "AGFzbQ=="}},
		Models: []local.DeviceModel{{
			Name: "en-ru-uk", Kind: "recognizer", Languages: []local.DeviceLanguage{{Code: "en", Codes: []string{"en"}}},
			Files: []local.Asset{{File: "en-ru-uk.tzf", Bytes: 10, SHA256: modelSum}},
			Clip:  &local.Clip{Asset: local.Asset{File: "clip.s16", Bytes: 4, SHA256: clipSum}, Language: "en", Text: "Good morning."},
		}},
	}
	return s
}

func (s *shelf) Offered() local.Offered { return s.o }

func (s *shelf) OpenOffered(sum string) (*os.File, string, error) {
	kind := map[string]string{workerSum: local.TypeWorker, plainSum: "application/wasm", modelSum: "application/octet-stream", clipSum: "application/octet-stream"}[sum]
	if kind == "" {
		return nil, "", local.ErrNotFound
	}
	f, err := os.Open(filepath.Join(s.dir, sum))
	return f, kind, err
}

func placed(t *testing.T) (*bench, *atomic.Int32) {
	t.Helper()
	b := newBench(t)
	b.own.off = false
	used := &atomic.Int32{}
	speech.Register(b.env.API, b.voice)
	speech.RegisterPlace(b.env.API, b.voice, newShelf(t), func() { used.Add(1) })
	b.env.API.SetMembers(guests{})
	b.env.Start()
	b.env.Owner()
	b.uses.session = b.env.Token
	return b, used
}

type guests struct{}

func (guests) Member(context.Context, string) (auth.Principal, error) {
	return auth.Principal{Kind: auth.KindMember, Person: "anna"}, nil
}

func (b *bench) ask(t *testing.T, method, path, host string, head http.Header) *http.Response {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), method, b.env.Server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		r.Host = host
	}
	r.Header = head
	res, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func (b *bench) mine() http.Header { return http.Header{"Authorization": {"Bearer " + b.env.Token}} }

func (b *bench) place(t *testing.T, host string) speech.Place {
	t.Helper()
	res := b.ask(t, http.MethodGet, wire.PathOffer, host, b.mine())
	raw, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatal(res.StatusCode, string(raw), err)
	}
	if _, err := wire.DecodeOffer(raw); err != nil {
		t.Fatalf("not the contract's: %v\n%s", err, raw)
	}
	var p speech.Place
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWhatTheServerLeavesToADevice(t *testing.T) {
	b, _ := placed(t)
	const far = "popcan.example.com"
	device := func(p speech.Place) [3]speech.Permit { return [3]speech.Permit{p.Uses.Chat, p.Uses.Call, p.Uses.Phone} }
	may, consent, key, here := speech.Permit{Device: true}, speech.Permit{Reason: "consent"}, speech.Permit{Reason: "key"}, speech.Permit{Reason: "here"}
	if p := b.place(t, far); p.Here || p.Live || device(p) != [3]speech.Permit{may, consent, consent} || p.Worker == nil || len(p.Models) != 1 {
		t.Fatalf("%+v", p)
	}
	b.uses.call.Store(true)
	b.uses.phone.Store(true)
	b.spare.Store(true)
	if p := b.place(t, far); !p.Live || device(p) != [3]speech.Permit{may, may, may} {
		t.Fatalf("%+v", p)
	}
	b.spare.Store(false)
	for host, want := range map[string]bool{
		"localhost": true, "LOCALHOST:8080": true, "popcan.localhost": true, "127.0.0.1:8080": true, "127.9.9.9": true, "[::1]:8080": true, "[::1]": true, "localhost.": true,
		far: false, "localhost.example.com": false, "notlocalhost": false, "127.0.0.1.example.com": false, "192.168.1.5:8080": false, "[fe80::1]:80": false, "0.0.0.0": false,
	} {
		p := b.place(t, host)
		if p.Here != want || p.Live != want || (p.Uses.Chat == here) != want {
			t.Errorf("%s: %+v", host, p)
		}
	}
	c, err := b.agent.Connect(t.Context(), agent.NewConnection{Name: "Cloud", Provider: agent.ProviderOpenAI, Model: "whisper-1", APIKey: "sk-test-not-real", Aside: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.router.Assign(t.Context(), ai.STT, c.ID, ""); err != nil {
		t.Fatal(err)
	}
	b.uses.call.Store(false)
	for _, host := range []string{far, "localhost"} {
		if p := b.place(t, host); p.Live || device(p) != [3]speech.Permit{key, consent, key} {
			t.Errorf("%s: %+v", host, p)
		}
	}
}

func TestOnlyTheOwnersSessionGetsPlacesAndFiles(t *testing.T) {
	b, used := placed(t)
	_, tok, err := b.env.Auth.CreateAPIToken(t.Context(), "all", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	for who, c := range map[string]struct {
		head http.Header
		code int
	}{
		"nobody":              {http.Header{}, http.StatusUnauthorized},
		"another session":     {http.Header{"Authorization": {"Bearer pcs_madeup"}}, http.StatusUnauthorized},
		"a token":             {http.Header{"Authorization": {"Bearer " + tok}}, http.StatusForbidden},
		"a member":            {http.Header{"Cookie": {api.MemberCookie + "=" + auth.MemberPrefix + "anna"}}, http.StatusUnauthorized},
		"a member as session": {http.Header{"Cookie": {api.SessionCookie + "=" + auth.MemberPrefix + "anna"}}, http.StatusUnauthorized},
	} {
		for _, r := range [][2]string{{http.MethodGet, wire.PathOffer}, {http.MethodPost, wire.PathOffer + "/used"}, {http.MethodGet, wire.FilePath(modelSum)}, {http.MethodHead, wire.FilePath(modelSum)}} {
			for _, host := range []string{"", "localhost"} {
				if got := b.ask(t, r[0], r[1], host, c.head).StatusCode; got != c.code {
					t.Errorf("%s: %v at %q: %d, not %d", who, r, host, got, c.code)
				}
			}
		}
	}
	if used.Load() != 0 {
		t.Fatal("somebody else said that a device was used")
	}
	if res := b.ask(t, http.MethodPost, wire.PathOffer+"/used", "", b.mine()); res.StatusCode != http.StatusNoContent || used.Load() != 1 {
		t.Fatal(res.StatusCode, used.Load())
	}
}

func TestASharedPageReadsNothing(t *testing.T) {
	b, used := placed(t)
	page := http.Header{"Cookie": {api.SessionCookie + "=" + b.env.Token}, "Origin": {"https://pages.example.com"}, "Sec-Fetch-Site": {"same-site"}}
	for _, r := range [][2]string{{http.MethodPost, wire.PathOffer + "/used"}, {http.MethodGet, wire.FilePath(modelSum)}, {http.MethodGet, wire.PathListen}} {
		if res := b.ask(t, r[0], r[1], "", page); res.StatusCode != http.StatusForbidden {
			t.Errorf("%v: %d", r, res.StatusCode)
		}
	}
	for name := range b.ask(t, http.MethodGet, wire.PathOffer, "", page).Header {
		if strings.HasPrefix(name, "Access-Control-") {
			t.Error("a page of another origin may read the answer:", name)
		}
	}
	if used.Load() != 0 {
		t.Fatal("a page said that a device was used")
	}
}

func TestFilesAreThoseOfTheListWithRanges(t *testing.T) {
	b, _ := placed(t)
	body := func(res *http.Response) string {
		raw, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	res := b.ask(t, http.MethodGet, wire.FilePath(modelSum), "", b.mine())
	if h := res.Header; res.StatusCode != http.StatusOK || body(res) != "0123456789" || h.Get("Cache-Control") != "private, max-age=31536000, immutable" || h.Get("ETag") != `"`+modelSum+`"` ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" || h.Get("Accept-Ranges") != "bytes" || h.Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Fatal(res.StatusCode, h)
	}
	part := b.mine()
	part.Set("Range", "bytes=4-")
	part.Set("If-Range", `"`+modelSum+`"`)
	if res := b.ask(t, http.MethodGet, wire.FilePath(modelSum), "", part); res.StatusCode != http.StatusPartialContent || body(res) != "456789" || res.Header.Get("Content-Range") != "bytes 4-9/10" {
		t.Fatal(res.StatusCode, res.Header)
	}
	part.Set("Range", "bytes=50-")
	if res := b.ask(t, http.MethodGet, wire.FilePath(modelSum), "", part); res.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Fatal(res.StatusCode)
	}
	if h := b.ask(t, http.MethodGet, wire.FilePath(workerSum), "", b.mine()).Header; h.Get("Content-Type") != local.TypeWorker || h.Get("Content-Security-Policy") != "default-src 'none'; script-src 'wasm-unsafe-eval'" {
		t.Fatal(h)
	}
	if h := b.ask(t, http.MethodGet, wire.FilePath(plainSum), "", b.mine()).Header; h.Get("Content-Type") != "application/wasm" {
		t.Fatal(h)
	}
	for _, p := range []string{strings.Repeat("a", 64), "hear.js", "..%2f" + modelSum, "%2e%2e%2f%2e%2e%2fetc%2fpasswd", modelSum + "%00", modelSum + "/x", strings.ToUpper("a" + modelSum[1:])} {
		if res := b.ask(t, http.MethodGet, wire.PathFiles+p, "", b.mine()); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
}

func (b *bench) listens(t *testing.T, host string) *websocket.Conn {
	t.Helper()
	ws, res, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(b.env.Server.URL, "http")+wire.PathListen, &websocket.DialOptions{HTTPHeader: b.mine(), Host: host})
	if res != nil && res.Body != nil {
		_ = res.Body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return ws
}

func phraseFor(t *testing.T, ws *websocket.Conn, phrase int64, use wire.Use) (last wire.Message, words bool) {
	t.Helper()
	send := func(m wire.Message) {
		raw, err := wire.Encode(m)
		if err == nil {
			err = ws.Write(t.Context(), websocket.MessageText, raw)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	send(wire.Start{Phrase: phrase, Use: use})
	pcm := voice(600)
	buf := make([]byte, 2*len(pcm))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(buf[2*i:], uint16(v))
	}
	if err := ws.Write(t.Context(), websocket.MessageBinary, buf); err != nil {
		t.Fatal(err)
	}
	send(wire.End{})
	for {
		_, raw, err := ws.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		m, err := wire.DecodeServer(raw)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		switch m := m.(type) {
		case wire.Partial:
			words = m.Phrase == phrase
		case wire.Transcript, wire.Nothing, wire.Error:
			return m, words
		}
	}
}

func TestEachUseHasItsOwnConsent(t *testing.T) {
	b, _ := placed(t)
	ws := b.listens(t, "popcan.example.com")
	heard := func(phrase int64, use wire.Use, want wire.Message) {
		t.Helper()
		if got, words := phraseFor(t, ws, phrase, use); got != want || words {
			t.Fatalf("%s: %+v %v, not %+v", use, got, words, want)
		}
	}
	heard(1, wire.ForChat, wire.Transcript{Phrase: 1, Text: "tap send"})
	heard(2, wire.ForCall, wire.Error{Phrase: 2, Code: wire.CodeConsent})
	heard(3, wire.ForPhone, wire.Error{Phrase: 3, Code: wire.CodeConsent})
	before := b.voice.CaptionSeconds()
	b.uses.call.Store(true)
	b.uses.phone.Store(true)
	heard(4, wire.ForCall, wire.Transcript{Phrase: 4, Text: "the other side"})
	for n := range int64(2) {
		heard(5+n, wire.ForPhone, wire.Transcript{Phrase: 5 + n, Text: "tap send"})
	}
	if b.voice.CaptionSeconds() <= before {
		t.Fatal("the phone's sound was not counted")
	}
	b.uses.session = "another"
	heard(7, wire.ForCall, wire.Error{Phrase: 7, Code: wire.CodeConsent})
	if n := b.own.early.Load(); n != 0 {
		t.Fatal("live words on a server without processors to spare", n)
	}
}

func TestLiveWordsComeForTheChatWhereTheServerCanAffordThem(t *testing.T) {
	b, _ := placed(t)
	b.own.words = true
	b.uses.phone.Store(true)
	for host, spare := range map[string]bool{"localhost": false, "popcan.example.com": true} {
		b.spare.Store(spare)
		ws := b.listens(t, host)
		if got, words := phraseFor(t, ws, 1, wire.ForChat); !words || got != (wire.Transcript{Phrase: 1, Text: "tap live"}) {
			t.Fatalf("%s: %+v %v", host, got, words)
		}
		if got, words := phraseFor(t, ws, 2, wire.ForPhone); words || got != (wire.Transcript{Phrase: 2, Text: "tap send"}) {
			t.Fatalf("%s: %+v %v", host, got, words)
		}
	}
}
