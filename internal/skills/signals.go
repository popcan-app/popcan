package skills

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// Clock is the time as a view that declared it gets it, in the time zone of the server.
type Clock struct {
	Now     int64  `json:"now"`
	Zone    string `json:"zone"`
	Date    string `json:"date"`
	Time    string `json:"time"`
	Weekday string `json:"weekday"`
	Hour    int    `json:"hour"`
	Minute  int    `json:"minute"`
}

func ClockAt(t time.Time) *Clock {
	return &Clock{
		Now: t.UnixMilli(), Zone: t.Location().String(), Date: t.Format(time.DateOnly), Time: t.Format("15:04"),
		Weekday: strings.ToLower(t.Weekday().String()[:3]), Hour: t.Hour(), Minute: t.Minute(),
	}
}

// SetWeather gives views that declared it the weather, nil while there is none.
func (s *Service) SetWeather(f func(ctx context.Context) any) { s.weather.Store(&f) }

// SetLocation tells the time zone of the server.
func (s *Service) SetLocation(f func(ctx context.Context) *time.Location) { s.zone.Store(&f) }

func (s *Service) location(ctx context.Context) *time.Location {
	if f := s.zone.Load(); f != nil {
		return (*f)(ctx)
	}
	return time.Local
}

var (
	markdownEscapes = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
	markdownMarks   = regexp.MustCompile("[\\\\`*_\\[\\]<>~|#]")
)

// hideEscaped masks the values that the backslashes of Markdown in a page hid from the mask of the whole answer.
// Its Markdown stays escaped, so nothing that came from the data turns into a link or a heading by being next to a secret.
func hideEscaped(raw json.RawMessage, hide func([]byte) []byte) json.RawMessage {
	var v any
	if !bytes.ContainsRune(raw, '\\') || json.Unmarshal(raw, &v) != nil {
		return raw
	}
	changed := false
	var walk func(v any, markdown bool) any
	walk = func(v any, markdown bool) any {
		switch x := v.(type) {
		case string:
			plain := markdownEscapes.ReplaceAllString(x, "$1")
			if plain == x {
				return x
			}
			if hidden := string(hide([]byte(plain))); hidden != plain {
				changed = true
				if markdown {
					return markdownMarks.ReplaceAllString(hidden, `\$0`)
				}
				return hidden
			}
		case []any:
			for i := range x {
				x[i] = walk(x[i], false)
			}
		case map[string]any:
			for k := range x {
				x[k] = walk(x[k], k == "text" && x["type"] == "text")
			}
		}
		return v
	}
	v = walk(v, false)
	if !changed {
		return raw
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return out
}
