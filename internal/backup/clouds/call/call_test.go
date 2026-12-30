package call

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

type said struct {
	status int
	after  string
}

func TestWhatIsTriedAgain(t *testing.T) {
	busy, failed, stale, no := said{429, ""}, said{502, ""}, said{401, ""}, said{403, ""}
	for name, c := range map[string]struct {
		says         []said
		once, single bool
		want         error
		asked        int
		waits        []time.Duration
	}{
		"nothing wrong":              {asked: 1},
		"a limit passes":             {says: []said{busy, busy}, asked: 3, waits: []time.Duration{time.Second, 2 * time.Second}},
		"a limit says how long":      {says: []said{{429, "7"}}, asked: 2, waits: []time.Duration{7 * time.Second}},
		"a limit that is too long":   {says: []said{{429, "121"}}, asked: 1, want: engine.ErrLimited},
		"limits that add up":         {says: []said{{429, "100"}, {429, "100"}}, asked: 2, want: engine.ErrLimited, waits: []time.Duration{100 * time.Second}},
		"a server that failed":       {says: []said{failed, failed}, asked: 3, waits: []time.Duration{time.Second, 2 * time.Second}},
		"a server that fails always": {says: []said{failed, failed, failed}, asked: 3, want: engine.ErrPlaceGone, waits: []time.Duration{time.Second, 2 * time.Second}},
		"what may have been done":    {says: []said{failed}, once: true, asked: 1, want: engine.ErrPlaceGone},
		"a limit before it was done": {says: []said{busy}, once: true, asked: 2, waits: []time.Duration{time.Second}},
		"a body that is read once":   {says: []said{busy}, single: true, asked: 1, want: engine.ErrLimited},
		"an access token that ended": {says: []said{stale}, asked: 2},
		"a new one is not taken too": {says: []said{stale, stale}, asked: 2, want: engine.ErrRefused},
		"a no":                       {says: []said{no}, asked: 1, want: engine.ErrFailed},
	} {
		t.Run(name, func(t *testing.T) {
			asked, waits, nots := 0, []time.Duration(nil), []string{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				asked++
				if asked <= len(c.says) {
					w.Header().Set("Retry-After", c.says[asked-1].after)
					w.WriteHeader(c.says[asked-1].status)
				}
			}))
			defer srv.Close()
			call := Caller{
				HTTP: srv.Client(), Once: c.once, Single: c.single,
				Sign: func(_ *http.Request, not string) (string, error) {
					nots = append(nots, not)
					return "token-" + strconv.Itoa(len(nots)), nil
				},
				Judge: func(status int, _ http.Header, _ []byte) (bool, error) {
					return false, map[int]error{429: ErrBusy, 502: ErrAgain, 401: ErrStale, 403: engine.ErrFailed}[status]
				},
				Wait: func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil },
			}
			res, err := call.Do(t.Context(), func(ctx context.Context) (*http.Request, error) {
				return http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
			})
			if err == nil {
				_ = res.Body.Close()
			}
			if !errors.Is(err, c.want) || asked != c.asked || !slices.Equal(waits, c.waits) {
				t.Errorf("%v after %d requests and %v", err, asked, waits)
			}
			if len(c.says) > 0 && c.says[0] == stale && !slices.Equal(nots, []string{"", "token-1"}) {
				t.Errorf("tokens that were not wanted: %q", nots)
			}
		})
	}
}

func TestHowLongAnAnswerAsksToWait(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	for in, want := range map[string]time.Duration{
		"": 0, "3": 3 * time.Second, "0.5": 500 * time.Millisecond, "-1": 0, "soon": 0, "NaN": 0, "1e300": 0,
		now.Add(time.Minute).Format(http.TimeFormat): time.Minute, now.Add(-time.Minute).Format(http.TimeFormat): 0,
	} {
		if got := After(http.Header{"Retry-After": {in}}, now); got != want {
			t.Errorf("%q: %v", in, got)
		}
	}
}
