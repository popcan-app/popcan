package publish_test

import (
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/publish"
)

func (e *env) answer(address string) (int, http.Header, string) {
	e.t.Helper()
	res := e.ask(http.MethodGet, address, nil)
	b, err := io.ReadAll(res.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return res.StatusCode, res.Header, string(b)
}

func TestEveryLinkThatOpensNothingLooksTheSame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	day := 1
	ended := e.publish("poll", "v1", &publish.SharedLinkInput{Kind: publish.KindSecret, Days: &day}).URL
	taken, err := e.svc.Link(t.Context(), "poll", *readable("taken-back"))
	if err != nil || e.svc.Unlink(t.Context(), "poll", taken.ID) != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(25 * time.Hour)
	code, head, body := e.answer(origin + "/never-there/")
	if code != http.StatusNotFound || !strings.Contains(body, "There is nothing here") || strings.Contains(strings.ToLower(body), "popcan") {
		t.Fatalf("%d %s", code, body)
	}
	for _, link := range []string{ended, ended + "/", taken.URL + "/", origin + "/", origin + "/s/x/", origin + "/p/x/", origin + "/b/x/", origin + "/b/x", origin + "/poll/", origin + "/A!/"} {
		c, h, b := e.answer(link)
		if c != code || b != body || !reflect.DeepEqual(h, head) {
			t.Errorf("%s: %d %v %s", link, c, h, b)
		}
	}
}

func TestOpeningPagesHasALimit(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.now = e.now.Truncate(time.Minute).Add(20 * time.Second)
	e.build("poll", "v1")
	link := e.publish("poll", "v1", readable("poll")).URL + "/"
	for i := 0; ; i++ {
		code, head, body := e.answer(origin + "/guess/")
		if code == http.StatusTooManyRequests {
			if i > publish.OpensPerMinute || head.Get("Retry-After") != "41" || !strings.Contains(body, "A moment, please") {
				t.Fatalf("after %d: %v %s", i, head, body)
			}
			break
		}
		if i > publish.OpensPerMinute {
			t.Fatal("no limit")
		}
	}
	if code, _, _ := e.answer(link); code != http.StatusTooManyRequests {
		t.Errorf("a real link answers %d where an unknown one says 429", code)
	}
	e.now = e.now.Add(time.Minute)
	if code, _, _ := e.answer(link); code != http.StatusOK {
		t.Error(code)
	}
}

func TestWhatCannotBeReadNowIsNotCalledGone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.build("poll", "v1")
	link := e.publish("poll", "v1", readable("poll")).URL + "/"
	if err := e.close(); err != nil {
		t.Fatal(err)
	}
	_, _, unknown := e.answer(origin + "/never-there/")
	if code, _, body := e.answer(link); code != http.StatusServiceUnavailable || body != unknown || !strings.Contains(body, "Not available right now") {
		t.Fatalf("%d %s", code, body)
	}
}
