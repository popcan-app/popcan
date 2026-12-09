package deviceapi

import (
	"context"
	"encoding/json"
	"slices"
)

const (
	FeatureLogs     = "logs"
	MaxLogEntries   = 5000
	DefaultLogLimit = 500
	maxLogTags      = 32
	maxLogTag       = 128
	maxLogMessage   = 4096
)

var (
	logLevels  = []string{"V", "D", "I", "W", "E", "F"}
	logBuffers = []string{"main", "radio", "system", "crash", "kernel"}
)

type LogQuery struct {
	Package string   `json:"package,omitempty"`
	UID     *int     `json:"uid,omitempty"`
	PID     *int     `json:"pid,omitempty"`
	Since   int64    `json:"since,omitempty"`
	Max     int      `json:"max,omitempty"`
	Level   string   `json:"level,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	Buffers []string `json:"buffers,omitempty"`
}

type LogEntry struct {
	Time    int64  `json:"time"`
	PID     int    `json:"pid"`
	TID     int    `json:"tid"`
	UID     int    `json:"uid"`
	Level   string `json:"level"`
	Tag     string `json:"tag"`
	Message string `json:"message"`
	Buffer  string `json:"buffer"`
}

type Logs struct {
	Entries   []LogEntry `json:"entries"`
	Truncated bool       `json:"truncated"`
}

func (q LogQuery) Validate() error {
	if len(q.Package) > 255 || hasControl(q.Package) || q.Since < 0 || q.Max < 0 || q.Max > MaxLogEntries || len(q.Tags) > maxLogTags {
		return ErrInvalid
	}
	if (q.UID != nil && *q.UID < 0) || (q.PID != nil && *q.PID <= 0) {
		return ErrInvalid
	}
	if q.Level != "" && !slices.Contains(logLevels, q.Level) {
		return ErrInvalid
	}
	for _, t := range q.Tags {
		if t == "" || len(t) > maxLogTag || hasControl(t) {
			return ErrInvalid
		}
	}
	for _, b := range q.Buffers {
		if !slices.Contains(logBuffers, b) {
			return ErrInvalid
		}
	}
	return nil
}

func (c *Client) LogsRead(ctx context.Context, q LogQuery) (Logs, error) {
	if err := q.Validate(); err != nil {
		return Logs{Entries: []LogEntry{}}, err
	}
	if q.Max == 0 {
		q.Max = DefaultLogLimit
	}
	var raw json.RawMessage
	if err := c.Call(ctx, "logs.read", q, &raw); err != nil {
		return Logs{Entries: []LogEntry{}}, err
	}
	return DecodeLogs(raw, q.Max)
}

func DecodeLogs(raw []byte, limit int) (Logs, error) {
	var out Logs
	if len(raw) > DefaultMaxLine || json.Unmarshal(raw, &out) != nil {
		return Logs{Entries: []LogEntry{}}, ErrProtocol
	}
	if limit <= 0 || limit > MaxLogEntries {
		limit = MaxLogEntries
	}
	if len(out.Entries) > limit {
		out.Entries = out.Entries[len(out.Entries)-limit:]
		out.Truncated = true
	}
	out.Entries = capSlice(out.Entries, limit)
	for i := range out.Entries {
		e := &out.Entries[i]
		if !slices.Contains(logLevels, e.Level) {
			e.Level = "?"
		}
		if !slices.Contains(logBuffers, e.Buffer) {
			e.Buffer = ""
		}
		e.Tag = truncate(e.Tag, maxLogTag)
		e.Message = truncate(e.Message, maxLogMessage)
	}
	return out, nil
}
