package attempts_test

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/attempts"
)

var start = time.Unix(1_800_000_000, 0)

func TestSoManyInAWindow(t *testing.T) {
	t.Parallel()
	l := attempts.New(attempts.Limits{Window: time.Minute, Own: 3})
	for i := range 3 {
		if _, wait := l.Add("a", "", start.Add(time.Duration(i)*time.Second)); wait != 0 {
			t.Fatal(i, wait)
		}
	}
	if _, wait := l.Add("a", "", start.Add(10*time.Second)); wait != 50*time.Second {
		t.Error(wait)
	}
	if _, wait := l.Add("b", "", start.Add(10*time.Second)); wait != 0 {
		t.Error("somebody else waits", wait)
	}
	if _, wait := l.Add("a", "", start.Add(time.Minute)); wait != 0 {
		t.Error("after the window", wait)
	}
}

func TestTheSameAttemptCountsOnce(t *testing.T) {
	t.Parallel()
	l := attempts.New(attempts.Limits{Window: time.Minute, Own: 2})
	for range 10 {
		if _, wait := l.Add("a", "old", start); wait != 0 {
			t.Fatal(wait)
		}
	}
	for range 10 {
		a, wait := l.Add("a", "", start)
		if wait != 0 {
			t.Fatal(wait)
		}
		l.Name(a, "old")
	}
	if n := l.Len(); n != 1 {
		t.Fatal(n)
	}
	a, _ := l.Add("a", "", start)
	l.Name(a, "new")
	if _, wait := l.Add("a", "old", start); wait == 0 {
		t.Error("two different ones are the limit")
	}
	l.Forget(a)
	l.Forget(a)
	if _, wait := l.Add("a", "third", start); wait != 0 {
		t.Error("one was taken back", wait)
	}
}

func TestANetworkOfOneConnection(t *testing.T) {
	t.Parallel()
	l := attempts.New(attempts.Limits{Window: time.Minute, Own: 2, Near: 5})
	in := 0
	for i := range 50 {
		if _, wait := l.Add(fmt.Sprintf("2001:db8:0:%x::/64", i), "", start); wait == 0 {
			in++
		}
	}
	if in != 5 {
		t.Error(in)
	}
	if _, wait := l.Add("2001:db8:1::/64", "", start); wait != 0 {
		t.Error("another network waits")
	}
}

func TestWhatIsKeptHasABound(t *testing.T) {
	t.Parallel()
	l := attempts.New(attempts.Limits{Window: time.Minute, Own: 2, Keep: 10})
	for i := range 100 {
		if _, wait := l.Add(strconv.Itoa(i), "", start); wait != 0 {
			t.Fatal("strangers stop somebody", i)
		}
	}
	if n := l.Len(); n != 10 {
		t.Error(n)
	}
	all := attempts.New(attempts.Limits{Window: time.Minute, All: 4})
	for i := range 4 {
		all.Add(strconv.Itoa(i), "", start)
	}
	if _, wait := all.Add("last", "", start); wait == 0 {
		t.Error("no limit for all")
	}
}
