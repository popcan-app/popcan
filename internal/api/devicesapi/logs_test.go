package devicesapi

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func withLogs(e *env, entries []deviceapi.LogEntry, features ...string) {
	e.p.SetInitial(func() deviceapitest.State {
		s := deviceapitest.Default()
		s.Features = append(s.Features, features...)
		s.Logs = entries
		return s
	})
}

func sampleLogs() []deviceapi.LogEntry {
	return []deviceapi.LogEntry{
		{Time: 1765263600000, PID: 410, TID: 410, UID: 1000, Level: "I", Tag: "ActivityManager", Message: "Start proc", Buffer: "system"},
		{Time: 1765263601000, PID: 4211, TID: 4230, UID: 10071, Level: "D", Tag: "notes", Message: "opened", Buffer: "main"},
		{Time: 1765263602000, PID: 4211, TID: 4230, UID: 10071, Level: "E", Tag: "notes", Message: "\u202eevil\x1b[31m <script>", Buffer: "main"},
		{Time: 1765263603000, PID: 5120, TID: 5120, UID: 10112, Level: "W", Tag: "chromium", Message: strings.Repeat("x", 10000), Buffer: "main"},
		{Time: 1765263604000, PID: 1, TID: 1, UID: 0, Level: "F", Tag: "kernel", Message: "panic", Buffer: "kernel"},
	}
}

func TestLogs(t *testing.T) {
	e := newEnv(t)
	withLogs(e, sampleLogs(), deviceapi.FeatureLogs)
	id := e.running()
	e.connected(id)
	base := "/api/v1/devices/" + id + "/logs"
	for _, c := range []struct {
		name  string
		query url.Values
		want  []string
		trunc bool
	}{
		{"default buffers", nil, []string{"ActivityManager", "notes", "notes", "chromium"}, false},
		{"package", url.Values{"package": {"com.example.notes"}}, []string{"notes", "notes"}, false},
		{"level", url.Values{"level": {"W"}}, []string{"notes", "chromium"}, false},
		{"tags", url.Values{"tags": {"chromium", "ActivityManager"}}, []string{"ActivityManager", "chromium"}, false},
		{"kernel buffer", url.Values{"buffers": {"kernel", "crash"}}, []string{"kernel"}, false},
		{"since", url.Values{"since": {"1765263602000"}}, []string{"notes", "chromium"}, false},
		{"max keeps the newest", url.Values{"max": {"1"}}, []string{"chromium"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got deviceapi.Logs
			e.json(http.MethodGet, base+"?"+c.query.Encode(), "", http.StatusOK, &got)
			var tags []string
			for _, x := range got.Entries {
				tags = append(tags, x.Tag)
				if len(x.Message) > 4096 {
					t.Fatalf("message not capped: %d", len(x.Message))
				}
			}
			if strings.Join(tags, ",") != strings.Join(c.want, ",") || got.Truncated != c.trunc {
				t.Fatalf("%v truncated=%v", tags, got.Truncated)
			}
		})
	}
	for _, q := range []string{"level=X", "max=0", "max=5001", "since=-1", "package=..", "buffers=events", "tags=" + url.QueryEscape("a\nb"), "package=" + strings.Repeat("a.", 200)} {
		code, body := e.Do(http.MethodGet, base+"?"+q, "")
		if code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", q, code, body)
		}
	}
	e.json(http.MethodGet, base+"?package=com.example.missing", "", http.StatusNotFound, nil)
	e.json(http.MethodGet, "/api/v1/devices/dnosuch/logs", "", http.StatusNotFound, nil)
}

func TestLogsWithoutFeature(t *testing.T) {
	e := newEnv(t)
	withLogs(e, sampleLogs())
	id := e.running()
	e.connected(id)
	e.json(http.MethodGet, "/api/v1/devices/"+id+"/logs", "", http.StatusNotImplemented, nil)
}

func TestLogsStopped(t *testing.T) {
	e := newEnv(t)
	id := e.running()
	e.json(http.MethodPost, "/api/v1/devices/"+id+"/stop", "", http.StatusOK, nil)
	e.json(http.MethodGet, "/api/v1/devices/"+id+"/logs", "", http.StatusConflict, nil)
}
