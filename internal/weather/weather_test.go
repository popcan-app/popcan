package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store"
)

func body(from time.Time, hours int, symbol string) string {
	var list []string
	for i := range hours {
		list = append(list, fmt.Sprintf(`{"time":%q,"data":{"instant":{"details":{"air_temperature":%d,"relative_humidity":60,"wind_speed":3.5,"cloud_area_fraction":40}},"next_1_hours":{"summary":{"symbol_code":%q},"details":{"precipitation_amount":0.2}}}}`, from.Add(time.Duration(i)*time.Hour).Format(time.RFC3339), i%24, symbol))
	}
	return `{"type":"Feature","properties":{"meta":{"updated_at":` + fmt.Sprintf("%q", from.Format(time.RFC3339)) + `},"timeseries":[` + strings.Join(list, ",") + `]}}`
}

var day = time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)

func TestForecast(t *testing.T) {
	f, err := Parse([]byte(body(day, 60, "lightrainshowers_day")))
	if err != nil {
		t.Fatal(err)
	}
	w, ok := f.At(day.Add(13*time.Hour+20*time.Minute), "Vienna")
	if !ok || w.Place != "Vienna" || w.Now.Temperature != 13 || w.Now.Condition != "rain" || w.Now.Scene != "rain" || w.Credit != Credit {
		t.Fatalf("%+v", w)
	}
	if len(w.Hours) != 47 || w.Hours[0].At != day.Add(13*time.Hour).UnixMilli() {
		t.Fatalf("%d hours from %d", len(w.Hours), w.Hours[0].At)
	}
	if len(w.Days) != 3 || w.Days[1].Low != 0 || w.Days[1].High != 23 || w.Days[1].Precipitation != 4.8 || w.Days[0].Date != "2027-01-15" {
		t.Fatalf("%+v", w.Days)
	}
	if _, ok := f.At(day.Add(-time.Hour), ""); ok {
		t.Fatal("a forecast that has not begun")
	}
	if _, ok := f.At(day.Add(90*time.Hour), ""); ok {
		t.Fatal("a forecast that is over")
	}
}

func TestCondition(t *testing.T) {
	noon, night := day.Add(12*time.Hour), day.Add(23*time.Hour)
	for symbol, want := range map[string]string{
		"clearsky_day": "clear/sun", "fair_night": "clear/night", "partlycloudy_day": "partly-cloudy/cloud", "cloudy": "cloudy/cloud", "fog": "fog/fog",
		"heavyrainandthunder": "storm/storm", "lightsleet": "sleet/snow", "snowshowers_polartwilight": "snow/snow", "": "cloudy/cloud", "new": "cloudy/cloud",
	} {
		c, s := condition(symbol, noon)
		if c+"/"+s != want {
			t.Errorf("%s: %s/%s, want %s", symbol, c, s, want)
		}
	}
	if _, s := condition("clearsky", night); s != "night" {
		t.Error("a symbol without a part of the day goes by the hour")
	}
}

func TestPosition(t *testing.T) {
	for v, ok := range map[string]bool{"": true, "48.21,16.37": true, "-33,151.2": true, "48.2100,16.37": false, "91,0": false, "0,181": false, "48.21": false, "a,b": false, "NaN,0": false, "1e1,0": false, "48.,1": false, "48.21,16.37,1": false} {
		if (CheckPosition(v) == nil) != ok {
			t.Errorf("%q", v)
		}
	}
	if CheckName("Vienna") != nil || CheckName("a\nb") == nil || CheckName(strings.Repeat("x", MaxPlace+1)) == nil {
		t.Error("names")
	}
}

type env struct {
	*Service
	now    time.Time
	place  Place
	wanted bool
	asked  []*http.Request
	answer http.HandlerFunc
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{now: day.Add(10 * time.Hour), place: Place{Name: "Vienna", At: "48.21,16.37"}, wanted: true}
	e.answer = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Last-Modified", "Fri, 15 Jan 2027 10:00:00 GMT")
		w.Header().Set("Expires", e.now.Add(40*time.Minute).UTC().Format(http.TimeFormat))
		_, _ = w.Write([]byte(body(day, 60, "cloudy")))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.asked = append(e.asked, r)
		e.answer(w, r)
	}))
	t.Cleanup(srv.Close)
	e.Service = e.service(st, srv.URL)
	return e
}

func (e *env) service(st *store.Store, source string) *Service {
	return New(Deps{
		Q: st.Q, Place: func(context.Context) Place { return e.place }, Zone: func(context.Context) *time.Location { return time.UTC },
		Wanted: func() bool { return e.wanted }, Now: func() time.Time { return e.now }, Source: source,
	})
}

func TestAsksOnlyWhenItMay(t *testing.T) {
	e := newEnv(t)
	e.place = Place{}
	if e.Tick(t.Context()) || e.Version(t.Context()) != "" {
		t.Fatal("asked without a place")
	}
	e.place, e.wanted = Place{Name: "Vienna", At: "48.21,16.37"}, false
	if e.Tick(t.Context()) || len(e.asked) != 0 {
		t.Fatal("asked with nothing in use")
	}
	e.wanted = true
	if _, ok := e.Get(t.Context()); ok || e.Version(t.Context()) != "-" {
		t.Fatal("weather from nowhere")
	}
	if !e.Tick(t.Context()) || len(e.asked) != 1 {
		t.Fatal("did not ask")
	}
	r := e.asked[0]
	if r.URL.RawQuery != "lat=48.21&lon=16.37" || r.UserAgent() != agent || r.Header.Get("Cookie") != "" {
		t.Fatalf("%s %s", r.URL, r.UserAgent())
	}
	w, ok := e.Get(t.Context())
	if !ok || w.Now.Temperature != 10 {
		t.Fatalf("%+v", w)
	}
	v := e.Version(t.Context())
	e.now = e.now.Add(39 * time.Minute)
	if e.Tick(t.Context()) || e.Version(t.Context()) != v {
		t.Fatal("asked before the answer expired")
	}
	e.now = e.now.Add(7 * time.Minute)
	e.answer = func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-Modified-Since") != "Fri, 15 Jan 2027 10:00:00 GMT" {
			t.Error("did not say what it has")
		}
		w.WriteHeader(http.StatusNotModified)
	}
	if !e.Tick(t.Context()) || len(e.asked) != 2 {
		t.Fatal("did not ask again")
	}
	if _, ok := e.Get(t.Context()); !ok {
		t.Fatal("lost what it had")
	}
	if e.now = e.now.Add(29 * time.Minute); e.Tick(t.Context()) {
		t.Fatal("asked sooner than half an hour after the last time")
	}
}

func TestFailuresWaitLongerAndKeepTheForecast(t *testing.T) {
	e := newEnv(t)
	e.Tick(t.Context())
	e.now = e.now.Add(time.Hour)
	e.answer = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }
	e.Tick(t.Context())
	if _, ok := e.Get(t.Context()); !ok {
		t.Fatal("one failure took the forecast")
	}
	n := len(e.asked)
	for range 60 {
		e.now = e.now.Add(time.Minute)
		e.Tick(t.Context())
	}
	if got := len(e.asked) - n; got < 1 || got > 3 {
		t.Fatalf("%d requests in an hour of failures", got)
	}
	e.answer = func(w http.ResponseWriter, _ *http.Request) {
		http.Redirect(w, &http.Request{}, "http://example.com/", http.StatusFound)
	}
	e.now = e.now.Add(7 * time.Hour)
	n = len(e.asked)
	if e.Tick(t.Context()); len(e.asked) != n+1 {
		t.Fatal("followed a redirect")
	}
}

func TestAnotherPlaceStartsAnew(t *testing.T) {
	e := newEnv(t)
	e.Tick(t.Context())
	e.place = Place{Name: "Graz", At: "47.07,15.44"}
	if _, ok := e.Get(t.Context()); ok {
		t.Fatal("the weather of another place")
	}
	if !e.Tick(t.Context()) || len(e.asked) != 2 {
		t.Fatal("did not ask for the new place")
	}
	if _, err := e.Q.GetWeather(t.Context(), "48.21,16.37"); err == nil {
		t.Fatal("the old place is still stored")
	}
}

func TestSurvivesARestart(t *testing.T) {
	e := newEnv(t)
	e.Tick(t.Context())
	again := New(e.Deps)
	if _, ok := again.Get(t.Context()); !ok || again.Tick(t.Context()) {
		t.Fatal("asked again after a restart")
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(body(day, 3, "cloudy")))
	f.Add([]byte(`{"properties":{"timeseries":[{"time":"2027-01-15T00:00:00Z","data":{"instant":{"details":{"air_temperature":1}},"next_6_hours":{"summary":{"symbol_code":"x"}}}}]}}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		fc, err := Parse(raw)
		if err != nil {
			return
		}
		if len(fc.series) == 0 {
			return
		}
		w, ok := fc.At(fc.series[0].Time, "x")
		if !ok {
			t.Fatal("not its own first hour")
		}
		if len(w.Hours) > maxHours || len(w.Days) > maxDays || len(w.Days) == 0 {
			t.Fatal("caps")
		}
		if _, err := json.Marshal(w); err != nil {
			t.Fatal(err)
		}
	})
}
