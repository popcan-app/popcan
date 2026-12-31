package fritzboxtest

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/icholy/digest"

	"github.com/popcan-app/popcan/internal/telephony"
)

const (
	Host     = "192.168.178.1"
	User     = "popcan"
	Password = "example-password"
	// Number is that of the SIM card, Landline another one, which the box names without its country.
	Number   = "+37060000000"
	Landline = "037000000"

	noSession = "0000000000000000"
	realm     = "HTTPS Access"
	nonce     = "0123456789ABCDEF"
	people    = "<!DOCTYPE html><html><body>FRITZ!Box</body></html>"
	// Runs is how long a confirmation waits before it runs out.
	Runs = 2 * time.Minute
)

type SMS struct {
	UID            int
	From, To, Text string
	Date           string
	Status         string
}

type Phone struct {
	Index                          int
	User, Password, Name, Outgoing string
	Incoming                       string
	// Domestic is the rule that lets a telephone call only numbers of the country of the box.
	Domestic bool
}

// Person is a user of the box. Secret is that of an authenticator app, Ready that its first code was taken.
type Person struct {
	UID, Name, Password string
	Admin, Phone        int
	Enabled, Ready      bool
	Secret              []byte
}

type Faults struct {
	// Hidden leaves the users out of the sign-in.
	Hidden bool
	// NoUsers is a box without the newer pages, UsersRefused one that makes no user, UsersFull one with twenty.
	NoUsers, UsersRefused, UsersFull bool
	// NoCodes takes no code of a new authenticator app, CodesBySelf sets one up only for whoever is signed in.
	NoCodes, CodesBySelf bool
	// Begins starts the confirmation of a session with the call it refuses for the lack of one.
	Begins bool
	// WrongClock is a box that does not know the time.
	WrongClock bool
	// Made is called once a user was made, before the box answers.
	Made func()
	// Apart is a telephony that wants a confirmation of its own, Stays a user that cannot remove itself.
	Apart, Stays                                                bool
	NoGSM, NoTFA, NoCountry, Redirect, Garbage, Huge, NoMethods bool
	// CutSend closes the connection after the SMS was taken.
	CutSend bool
	// CutNational closes the connection after the rule for domestic calls asked for a confirmation, CutList at each list
	// once an SMS was taken, CutSecond after the second step.
	CutNational, CutList, CutSecond bool
	// Lists is the state in which the list shows what was sent; empty leaves it out.
	Lists string
	// Stuck keeps an SMS pending also after the second step.
	Stuck bool
	// SecondAsks keeps an SMS without a confirmation and asks for one in the second step, as FRITZ!OS 8.51 does. KeepsAll
	// removes no SMS.
	SecondAsks, KeepsAll bool
	// CutAsk closes the connection when the second step asks, PageFirst answers the first step with the page for people.
	CutAsk, PageFirst bool
	// PageSend answers with the page for people after the SMS was taken.
	PageSend bool
	// LockAfterSend blocks the sign-in and ends the sessions once the SMS was taken.
	LockAfterSend bool
	// SendState is what sending answers instead of ok, SecondState the same for the second step.
	SendState, SecondState string
	// NoTLS closes the port of the pages with TLS, OtherTLS gives it another certificate.
	NoTLS, OtherTLS bool
}

type confirmation struct {
	owner, code, state string
	began              time.Time
	// sid is the session of the pages that began it.
	sid string
}

type Box struct {
	TOTP []byte

	pages, sealed, soap *httptest.Server
	t                   testing.TB

	mu     sync.Mutex
	now    time.Time
	sids   map[string]string
	people []Person
	// open are the sessions a confirmation of the pages holds for, with its time.
	open      map[string]time.Time
	used      map[string]bool
	startErr  string
	presses   int
	n         int
	challenge string
	wrong     int
	blocked   time.Time
	signIns   int
	faults    Faults
	sms       []SMS
	sent      []SMS
	handed    []string
	kept      int
	phones    []Phone
	confirm   *confirmation
	started   int
	failed    []time.Time
	plain     int
}

func New(t testing.TB) *Box {
	b := &Box{t: t, now: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC), sids: map[string]string{}, open: map[string]time.Time{}, used: map[string]bool{}, TOTP: []byte("0123456789abcdefghij")}
	b.people = []Person{{UID: "boxuser10", Name: User, Password: Password, Admin: 3, Phone: 3, Enabled: true, Ready: true, Secret: b.TOTP}}
	quiet := log.New(io.Discard, "", 0)
	b.pages = httptest.NewUnstartedServer(http.HandlerFunc(b.servePages))
	b.sealed = httptest.NewUnstartedServer(http.HandlerFunc(b.servePages))
	b.soap = httptest.NewUnstartedServer(http.HandlerFunc(b.serveSOAP))
	b.pages.Config.ErrorLog, b.sealed.Config.ErrorLog, b.soap.Config.ErrorLog = quiet, quiet, quiet
	other := another(t)
	b.sealed.TLS = &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.faults.OtherTLS {
			return other, nil
		}
		return nil, nil
	}}
	b.pages.Start()
	b.sealed.StartTLS()
	b.soap.StartTLS()
	t.Cleanup(b.pages.Close)
	t.Cleanup(b.sealed.Close)
	t.Cleanup(b.soap.Close)
	return b
}

func another(t testing.TB) *tls.Config {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
}

// Dial leads the ports of the box to it.
func (b *Box) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	to := map[string]*httptest.Server{"80": b.pages, "443": b.sealed, "49443": b.soap}[port]
	b.mu.Lock()
	closed := port == "443" && b.faults.NoTLS
	if port == "80" {
		b.plain++
	}
	b.mu.Unlock()
	if to == nil || closed {
		return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("no such port")}
	}
	return new(net.Dialer).DialContext(ctx, network, to.Listener.Addr().String())
}

func (b *Box) Certificate() string {
	sum := sha256.Sum256(b.soap.Certificate().Raw)
	return hex.EncodeToString(sum[:])
}

func (b *Box) Cred() telephony.Credentials {
	return telephony.Credentials{Host: Host, Account: User, Secret: Password, Key: b.Certificate()}
}

func (b *Box) Set(f func(*Faults)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	f(&b.faults)
}

func (b *Box) Clock() time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.now
}

// SetClock is for whoever lives in the real time.
func (b *Box) SetClock(at time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.now = at
}

func (b *Box) Wait(ctx context.Context, d time.Duration) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.now = b.now.Add(d)
	return ctx.Err()
}

func (b *Box) Expire() {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.sids)
}

func (b *Box) Add(s SMS) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sms = append(b.sms, s)
}

func (b *Box) Sent() []SMS {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]SMS{}, b.sent...)
}

func (b *Box) Phones() []Phone {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Phone{}, b.phones...)
}

func (b *Box) AddPhone(p Phone) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.phones = append(b.phones, p)
}

// Plain counts the connections to the pages without TLS.
func (b *Box) Plain() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.plain
}

// SignIns counts the passwords the box was sent, Started the confirmations it began, Failed those that failed lately.
func (b *Box) SignIns() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.signIns
}

func (b *Box) Started() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.started
}

func (b *Box) Failed() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.settle()
	return len(b.failed)
}

// Idle says that no confirmation waits.
func (b *Box) Idle() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.settle()
	return b.confirm == nil || b.confirm.state != "waiting"
}

func (b *Box) answered(ok func(c *confirmation) bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.settle()
	if b.confirm == nil || b.confirm.state != "waiting" || !ok(b.confirm) {
		return false
	}
	b.finish()
	return true
}

func (b *Box) Press() bool {
	return b.answered(func(*confirmation) bool {
		b.presses++
		return true
	})
}

// Presses counts the presses that confirmed something.
func (b *Box) Presses() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.presses
}

func (b *Box) People() []Person {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Person{}, b.people...)
}

func (b *Box) AddPerson(p Person) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p.UID = b.freeUID()
	b.people = append(b.people, p)
}

// RemovePerson is an owner who deletes a user on the box.
func (b *Box) RemovePerson(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.people = slices.DeleteFunc(b.people, func(p Person) bool { return p.Name == name })
	b.signOut(name, "")
}

// freeUID gives the id of a deleted user again.
func (b *Box) freeUID() string {
	for n := 10; ; n++ {
		uid := fmt.Sprintf("boxuser%d", n)
		if !slices.ContainsFunc(b.people, func(p Person) bool { return p.UID == uid }) {
			return uid
		}
	}
}

func (b *Box) person(name string) *Person {
	for i := range b.people {
		if b.people[i].Name == name {
			return &b.people[i]
		}
	}
	return nil
}

func (b *Box) DialCode(code string) bool {
	return b.answered(func(c *confirmation) bool { return code == c.code })
}

// Begin starts a confirmation of somebody else.
func (b *Box) Begin() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.begin("somebody")
}

func (b *Box) settle() {
	if c := b.confirm; c != nil && c.state == "waiting" && b.now.Sub(c.began) >= Runs {
		b.end()
	}
	for len(b.failed) > 0 && b.now.Sub(b.failed[0]) >= time.Hour {
		b.failed = b.failed[1:]
	}
}

func (b *Box) finish() {
	b.confirm.state, b.failed = "done", nil
	if b.confirm.sid != "" {
		b.open[b.confirm.sid] = b.now
	}
}

func (b *Box) end() {
	b.confirm = nil
	b.failed = append(b.failed, b.now)
}

func (b *Box) begin(owner string) (methods, refused string) {
	b.settle()
	switch {
	case len(b.failed) >= 3:
		return "", "867"
	case b.confirm != nil && b.confirm.state == "waiting":
		return "", "868"
	}
	b.started++
	b.confirm = &confirmation{owner: owner, code: fmt.Sprintf("*1%04d", 3822+b.started), state: "waiting", began: b.now}
	if b.faults.NoMethods {
		return "button", ""
	}
	return "button,dtmf;" + b.confirm.code + ",googleauth", ""
}

func derive(challenge, password string) string {
	var r1, r2 int
	var s1, s2 string
	if _, err := fmt.Sscanf(strings.ReplaceAll(challenge, "$", " "), "2 %d %s %d %s", &r1, &s1, &r2, &s2); err != nil {
		return ""
	}
	a, _ := hex.DecodeString(s1)
	c, _ := hex.DecodeString(s2)
	k, _ := pbkdf2.Key(sha256.New, password, a, r1, 32)
	k, _ = pbkdf2.Key(sha256.New, string(k), c, r2, 32)
	return s2 + "$" + hex.EncodeToString(k)
}

func (b *Box) session(w http.ResponseWriter, sid string) {
	block := max(0, int(b.blocked.Sub(b.now)/time.Second))
	rights, names := "", ""
	if p := b.person(b.sids[sid]); p != nil && p.Admin == 0 {
		rights = "<Name>Phone</Name><Access>2</Access>"
	} else if sid != noSession {
		rights = "<Name>Phone</Name><Access>2</Access><Name>Dial</Name><Access>2</Access><Name>BoxAdmin</Name><Access>2</Access><Name>App</Name><Access>2</Access>"
	}
	if !b.faults.Hidden {
		var l strings.Builder
		for i, p := range b.people {
			_, _ = fmt.Fprintf(&l, `<User last="%d">%s</User>`, max(0, 1-i), p.Name)
		}
		names = l.String()
	}
	_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="utf-8"?><SessionInfo><SID>%s</SID><Challenge>%s</Challenge><BlockTime>%d</BlockTime><Rights>%s</Rights><Users>%s</Users></SessionInfo>`, sid, b.challenge, block, rights, names)
}

func (b *Box) login(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Form.Get("logout") != "":
		delete(b.sids, r.Form.Get("sid"))
	case r.Method == http.MethodPost:
		b.signIns++
		if b.now.Before(b.blocked) {
			break
		}
		if p := b.person(r.Form.Get("username")); p != nil && p.Enabled && b.challenge != "" && r.Form.Get("response") == derive(b.challenge, p.Password) {
			b.n++
			b.wrong, b.challenge = 0, ""
			sid := fmt.Sprintf("%016x", 0xabc000+b.n)
			b.sids[sid] = p.Name
			b.session(w, sid)
			return
		}
		b.wrong++
		b.blocked = b.now.Add(time.Duration(1<<min(b.wrong, 10)) * time.Second)
	}
	b.n++
	b.challenge = fmt.Sprintf("2$1000$%08x$1000$%08x", 0x5a170000+b.n, 0x5a180000+b.n)
	b.session(w, noSession)
}

func (b *Box) servePages(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.faults.Redirect:
		http.Redirect(w, r, "http://192.0.2.1/", http.StatusTemporaryRedirect)
		return
	case r.URL.Path == "/login_sid.lua":
		b.login(w, r)
		return
	case strings.HasPrefix(r.URL.Path, "/api/v0/"):
		b.serveREST(w, r)
		return
	case b.sids[r.Form.Get("sid")] == "":
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, people)
		return
	case b.faults.Garbage:
		_, _ = io.WriteString(w, `{"pid":"smsList","data":{"smsListData":"`)
		return
	case b.faults.Huge:
		_, _ = io.WriteString(w, `{"pid":"`+strings.Repeat("a", 5<<20)+`"}`)
		return
	}
	var out any
	switch r.URL.Path {
	case "/data.lua":
		out = b.page(r)
	case "/twofactor.lua":
		out = b.twofactor(r)
	default:
		http.NotFound(w, r)
		return
	}
	if out == nil {
		if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
			_ = c.Close()
		}
		return
	}
	if s, ok := out.(string); ok {
		_, _ = io.WriteString(w, s)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (b *Box) page(r *http.Request) any {
	name := r.Form.Get("page")
	if name == "phoneline" {
		return b.phoneline(r)
	}
	if b.faults.NoGSM || name != "smsList" && name != "smsSendMsg" {
		return map[string]any{"pid": "overview", "data": map[string]any{}}
	}
	if name == "smsList" && r.Form.Has("delete") {
		if b.faults.KeepsAll {
			return map[string]any{"pid": name, "data": map[string]any{"delete": "error"}}
		}
		b.sms = slices.DeleteFunc(b.sms, func(m SMS) bool { return strconv.Itoa(m.UID) == r.Form.Get("messageId") })
		return map[string]any{"pid": name, "data": map[string]any{"delete": "ok"}}
	}
	if name == "smsList" {
		if b.faults.CutList && len(b.handed) > 0 {
			return nil
		}
		rows := []any{}
		for _, m := range b.sms {
			row := map[string]any{"uid": m.UID, "answerable": m.From != "", "status": 6, "status_name": m.Status, "date": m.Date, "text": m.Text}
			if m.From != "" {
				row["sender"] = m.From
			} else {
				row["receiver"] = m.To
			}
			rows = append(rows, row)
		}
		return map[string]any{"pid": name, "data": map[string]any{"smsListData": map[string]any{"tfaEnabled": !b.faults.NoTFA, "messages": rows}}}
	}
	data := map[string]any{}
	owner := r.Form.Get("sid") + r.Form.Get("recipient") + r.Form.Get("newMessage")
	given := b.confirm != nil && b.confirm.owner == owner && b.confirm.state == "done" && r.Form.Has("twofactor")
	switch {
	case r.Form.Has("second_apply") && b.faults.SecondAsks && !given:
		methods, refused := b.begin(owner)
		if refused != "" {
			methods = "starterror;92"
		}
		data["second_apply"], data["twofactor"] = "twofactor", methods
		if b.faults.CutAsk {
			return nil
		}
	case r.Form.Has("second_apply"):
		if b.faults.SecondAsks {
			b.confirm = nil
			b.sent = append(b.sent, SMS{To: r.Form.Get("recipient"), Text: r.Form.Get("newMessage"), Status: "sent"})
		}
		data["second_apply"] = "ok"
		b.handed = append(b.handed, r.Form.Get("new_uid"))
		for i, m := range b.sms {
			if strconv.Itoa(m.UID) == r.Form.Get("new_uid") && m.Status == "pending" && !b.faults.Stuck {
				b.sms[i].Status = "sent"
			}
		}
		if b.faults.CutSecond {
			return nil
		}
		if b.faults.SecondState != "" {
			data["second_apply"] = b.faults.SecondState
		}
	case !r.Form.Has("apply") || len([]rune(r.Form.Get("newMessage"))) > 70:
		data["apply"] = "valerror"
	case b.faults.SecondAsks:
		b.kept++
		b.sms = append(b.sms, SMS{UID: 700 + b.kept, To: r.Form.Get("recipient"), Text: r.Form.Get("newMessage"), Status: "pending"})
		if b.faults.CutSend {
			return nil
		}
		if b.faults.PageFirst {
			return people
		}
		data["apply"], data["new_uid"] = "ok", 700+b.kept
	case given:
		b.confirm = nil
		b.sent = append(b.sent, SMS{UID: 500 + len(b.sent), To: r.Form.Get("recipient"), Text: r.Form.Get("newMessage"), Status: "sent"})
		if b.faults.Lists != "" {
			m := b.sent[len(b.sent)-1]
			m.Status, m.Date = b.faults.Lists, b.now.Format(time.RFC3339)
			b.sms = append(b.sms, m)
		}
		if b.faults.CutSend {
			return nil
		}
		if b.faults.PageSend {
			return people
		}
		data["apply"], data["new_uid"] = "ok", 500+len(b.sent)-1
		if b.faults.LockAfterSend {
			clear(b.sids)
			b.blocked = b.now.Add(time.Minute)
		}
		if b.faults.SendState != "" {
			b.sent = b.sent[:len(b.sent)-1]
			data["apply"] = b.faults.SendState
			delete(data, "new_uid")
		}
	case b.confirmed(r.Form.Get("sid")):
		b.sent = append(b.sent, SMS{UID: 500 + len(b.sent), To: r.Form.Get("recipient"), Text: r.Form.Get("newMessage"), Status: "sent"})
		data["apply"], data["new_uid"] = "ok", 500+len(b.sent)-1
	default:
		methods, refused := b.begin(owner)
		data["apply"], data["twofactor"] = "twofactor", methods
		if refused != "" {
			data["apply"] = "saveerror"
			delete(data, "twofactor")
		}
	}
	return map[string]any{"pid": name, "data": data}
}

func (b *Box) phoneline(r *http.Request) any {
	data := map[string]any{}
	if r.Form.Has("apply_national") {
		const owner = "national"
		sid := r.Form.Get("sid")
		again := b.confirm != nil && b.confirm.owner == owner+sid && b.confirm.state == "done" && r.Form.Has("twofactor")
		if !again && !b.confirmed(sid) {
			methods, refused := b.begin(owner + sid)
			data["apply_national"], data["twofactor"] = "twofactor", methods
			if refused != "" {
				data = map[string]any{"apply_national": "saveerror"}
			}
			if b.faults.CutNational {
				return nil
			}
			return map[string]any{"pid": "phoneline", "data": data}
		}
		if again {
			b.confirm = nil
		}
		for i, p := range b.phones {
			b.phones[i].Domestic = r.Form.Has("voipext" + strconv.Itoa(p.Index))
		}
		return map[string]any{"pid": "phoneline", "data": map[string]any{"apply_national": "ok"}}
	}
	values := []any{}
	for _, p := range b.phones {
		only := "0"
		if p.Domestic {
			only = "1"
		}
		values = append(values, map[string]any{"idx": p.Index, "Name": p.Name, "NationalCallsOnly": only})
	}
	data["security"] = map[string]any{"nationalCalls": map[string]any{"max_selectable": len(values), "values": values}}
	return map[string]any{"pid": "phoneline", "data": data}
}

// Handed are the ids of the SMS that got the second step.
func (b *Box) Handed() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.handed)
}

func (b *Box) twofactor(r *http.Request) any {
	b.settle()
	waiting := b.confirm != nil && b.confirm.state == "waiting"
	if waiting && r.Form.Has("tfa_cancel") {
		b.end()
		waiting = false
	}
	if code := r.Form.Get("tfa_googleauth"); waiting && code != "" {
		if p := b.person(b.sids[r.Form.Get("sid")]); p != nil && b.takes(p, code) {
			b.finish()
			waiting = false
		}
	}
	return map[string]any{"done": b.confirm != nil && b.confirm.state == "done", "active": waiting}
}

func soapFault(w http.ResponseWriter, code string) {
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>%s</errorCode><errorDescription>refused</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`, code)
}

func (b *Box) trusted(r *http.Request) bool {
	c, err := digest.ParseCredentials(r.Header.Get("Authorization"))
	if err != nil {
		return false
	}
	b.mu.Lock()
	p := Person{}
	if found := b.person(c.Username); found != nil {
		p = *found
	}
	b.mu.Unlock()
	want, err := digest.Digest(&digest.Challenge{Realm: realm, Nonce: nonce, QOP: []string{"auth"}, Algorithm: "MD5"},
		digest.Options{Method: r.Method, URI: r.URL.RequestURI(), Count: c.Nc, Cnonce: c.Cnonce, Username: p.Name, Password: p.Password})
	return err == nil && p.Name != "" && p.Enabled && c.Response == want.Response
}

func texts(body []byte) map[string]string {
	out := map[string]string{}
	d := xml.NewDecoder(strings.NewReader(string(body)))
	text := ""
	for {
		t, err := d.Token()
		if err != nil {
			return out
		}
		switch t := t.(type) {
		case xml.StartElement:
			text = ""
		case xml.CharData:
			text += string(t)
		case xml.EndElement:
			out[t.Name.Local] = text
			text = ""
		}
	}
}

func escaped(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (b *Box) serveSOAP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if !b.trusted(r) {
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm=%q, nonce=%q, algorithm=MD5, qop="auth"`, realm, nonce))
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.settle()
	_, action, _ := strings.Cut(r.Header.Get("SOAPAction"), "#")
	in := texts(body)
	out := map[string]string{}
	const own = "NewX_AVM-DE_"
	switch action {
	case "X_AVM-DE_GetNumbers":
		out["NewNumberList"] = `<?xml version="1.0" encoding="iso-8859-1"?><List><Item><Number>` + Landline + `</Number><Type>eVoIP</Type><Index>0</Index><Name></Name></Item><Item><Number>` + Number + `</Number><Type>eGSM</Type><Index>0</Index><Name>Mobile</Name></Item></List>`
	case "X_AVM-DE_GetVoIPCommonCountryCode":
		if b.faults.NoCountry {
			soapFault(w, "401")
			return
		}
		out[own+"LKZ"], out[own+"LKZPrefix"] = "370", "00"
	case "X_AVM-DE_GetClients":
		var l strings.Builder
		for _, p := range b.phones {
			_, inner, _ := strings.Cut(p.Incoming, "?>")
			_, _ = fmt.Fprintf(&l, `<Item><X_AVM-DE_ClientIndex>%d</X_AVM-DE_ClientIndex><X_AVM-DE_ClientUsername>%s</X_AVM-DE_ClientUsername><X_AVM-DE_PhoneName>%s</X_AVM-DE_PhoneName><X_AVM-DE_OutGoingNumber>%s</X_AVM-DE_OutGoingNumber><X_AVM-DE_InComingNumbers>%s</X_AVM-DE_InComingNumbers></Item>`, p.Index, p.User, p.Name, p.Outgoing, inner)
		}
		out[own+"ClientList"] = "<List>" + l.String() + "</List>"
	case "X_AVM-DE_SetClient4", "X_AVM-DE_DeleteClient":
		c, _ := digest.ParseCredentials(r.Header.Get("Authorization"))
		if b.faults.Apart || c == nil || !b.confirmedBy(c.Username) {
			if b.confirm == nil || b.confirm.state != "done" || in["token"] == "" || b.confirm.owner != in["token"] {
				soapFault(w, "866")
				return
			}
			b.confirm = nil
		}
		var i int
		_, _ = fmt.Sscan(in[own+"ClientIndex"], &i)
		keep := b.phones[:0:0]
		for _, p := range b.phones {
			if p.Index != i {
				keep = append(keep, p)
			}
		}
		if b.phones = keep; action == "X_AVM-DE_SetClient4" {
			b.phones = append(b.phones, Phone{Index: i, User: in[own+"ClientUsername"], Password: in[own+"ClientPassword"], Name: in[own+"PhoneName"], Outgoing: in[own+"OutGoingNumber"], Incoming: in[own+"InComingNumbers"], Domestic: true})
			out[own+"InternalNumber"] = strconv.Itoa(620 + i)
		}
	case "SetConfig":
		if in["NewAction"] == "stop" {
			if b.confirm != nil && b.confirm.state == "waiting" && b.confirm.owner == in["token"] {
				b.end()
			}
			out["NewState"] = "stopped"
			break
		}
		token := fmt.Sprintf("TOKEN%d", b.started+1)
		methods, refused := b.begin(token)
		if refused != "" {
			soapFault(w, refused)
			return
		}
		out["NewState"], out["NewToken"], out["NewMethods"] = "waitingforauth", token, methods
	case "GetState":
		out["NewState"] = "stopped"
		if c := b.confirm; c != nil && c.owner == in["token"] {
			out["NewState"] = map[string]string{"waiting": "waitingforauth", "done": "authenticated"}[c.state]
		}
	default:
		soapFault(w, "401")
		return
	}
	var res strings.Builder
	res.WriteString(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:` + action + `Response xmlns:u="urn:dslforum-org:service:x:1">`)
	for k, v := range out {
		res.WriteString("<" + k + ">" + escaped(v) + "</" + k + ">")
	}
	_, _ = io.WriteString(w, res.String()+`</u:`+action+`Response></s:Body></s:Envelope>`)
}

// Listed are the SMS in the list of the box.
func (b *Box) Listed() []SMS {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.sms)
}
