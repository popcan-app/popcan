package weather

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	// Source is the only address the weather is asked from.
	Source = "https://api.met.no/weatherapi/locationforecast/2.0/compact"

	agent     = "Popcan https://popcan.app"
	maxBody   = 2 << 20
	timeout   = 20 * time.Second
	atLeast   = 30 * time.Minute
	atMost    = 6 * time.Hour
	spread    = 5 * time.Minute
	firstWait = 10 * time.Minute
	// MaxPlace is the longest name of a place.
	MaxPlace = 60
)

// Place is where the weather is asked for. The zero Place means that the weather is off.
type Place struct {
	Name string
	// At are the coordinates, rounded to two decimals: about a kilometre.
	At string
}

// CheckPosition refuses what is not a latitude and a longitude with at most two decimals.
func CheckPosition(v string) error {
	if v == "" {
		return nil
	}
	lat, lon, ok := strings.Cut(v, ",")
	if ok && coordinate(lat, 90) && coordinate(lon, 180) {
		return nil
	}
	return errors.New("a latitude and a longitude with at most two decimals, such as 48.21,16.37")
}

func CheckName(v string) error {
	if v != textcap.Line(v, MaxPlace) {
		return fmt.Errorf("a name of at most %d characters", MaxPlace)
	}
	return nil
}

func coordinate(s string, most float64) bool {
	_, frac, dot := strings.Cut(s, ".")
	if dot && (frac == "" || len(frac) > 2) || strings.Trim(s, "-0123456789.") != "" {
		return false
	}
	n, err := strconv.ParseFloat(s, 64)
	return err == nil && math.Abs(n) <= most
}

type Deps struct {
	Q     *db.Queries
	Place func(ctx context.Context) Place
	Zone  func(ctx context.Context) *time.Location
	// Wanted says whether something that shows the weather is in use. Without it nothing is asked.
	Wanted func() bool
	Now    func() time.Time
	Log    *slog.Logger
	Client *http.Client
	Source string
}

type Service struct {
	Deps

	mu    sync.Mutex
	at    string
	body  Forecast
	have  bool
	mark  string
	next  time.Time
	fails int
}

func New(d Deps) *Service {
	if d.Client == nil {
		d.Client = &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	if d.Source == "" {
		d.Source = Source
	}
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.Zone == nil {
		d.Zone = func(context.Context) *time.Location { return time.Local }
	}
	return &Service{Deps: d}
}

// Get is the weather now, false while it is off, was not asked yet or is too old to show.
func (s *Service) Get(ctx context.Context) (Weather, bool) {
	p := s.Place(ctx)
	if p.At == "" {
		return Weather{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load(ctx, p.At)
	if !s.have {
		return Weather{}, false
	}
	return s.body.At(s.Now().In(s.Zone(ctx)), p.Name)
}

// Version changes when what Get answers does: with a new forecast, and with the hour.
func (s *Service) Version(ctx context.Context) string {
	p := s.Place(ctx)
	if p.At == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load(ctx, p.At)
	now := s.Now()
	if _, ok := s.body.At(now, ""); !s.have || !ok {
		return "-"
	}
	sum := sha256.Sum256([]byte(p.Name + "\x00" + p.At + "\x00" + s.mark + "\x00" + strconv.FormatInt(now.Unix()/3600, 10)))
	return hex.EncodeToString(sum[:6])
}

// load takes the forecast of the place from the store once.
func (s *Service) load(ctx context.Context, at string) {
	if s.at == at {
		return
	}
	row, err := s.Q.GetWeather(ctx, at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return
	}
	s.at, s.have, s.mark, s.next, s.fails, s.body = at, false, "", time.Time{}, 0, Forecast{}
	if err != nil {
		return
	}
	if f, err := Parse([]byte(row.Body)); err == nil {
		s.body, s.have, s.mark = f, true, strconv.FormatInt(row.FetchedAt, 10)
		s.next = time.Unix(row.ExpiresAt, 0)
	}
}

// Run asks when something in use shows the weather and the last answer is over.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick asks once if it is time to, and says whether it did.
func (s *Service) Tick(ctx context.Context) bool {
	p := s.Place(ctx)
	if p.At == "" || s.Wanted != nil && !s.Wanted() {
		return false
	}
	s.mu.Lock()
	s.load(ctx, p.At)
	if s.at != p.At || s.Now().Before(s.next) {
		s.mu.Unlock()
		return false
	}
	// Nothing asks twice at once, also when this request hangs.
	s.next = s.Now().Add(firstWait)
	s.mu.Unlock()
	if err := s.fetch(ctx, p.At); err != nil && ctx.Err() == nil {
		s.Log.Warn("the weather could not be asked for", "err", err)
	}
	return true
}

type answer struct {
	body     []byte
	modified string
	until    time.Time
	same     bool
}

func (s *Service) fetch(ctx context.Context, at string) error {
	row, err := s.Q.GetWeather(ctx, at)
	if err != nil {
		row = db.WeatherCache{}
	}
	a, err := s.ask(ctx, at, row.Modified)
	now := s.Now()
	var f Forecast
	if err == nil {
		if a.same {
			a.body, a.modified = []byte(row.Body), row.Modified
		}
		f, err = Parse(a.body)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at != at {
		return nil
	}
	if err != nil {
		s.fails++
		wait := min(firstWait<<min(s.fails-1, 6), atMost)
		s.next = later(now.Add(wait), a.until)
		return err
	}
	// #nosec G404 -- it only spreads the load of many servers.
	s.next = later(now.Add(atLeast), a.until).Add(rand.N(spread))
	s.fails, s.body, s.have, s.mark = 0, f, true, strconv.FormatInt(now.Unix(), 10)
	if err := s.Q.PutWeather(ctx, db.PutWeatherParams{Place: at, Body: string(a.body), Modified: a.modified, FetchedAt: now.Unix(), ExpiresAt: s.next.Unix()}); err != nil {
		return err
	}
	return s.Q.DropOtherWeather(ctx, at)
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func (s *Service) ask(ctx context.Context, at, modified string) (answer, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	lat, lon, _ := strings.Cut(at, ",")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.Source+"?"+url.Values{"lat": {lat}, "lon": {lon}}.Encode(), nil)
	if err != nil {
		return answer{}, err
	}
	req.Header.Set("User-Agent", agent)
	if modified != "" {
		req.Header.Set("If-Modified-Since", modified)
	}
	res, err := s.Client.Do(req)
	if err != nil {
		return answer{}, errors.New("no answer")
	}
	defer func() { _ = res.Body.Close() }()
	a := answer{modified: textcap.Line(res.Header.Get("Last-Modified"), 64), until: s.until(res.Header)}
	switch res.StatusCode {
	case http.StatusOK, http.StatusNonAuthoritativeInfo:
	case http.StatusNotModified:
		a.same = modified != ""
		if a.same {
			return a, nil
		}
		return a, ErrAnswer
	default:
		return a, fmt.Errorf("status %d", res.StatusCode)
	}
	a.body, err = io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(a.body) > maxBody {
		return a, ErrAnswer
	}
	return a, nil
}

// until is the time before which the source wants no other request, at most a few hours away.
func (s *Service) until(h http.Header) time.Time {
	now := s.Now()
	var out time.Time
	if t, err := http.ParseTime(h.Get("Expires")); err == nil {
		out = t
	}
	if n, err := strconv.Atoi(h.Get("Retry-After")); err == nil && n > 0 {
		out = later(out, now.Add(time.Duration(min(n, int(atMost/time.Second)))*time.Second))
	}
	if out.After(now.Add(atMost)) {
		return now.Add(atMost)
	}
	return out
}
