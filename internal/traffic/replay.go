package traffic

import (
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	ReplayMaxAge    = 15 * time.Minute
	ReplayTemplates = 512
	ReplayPerWork   = 200
	ReplayInterval  = 200 * time.Millisecond
	ReplayWorks     = 256
	MaxReplayTarget = 2048
	MaxReplayLine   = 64 << 10
	ReplayTimeout   = 30 * time.Second
	ReplayBlocked   = "blocked"
)

var (
	ErrReplayNoFlow   = errors.New("traffic: no request of the app in this work to replay")
	ErrReplayMethod   = errors.New("traffic: only GET and HEAD requests are replayed")
	ErrReplayExpired  = errors.New("traffic: the app sent that request more than 15 minutes ago")
	ErrReplayTarget   = errors.New("traffic: a replay changes only the path and the query")
	ErrReplayLimit    = errors.New("traffic: this work replayed as many requests as it may")
	ErrReplayRequest  = errors.New("traffic: bad replay request")
	ErrReplayRefused  = errors.New("traffic: the device refused the replay")
	ErrReplayNotSaved = errors.New("traffic: the request was not decrypted, so it cannot be replayed")
	ErrReplayPrivate  = errors.New("traffic: the owner keeps this app's traffic private")
	ErrReplayLease    = errors.New("traffic: the work no longer holds the app")
	ErrReplayOff      = errors.New("traffic: the device cannot send replays now")
)

// ReplayChange is all a replay may change in the app's own request.
type ReplayChange struct {
	Path  string
	Query *string
}

// ReplayRequest is what the server asks a device's sidecar to send for an app: the app's own
// request with another path or query, to the address and host the app used.
type ReplayRequest struct {
	UID     int               `json:"uid"`
	Package string            `json:"package"`
	Dst     string            `json:"dst"`
	Host    string            `json:"host"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Header  map[string]string `json:"header"`
}

var dropHeaders = map[string]bool{
	"host": true, "connection": true, "keep-alive": true, "proxy-connection": true, "proxy-authorization": true, "proxy-authenticate": true,
	"te": true, "trailer": true, "transfer-encoding": true, "upgrade": true, "content-length": true, "expect": true,
	"if-none-match": true, "if-modified-since": true, "if-match": true, "if-unmodified-since": true, "if-range": true, "range": true,
}

func replayable(method string) bool { return method == http.MethodGet || method == http.MethodHead }

// Validate checks a request the way the sidecar takes it: GET or HEAD over HTTPS to the
// host it names, a numeric destination, and headers within the event caps.
func (r ReplayRequest) Validate() error {
	if !replayable(r.Method) || r.UID < 0 || !text(r.Package, 256) || r.Package == "" || len(r.URL) > maxField {
		return ErrReplayRequest
	}
	if h, _, err := net.SplitHostPort(r.Dst); err != nil || net.ParseIP(h) == nil {
		return ErrReplayRequest
	}
	u, err := url.Parse(r.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Hostname() != r.Host || r.Host == "" || len(r.Host) > 253 {
		return ErrReplayRequest
	}
	if len(r.Header) > maxHeaders {
		return ErrReplayRequest
	}
	for k, v := range r.Header {
		if !validHeader(k, v) || dropHeaders[strings.ToLower(k)] {
			return ErrReplayRequest
		}
	}
	return nil
}

func validHeader(k, v string) bool {
	if k == "" || len(k) > 256 || len(v) > maxField || !utf8.ValidString(v) {
		return false
	}
	for _, c := range k {
		if c <= ' ' || c >= 0x7f || c == ':' {
			return false
		}
	}
	return !strings.ContainsAny(v, "\r\n\x00")
}

func EncodeReplay(r ReplayRequest) ([]byte, error) {
	if r.Validate() != nil {
		return nil, ErrReplayRequest
	}
	return json.Marshal(r)
}

func DecodeReplay(b []byte) (ReplayRequest, error) {
	var r ReplayRequest
	if len(b) > MaxReplayLine || json.Unmarshal(b, &r) != nil || r.Validate() != nil {
		return ReplayRequest{}, ErrReplayRequest
	}
	return r, nil
}

// ReplayURL is the app's URL with the path and query of the change; scheme and host stay.
func ReplayURL(orig string, ch ReplayChange) (string, error) {
	u, err := url.Parse(orig)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", ErrReplayTarget
	}
	if ch.Path != "" {
		p := ch.Path
		if len(p) > MaxReplayTarget || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "?#\\") || !printable(p) {
			return "", ErrReplayTarget
		}
		np, err := url.Parse(p)
		if err != nil || np.Scheme != "" || np.Host != "" || np.User != nil {
			return "", ErrReplayTarget
		}
		for seg := range strings.SplitSeq(np.Path, "/") {
			if seg == "." || seg == ".." {
				return "", ErrReplayTarget
			}
		}
		u.Path, u.RawPath = np.Path, np.RawPath
	}
	if ch.Query != nil {
		q := strings.TrimPrefix(*ch.Query, "?")
		if len(q) > MaxReplayTarget || strings.ContainsAny(q, "#") || !printable(q) {
			return "", ErrReplayTarget
		}
		u.RawQuery = q
	}
	u.Fragment, u.RawFragment = "", ""
	return u.String(), nil
}

func printable(s string) bool {
	for _, c := range s {
		if c <= ' ' || c == 0x7f {
			return false
		}
	}
	return utf8.ValidString(s)
}

type replayTemplate struct {
	device, pkg, work string
	uid               int
	dst, host, method string
	url               string
	header            map[string]string
	at                time.Time
}

type replayQuota struct {
	used int
	next time.Time
	seen time.Time
}

// Replays keeps, for a bounded time, what is needed to send again a request an app made:
// its unredacted headers, which never leave this store. It has no I/O; the server sends a
// planned request through the device's sidecar.
type Replays struct {
	mu    sync.Mutex
	now   func() time.Time
	tpl   map[uint64]replayTemplate
	order []uint64
	works map[string]*replayQuota
}

func NewReplays(now func() time.Time) *Replays {
	if now == nil {
		now = time.Now
	}
	return &Replays{now: now, tpl: map[uint64]replayTemplate{}, works: map[string]*replayQuota{}}
}

// Keep remembers the flow the ring stored as id, given with its headers as the sidecar
// reported them. Only decrypted GET and HEAD requests over HTTPS that a work held are kept.
func (r *Replays) Keep(id uint64, f Flow) {
	if r == nil || id == 0 || f.Work == "" || !f.Decrypted || !replayable(f.Method) || f.Error != "" || f.UID < 0 || f.Package == "" {
		return
	}
	u, err := url.Parse(f.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() != f.Host || f.Host == "" {
		return
	}
	h := make(map[string]string, len(f.ReqHead))
	for k, v := range f.ReqHead {
		if !dropHeaders[strings.ToLower(k)] && validHeader(k, v) && len(h) < maxHeaders {
			h[k] = v
		}
	}
	t := replayTemplate{device: f.Device, pkg: f.Package, work: f.Work, uid: f.UID, dst: f.Dst, host: f.Host, method: f.Method, url: f.URL, header: h, at: r.now()}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prune()
	if len(r.order) >= ReplayTemplates {
		delete(r.tpl, r.order[0])
		r.order = r.order[1:]
	}
	r.tpl[id] = t
	r.order = append(r.order, id)
}

func (r *Replays) prune() {
	cut := r.now().Add(-ReplayMaxAge)
	n := 0
	for n < len(r.order) && !r.tpl[r.order[n]].at.After(cut) {
		delete(r.tpl, r.order[n])
		n++
	}
	r.order = r.order[n:]
}

// Forget drops the requests kept for a device, or every one for "".
func (r *Replays) Forget(device string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	keep := r.order[:0]
	for _, id := range r.order {
		if device == "" || r.tpl[id].device == device {
			delete(r.tpl, id)
			continue
		}
		keep = append(keep, id)
	}
	r.order = keep
}

// Planned is a replay ready to send: the request, the device it goes through and when the
// work may send it.
type Planned struct {
	Device  string
	Request ReplayRequest
	Wait    time.Duration
}

// Plan turns flow id of work into a request with the change, counting it against the
// work's cap and spacing it from the work's previous replay.
func (r *Replays) Plan(work string, id uint64, ch ReplayChange) (Planned, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tpl[id]
	if !ok || work == "" || t.work != work {
		return Planned{}, ErrReplayNoFlow
	}
	now := r.now()
	if now.Sub(t.at) > ReplayMaxAge {
		return Planned{}, ErrReplayExpired
	}
	u, err := ReplayURL(t.url, ch)
	if err != nil {
		return Planned{}, err
	}
	q := r.works[work]
	if q == nil {
		if len(r.works) >= ReplayWorks {
			r.evictWork()
		}
		q = &replayQuota{}
		r.works[work] = q
	}
	if q.used >= ReplayPerWork {
		return Planned{}, ErrReplayLimit
	}
	q.used++
	q.seen = now
	at := now
	if q.next.After(now) {
		at = q.next
	}
	q.next = at.Add(ReplayInterval)
	h := maps.Clone(t.header)
	req := ReplayRequest{UID: t.uid, Package: t.pkg, Dst: t.dst, Host: t.host, Method: t.method, URL: u, Header: h}
	if req.Validate() != nil {
		return Planned{}, ErrReplayTarget
	}
	return Planned{Device: t.device, Request: req, Wait: at.Sub(now)}, nil
}

func (r *Replays) evictWork() {
	var oldest string
	var at time.Time
	for k, q := range r.works {
		if oldest == "" || q.seen.Before(at) {
			oldest, at = k, q.seen
		}
	}
	delete(r.works, oldest)
}

// Kept says whether flow id can still be replayed by work.
func (r *Replays) Kept(work string, id uint64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tpl[id]
	return ok && t.work == work && r.now().Sub(t.at) <= ReplayMaxAge
}
