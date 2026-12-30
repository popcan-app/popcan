package takes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"time"
)

const (
	MaxBytes = 512 << 10
	maxCalls = 5000
	maxNow   = 1000
)

var (
	refText  = regexp.MustCompile(`^[A-Za-z0-9][\w.-]*#[A-Za-z_$][\w$]*$`)
	callText = regexp.MustCompile(`^[a-z]\w{0,40}\.[a-z]\w{0,40}$`)
)

// Parse reads a take strictly: whatever it does not know is refused.
func Parse(b []byte) (Take, error) {
	if len(b) > MaxBytes {
		return Take{}, fmt.Errorf("%w: at most %d KiB", ErrTake, MaxBytes>>10)
	}
	var t Take
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&t); err != nil {
		return Take{}, fmt.Errorf("%w: %w", ErrTake, err)
	}
	if _, err := d.Token(); err != io.EOF {
		return Take{}, fmt.Errorf("%w: something follows it", ErrTake)
	}
	if t.Format != Format {
		return Take{}, fmt.Errorf("%w: format %d needs a newer Popcan", ErrTake, t.Format)
	}
	if !refText.MatchString(t.Ref) {
		return Take{}, fmt.Errorf("%w: ref is not a function like my-app#list", ErrTake)
	}
	if _, err := time.Parse(time.DateOnly, t.On); err != nil {
		return Take{}, fmt.Errorf("%w: on is not a day like 2026-01-31", ErrTake)
	}
	if t.StoppedBefore != "" && !callText.MatchString(t.StoppedBefore) {
		return Take{}, fmt.Errorf("%w: stoppedBefore is no call like http.fetch", ErrTake)
	}
	if t.App != nil && (t.App.Version == "" || t.App.Code <= 0) {
		return Take{}, fmt.Errorf("%w: app needs version and code", ErrTake)
	}
	if len(t.Calls) > maxCalls || len(t.Now) > maxNow {
		return Take{}, fmt.Errorf("%w: too many calls", ErrTake)
	}
	var params map[string]json.RawMessage
	if len(t.Params) > 0 && json.Unmarshal(t.Params, &params) != nil || len(t.Settings) > 0 && json.Unmarshal(t.Settings, &params) != nil {
		return Take{}, fmt.Errorf("%w: params and settings are objects", ErrTake)
	}
	for i, c := range t.Calls {
		var args []json.RawMessage
		switch {
		case c.Kind != kindCall && c.Kind != kindCheck && c.Kind != kindSkip || c.Name == "":
			return Take{}, fmt.Errorf("%w: call %d has no kind or name", ErrTake, i+1)
		case len(c.Args) > 0 && (c.Kind != kindCall || json.Unmarshal(c.Args, &args) != nil):
			return Take{}, fmt.Errorf("%w: call %d has no list of arguments", ErrTake, i+1)
		}
	}
	return t, nil
}
