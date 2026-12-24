package deviceapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	Protocol        = "popcan.device"
	Version         = 1
	DefaultMaxLine  = 8 << 20
	FrameMaxLine    = 32 << 20
	maxNameLen      = 64
	maxErrorMessage = 256
	maxWindowName   = 96
)

var (
	ErrClosed   = errors.New("deviceapi: connection closed")
	ErrProtocol = errors.New("deviceapi: protocol error")
	ErrVersion  = errors.New("deviceapi: unsupported protocol or version")
	ErrTooLarge = errors.New("deviceapi: line too large")
	ErrInvalid  = errors.New("deviceapi: invalid request")
)

type Error struct {
	Code     string
	Message  string
	Obscured *Obscured
}

type Obscured struct {
	UID     int
	Package string
	Window  string
}

func (e *Error) Error() string { return "deviceapi: device error " + e.Code }

func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

func Code(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return ""
}

type Message struct {
	ID     uint64
	Reply  bool
	OK     bool
	Result json.RawMessage
	Err    *Error
	Event  string
	Data   json.RawMessage
}

type wireMessage struct {
	ID     json.RawMessage `json:"id"`
	OK     *bool           `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code     string          `json:"code"`
		Message  string          `json:"message"`
		Obscured json.RawMessage `json:"obscured"`
	} `json:"error"`
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

func Decode(line []byte) (Message, error) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 || line[0] != '{' || !utf8.Valid(line) {
		return Message{}, ErrProtocol
	}
	var w wireMessage
	if err := json.Unmarshal(line, &w); err != nil {
		return Message{}, ErrProtocol
	}
	if w.Event != "" {
		if !validName(w.Event) {
			return Message{}, ErrProtocol
		}
		return Message{Event: w.Event, Data: nullable(w.Data)}, nil
	}
	if w.OK == nil || len(w.ID) == 0 {
		return Message{}, ErrProtocol
	}
	id, err := strconv.ParseUint(string(w.ID), 10, 64)
	if err != nil {
		return Message{}, ErrProtocol
	}
	m := Message{ID: id, Reply: true, OK: *w.OK, Result: nullable(w.Result)}
	if !m.OK {
		code := "internal"
		msg := ""
		var obscured *Obscured
		if w.Error != nil {
			if validCode(w.Error.Code) {
				code = w.Error.Code
			}
			msg = truncate(w.Error.Message, maxErrorMessage)
			if code == "rejected" {
				obscured = decodeObscured(w.Error.Obscured)
			}
		}
		m.Err = &Error{Code: code, Message: msg, Obscured: obscured}
	}
	return m, nil
}

func decodeObscured(raw json.RawMessage) *Obscured {
	var o struct {
		UID     int    `json:"uid"`
		Package string `json:"package"`
		Window  string `json:"window"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &o) != nil || o.UID < 0 {
		return nil
	}
	out := &Obscured{UID: o.UID, Window: CleanWindowName(o.Window)}
	if ValidPackage(o.Package) {
		out.Package = o.Package
	}
	return out
}

func CleanWindowName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= maxWindowName {
			break
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune(" .,_:#=/@(){}[]-+", r):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func nullable(r json.RawMessage) json.RawMessage {
	if len(r) == 0 || string(r) == "null" {
		return json.RawMessage("{}")
	}
	return r
}

func validName(s string) bool {
	if s == "" || len(s) > maxNameLen {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func validCode(s string) bool {
	if s == "" || len(s) > maxNameLen {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < 'a' || c > 'z') && c != '_' && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func readLine(r *bufio.Reader, max int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(buf)+len(chunk) > max {
			return nil, ErrTooLarge
		}
		buf = append(buf, chunk...)
		switch {
		case err == nil:
			return buf, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case len(buf) > 0:
			return nil, fmt.Errorf("%w: truncated line", ErrProtocol)
		default:
			return nil, err
		}
	}
}

func encodeRequest(id uint64, method, as string, params any) ([]byte, error) {
	if !validName(method) {
		return nil, ErrInvalid
	}
	req := struct {
		ID     uint64 `json:"id"`
		Method string `json:"method"`
		As     string `json:"as,omitempty"`
		Params any    `json:"params,omitempty"`
	}{id, method, as, params}
	b, err := json.Marshal(req)
	if err != nil {
		return nil, ErrInvalid
	}
	return append(b, '\n'), nil
}
