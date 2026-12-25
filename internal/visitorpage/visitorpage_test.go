package visitorpage

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTheNotices(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		send   func(http.ResponseWriter)
		status int
		after  string
		says   string
	}{
		"nothing": {Nothing, http.StatusNotFound, "", "There is nothing here"},
		"busy":    {func(w http.ResponseWriter) { Busy(w, 30*time.Second) }, http.StatusTooManyRequests, "31", "A moment, please"},
		"resting": {Resting, http.StatusServiceUnavailable, "60", "Not available right now"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := httptest.NewRecorder()
			c.send(w)
			body := w.Body.String()
			if w.Code != c.status || w.Header().Get("Retry-After") != c.after || !strings.Contains(body, "<h1>"+c.says+"</h1>") {
				t.Fatalf("%d %v %s", w.Code, w.Header(), body)
			}
			if strings.Contains(body, "ZgotmplZ") || strings.Contains(body, "<script") || strings.Contains(strings.ToLower(body), "popcan") {
				t.Fatal(body)
			}
			if w.Header().Get("Content-Security-Policy") != Policy {
				t.Fatal(w.Header())
			}
		})
	}
}

func TestSay(t *testing.T) {
	t.Parallel()
	w := httptest.NewRecorder()
	Say(w, http.StatusForbidden, "<b>Notes</b> is stopped", "Later.", "Open", "/")
	if b := w.Body.String(); w.Code != http.StatusForbidden || !strings.Contains(b, "&lt;b&gt;Notes&lt;/b&gt; is stopped</h1>") || !strings.Contains(b, `<a class="solid" href="/">Open</a>`) {
		t.Fatal(w.Code, b)
	}
	w = httptest.NewRecorder()
	Say(w, http.StatusForbidden, "Notes", "", "", "")
	if strings.Contains(w.Body.String(), "<a ") {
		t.Fatal(w.Body.String())
	}
}
