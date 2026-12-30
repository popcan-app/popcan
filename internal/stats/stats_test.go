package stats_test

import (
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/contracts/contractstest"
	"github.com/popcan-app/contracts/ingest"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/stats"
)

func open(t *testing.T, path string, o stats.Options) *stats.Service {
	t.Helper()
	if o.Now == nil {
		o.Now = contractstest.Epoch
	}
	s, err := stats.Open(t.Context(), path, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestAServerBeginsWithStatisticsOnAndADayOfSilence(t *testing.T) {
	path := filepath.Join(t.TempDir(), stats.File)
	first := open(t, path, stats.Options{})
	want := stats.StatsStatus{On: true, FirstAt: contractstest.Epoch().Add(24 * time.Hour).Unix()}
	if st, err := first.Status(t.Context()); err != nil || st != want {
		t.Fatalf("%+v %v", st, err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	again := open(t, path, stats.Options{Now: func() time.Time { return contractstest.Epoch().Add(time.Hour) }})
	if st, err := again.Status(t.Context()); err != nil || st != want {
		t.Fatalf("a restart began anew: %+v %v", st, err)
	}
	if err := again.Forget(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st, err := again.Status(t.Context()); err != nil || st.FirstAt != want.FirstAt+3600 {
		t.Fatalf("a reset did not begin anew: %+v %v", st, err)
	}
}

func TestWhoeverStartsTheServerCanTurnStatisticsOff(t *testing.T) {
	for _, why := range []string{stats.OffServer, stats.OffLink} {
		if st, err := open(t, ":memory:", stats.Options{Off: why}).Status(t.Context()); err != nil || st.On || st.Off != why {
			t.Fatalf("%+v %v", st, err)
		}
	}
}

func TestANilServiceDoesNothing(t *testing.T) {
	var s *stats.Service
	s.Mark(stats.AgentDay)
	s.Add(stats.TasksRuns, 1)
	s.Highest(stats.PhoneApps, 1)
	s.Tokens("claude", "x", 1)
	s.PhoneFault("host")
	s.AgentFault("key-refused")
	s.Opened("achievements", true)
	s.SendSoon()
	s.Run(t.Context())
	for _, err := range []error{s.Turn(t.Context()), s.Flush(t.Context()), s.Renew(t.Context())} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{s.Switch(t.Context(), true), s.Erase(t.Context())} {
		if !errors.Is(err, stats.ErrGone) {
			t.Fatal(err)
		}
	}
	if err := s.Forget(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Status(t.Context()); err == nil {
		t.Fatal("a status without a file")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyTheOwnerReachesTheStatistics(t *testing.T) {
	e := apitest.New(t)
	stats.Register(e.API, open(t, ":memory:", stats.Options{}), api.OwnerOnly)
	e.Start()
	e.Owner()
	calls := []struct {
		method, path, body string
		want               int
	}{
		{http.MethodGet, "/api/v1/stats", "", http.StatusOK},
		{http.MethodPut, "/api/v1/stats", `{"on":false}`, http.StatusOK},
		{http.MethodGet, "/api/v1/stats/sent", "", http.StatusOK},
		{http.MethodPost, "/api/v1/stats/erase", "", http.StatusConflict},
		{http.MethodPost, "/api/v1/stats/opened", `{"section":"home","wide":true}`, http.StatusNoContent},
	}
	for _, c := range calls {
		if code, body := e.Do(c.method, c.path, c.body); code != c.want {
			t.Errorf("%s %s: %d %s", c.method, c.path, code, body)
		}
	}
	for _, section := range ingest.Sections() {
		if code, body := e.Do(http.MethodPost, "/api/v1/stats/opened", `{"section":"`+section+`","wide":false}`); code != http.StatusNoContent {
			t.Errorf("%s: %d %s", section, code, body)
		}
	}
	if code, _ := e.Do(http.MethodPost, "/api/v1/stats/opened", `{"section":"diary","wide":false}`); code != http.StatusUnprocessableEntity {
		t.Errorf("a section nobody listed: %d", code)
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "cli", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	for _, c := range calls {
		if code, _ := e.Do(c.method, c.path, c.body); code != http.StatusForbidden {
			t.Errorf("a token reaches %s %s: %d", c.method, c.path, code)
		}
	}
}

func TestEveryKeyOfTheContractHasAPlace(t *testing.T) {
	flags, counts, gauges := stats.KeyNames()
	got := slices.Concat(flags, counts, gauges)
	for _, name := range got {
		if _, ok := ingest.Lookup(name); !ok {
			t.Errorf("%q is not in the contract", name)
		}
	}
	for _, k := range ingest.Keys() {
		family := slices.ContainsFunc([]string{"section.", "panel.", "fail.phone.", "fail.agent.", "agent.tokens."}, func(p string) bool { return strings.HasPrefix(k.Name, p) })
		if family == slices.Contains(got, k.Name) {
			t.Errorf("%s stands in %v places", k.Name, got)
		}
	}
	for kind, names := range map[ingest.Kind][]string{ingest.Flag: flags, ingest.Counter: counts, ingest.Gauge: gauges} {
		for _, name := range names {
			if k, _ := ingest.Lookup(name); k.Kind != kind {
				t.Errorf("%s is a %s", name, k.Kind)
			}
		}
	}
}
