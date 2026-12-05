package traffic

import (
	"encoding/json"
	"errors"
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
}

type Event struct {
	Flow  *Flow
	Alert *Alert
}

type wireFlow struct {
	Flow
	ReqBody  []byte `json:"reqBody,omitempty"`
	RespBody []byte `json:"respBody,omitempty"`
}

type wireEvent struct {
	Flow  *wireFlow `json:"flow,omitempty"`
	Alert *Alert    `json:"alert,omitempty"`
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
	switch {
	case w.Flow != nil && w.Alert == nil:
		f := w.Flow.Flow
		f.ReqBody, f.RespBody = w.Flow.ReqBody, w.Flow.RespBody
		if !validFlow(&f) {
			return Event{}, ErrEvent
		}
		return Event{Flow: &f}, nil
	case w.Alert != nil && w.Flow == nil:
		a := *w.Alert
		if !text(a.Package, 256) || !text(a.Host, 253) || a.UID < -1 {
			return Event{}, ErrEvent
		}
		return Event{Alert: &a}, nil
	}
	return Event{}, ErrEvent
}

func text(s string, limit int) bool { return len(s) <= limit && utf8.ValidString(s) }

func validFlow(f *Flow) bool {
	if !text(f.Package, 256) || !text(f.Host, 253) || !text(f.Dst, 64) || !text(f.Reason, 64) ||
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
