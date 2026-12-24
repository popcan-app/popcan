package traffic

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxEventLine = 1 << 20
	maxField     = 8 << 10
	maxHeaders   = 64
)

var ErrEvent = errors.New("traffic: bad event")

type Alert struct {
	Package string `json:"package"`
	UID     int    `json:"uid"`
	Host    string `json:"host"`
	Code    uint8  `json:"code"`
	Closed  bool   `json:"closed,omitempty"`
	// Upstream is set when the server, not the app, refused the decrypted connection.
	Upstream bool `json:"upstream,omitempty"`
}

type DNSQuery struct {
	Package string    `json:"package"`
	UID     int       `json:"uid"`
	Name    string    `json:"name"`
	Type    uint16    `json:"type"`
	Exit    string    `json:"exit"`
	Blocked string    `json:"blocked,omitempty"`
	Rcode   int       `json:"rcode"`
	Ms      int       `json:"ms"`
	Time    time.Time `json:"time"`
}

type Miss struct {
	Kind  string    `json:"kind"`
	UID   int       `json:"uid"`
	Dst   string    `json:"dst"`
	Count int       `json:"count"`
	Time  time.Time `json:"time"`
}

type Health struct {
	Part       string    `json:"part"`
	Up         bool      `json:"up"`
	Error      string    `json:"error,omitempty"`
	Generation uint64    `json:"generation"`
	Time       time.Time `json:"time"`
}

type Event struct {
	Flow   *Flow
	Alert  *Alert
	DNS    *DNSQuery
	Miss   *Miss
	Health *Health
}

type wireFlow struct {
	Flow
	ReqBody  []byte `json:"reqBody,omitempty"`
	RespBody []byte `json:"respBody,omitempty"`
}

type wireEvent struct {
	Flow   *wireFlow `json:"flow,omitempty"`
	Alert  *Alert    `json:"alert,omitempty"`
	DNS    *DNSQuery `json:"dns,omitempty"`
	Miss   *Miss     `json:"miss,omitempty"`
	Health *Health   `json:"health,omitempty"`
}

func EncodeEvent(e Event) ([]byte, error) {
	var w wireEvent
	switch {
	case e.Flow != nil:
		f := *e.Flow
		f.ReqBody, _ = capBody(f.ReqBody)
		f.RespBody, _ = capBody(f.RespBody)
		w.Flow = &wireFlow{Flow: f, ReqBody: f.ReqBody, RespBody: f.RespBody}
	case e.Alert != nil:
		w.Alert = e.Alert
	case e.DNS != nil:
		w.DNS = e.DNS
	case e.Miss != nil:
		w.Miss = e.Miss
	case e.Health != nil:
		w.Health = e.Health
	default:
		return nil, ErrEvent
	}
	b, err := json.Marshal(w)
	if err != nil || len(b)+1 > MaxEventLine {
		return nil, ErrEvent
	}
	return append(b, '\n'), nil
}

func DecodeEvent(line []byte) (Event, error) {
	if len(line) == 0 || len(line) > MaxEventLine {
		return Event{}, ErrEvent
	}
	var w wireEvent
	if json.Unmarshal(line, &w) != nil {
		return Event{}, ErrEvent
	}
	n := 0
	for _, set := range []bool{w.Flow != nil, w.Alert != nil, w.DNS != nil, w.Miss != nil, w.Health != nil} {
		if set {
			n++
		}
	}
	if n != 1 {
		return Event{}, ErrEvent
	}
	switch {
	case w.Flow != nil:
		f := w.Flow.Flow
		f.ReqBody, f.RespBody = w.Flow.ReqBody, w.Flow.RespBody
		if !validFlow(&f) {
			return Event{}, ErrEvent
		}
		return Event{Flow: &f}, nil
	case w.Alert != nil:
		a := *w.Alert
		if !text(a.Package, 256) || !text(a.Host, 253) || a.UID < -1 {
			return Event{}, ErrEvent
		}
		return Event{Alert: &a}, nil
	case w.DNS != nil:
		d := *w.DNS
		if !text(d.Package, 256) || !text(d.Name, 253) || !text(d.Exit, 64) || !text(d.Blocked, 32) || d.UID < -1 ||
			d.Rcode < 0 || d.Rcode > 4095 || d.Ms < 0 || d.Ms > 60_000 {
			return Event{}, ErrEvent
		}
		return Event{DNS: &d}, nil
	case w.Miss != nil:
		m := *w.Miss
		if !missKinds[m.Kind] || !text(m.Dst, 64) || m.UID < -1 || m.Count < 1 || m.Count > 1<<20 {
			return Event{}, ErrEvent
		}
		return Event{Miss: &m}, nil
	}
	h := *w.Health
	if !healthParts[h.Part] && !exitPart(h.Part) || !text(h.Error, 64) {
		return Event{}, ErrEvent
	}
	return Event{Health: &h}, nil
}

var (
	missKinds   = map[string]bool{"owner": true, "uid": true, "host": true}
	healthParts = map[string]bool{"tcp": true, "dns": true, "dns-route": true, "mitm": true, "config": true, "egress": true}
)

func exitPart(p string) bool {
	id, ok := strings.CutPrefix(p, "exit:")
	if !ok || id == "" || len(id) > 32 {
		return false
	}
	for _, r := range id {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

func text(s string, limit int) bool { return len(s) <= limit && utf8.ValidString(s) }

func validFlow(f *Flow) bool {
	if !text(f.Package, 256) || !text(f.Host, 253) || !text(f.Dst, 64) || !text(f.Reason, 64) || !text(f.Exit, 64) || !text(f.Rule, 32) ||
		!text(f.Method, 32) || !text(f.URL, maxField) || !text(f.Error, 64) || f.UID < -1 ||
		f.Status < 0 || f.Status > 999 || f.ReqSize < 0 || f.RespSize < 0 || f.Duration < 0 || f.Duration > 24*time.Hour {
		return false
	}
	for _, h := range []map[string]string{f.ReqHead, f.RespHead} {
		if len(h) > maxHeaders {
			return false
		}
		for k, v := range h {
			if !text(k, 256) || !text(v, maxField) {
				return false
			}
		}
	}
	var t1, t2 bool
	f.ReqBody, t1 = capBody(f.ReqBody)
	f.RespBody, t2 = capBody(f.RespBody)
	f.Truncated = f.Truncated || t1 || t2
	f.ID = 0
	return true
}
