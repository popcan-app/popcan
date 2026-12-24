package bell_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/bell"
)

func rung(c <-chan struct{}) bool {
	select {
	case _, open := <-c:
		return open
	default:
		return false
	}
}

func ended(c <-chan struct{}) bool {
	select {
	case _, open := <-c:
		return !open
	default:
		return false
	}
}

func TestOnlySoManyPanelsListen(t *testing.T) {
	t.Parallel()
	var b bell.Bell
	var leave func()
	for range bell.MaxListeners {
		_, l, ok := b.Listen("")
		if !ok {
			t.Fatal("refused too early")
		}
		leave = l
	}
	if _, _, ok := b.Listen("other"); ok {
		t.Fatal("no end of listeners")
	}
	leave()
	leave()
	c, _, ok := b.Listen("")
	if !ok {
		t.Fatal("a place is not given back")
	}
	for range 3 {
		b.Ring("")
	}
	if !rung(c) || rung(c) {
		t.Fatal("rings that come together are not heard once")
	}
}

func TestATopicIsHeardAndEndedAlone(t *testing.T) {
	t.Parallel()
	var b bell.Bell
	if b.Heard() {
		t.Fatal("heard by nobody")
	}
	one, leaveOne, _ := b.Listen("one")
	two, leaveTwo, _ := b.Listen("two")
	b.Ring("one")
	if !rung(one) || rung(two) || !b.Heard() {
		t.Fatal("the wrong topic rang")
	}
	b.End("one")
	leaveOne()
	if !ended(one) || ended(two) || !b.Heard() {
		t.Fatal("the wrong topic ended")
	}
	b.Close()
	leaveTwo()
	if !ended(two) || b.Heard() {
		t.Fatal("a closed bell still has listeners")
	}
	if _, _, ok := b.Listen("two"); ok {
		t.Fatal("a stream opened on a server that stops")
	}
}

func TestAStreamSaysOnlyThatSomethingChangedAndEnds(t *testing.T) {
	t.Parallel()
	var b bell.Bell
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.Serve(w, r, "chat", 300*time.Millisecond)
	}))
	defer srv.Close()
	res, err := srv.Client().Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b.Ring("chat")
	all, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.Header.Get("Content-Type") != "text/event-stream" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatal(res.Header)
	}
	if s := string(all); s != "retry: 2000\n\nevent: changed\ndata: 1\n\n" || strings.Contains(s, "chat") {
		t.Fatalf("%q", s)
	}
}
