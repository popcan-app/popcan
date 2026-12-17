// Package weather keeps the forecast of the one place the owner picked, for the views of skills that show it.
package weather

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
)

const (
	// Credit has to stand wherever the data is shown (CC BY 4.0).
	Credit = "MET Norway, CC BY 4.0"

	maxHours  = 48
	maxDays   = 9
	maxSeries = 500
)

var ErrAnswer = errors.New("weather: the answer cannot be read")

// Now, Hour and Day hold degrees Celsius, metres per second and millimetres.
type Now struct {
	Temperature   float64 `json:"temperature"`
	Condition     string  `json:"condition"`
	Scene         string  `json:"scene"`
	Humidity      float64 `json:"humidity"`
	Wind          float64 `json:"wind"`
	Clouds        float64 `json:"clouds"`
	Precipitation float64 `json:"precipitation"`
}

type Hour struct {
	At            int64   `json:"at"`
	Temperature   float64 `json:"temperature"`
	Condition     string  `json:"condition"`
	Scene         string  `json:"scene"`
	Precipitation float64 `json:"precipitation"`
}

type Day struct {
	Date          string  `json:"date"`
	Low           float64 `json:"low"`
	High          float64 `json:"high"`
	Condition     string  `json:"condition"`
	Scene         string  `json:"scene"`
	Precipitation float64 `json:"precipitation"`
}

// Weather is what a view gets.
type Weather struct {
	Place     string `json:"place"`
	UpdatedAt int64  `json:"updatedAt"`
	Now       Now    `json:"now"`
	Hours     []Hour `json:"hours"`
	Days      []Day  `json:"days"`
	Credit    string `json:"credit"`
}

type details struct {
	Temperature   *float64 `json:"air_temperature"`
	Humidity      float64  `json:"relative_humidity"`
	Wind          float64  `json:"wind_speed"`
	Clouds        float64  `json:"cloud_area_fraction"`
	Precipitation float64  `json:"precipitation_amount"`
}

type ahead struct {
	Summary struct {
		Symbol string `json:"symbol_code"`
	} `json:"summary"`
	Details details `json:"details"`
}

type entry struct {
	Time time.Time `json:"time"`
	Data struct {
		Instant struct {
			Details details `json:"details"`
		} `json:"instant"`
		Next1  *ahead `json:"next_1_hours"`
		Next6  *ahead `json:"next_6_hours"`
		Next12 *ahead `json:"next_12_hours"`
	} `json:"data"`
}

func (e entry) next() (ahead, int) {
	for _, n := range []struct {
		a     *ahead
		hours int
	}{{e.Data.Next1, 1}, {e.Data.Next6, 6}, {e.Data.Next12, 12}} {
		if n.a != nil && n.a.Summary.Symbol != "" {
			return *n.a, n.hours
		}
	}
	return ahead{}, 0
}

// Forecast is a forecast as its source sent it.
type Forecast struct {
	updated time.Time
	series  []entry
}

// Parse reads an answer of MET Norway's Locationforecast 2.0.
func Parse(body []byte) (Forecast, error) {
	var in struct {
		Properties struct {
			Meta struct {
				Updated time.Time `json:"updated_at"`
			} `json:"meta"`
			Series []entry `json:"timeseries"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return Forecast{}, ErrAnswer
	}
	list := in.Properties.Series
	if len(list) == 0 || len(list) > maxSeries {
		return Forecast{}, ErrAnswer
	}
	for i, e := range list {
		d := e.Data.Instant.Details
		if d.Temperature == nil || math.Abs(*d.Temperature) > 100 || d.Wind < 0 || d.Wind > 200 || d.Humidity < 0 || d.Humidity > 100 || d.Clouds < 0 || d.Clouds > 100 || i > 0 && !e.Time.After(list[i-1].Time) {
			return Forecast{}, ErrAnswer
		}
		if n, _ := e.next(); n.Details.Precipitation < 0 || n.Details.Precipitation > 2000 {
			return Forecast{}, ErrAnswer
		}
	}
	return Forecast{updated: in.Properties.Meta.Updated, series: list}, nil
}

// At is the forecast seen from now, false when it does not reach it.
func (f Forecast) At(now time.Time, place string) (Weather, bool) {
	from := -1
	for i, e := range f.series {
		if !e.Time.After(now) {
			from = i
		}
	}
	if from < 0 || now.Sub(f.series[from].Time) >= 6*time.Hour {
		return Weather{}, false
	}
	cur, ahead := f.series[from], f.series[from:]
	first, span := cur.next()
	d := cur.Data.Instant.Details
	out := Weather{
		Place: place, UpdatedAt: f.updated.UnixMilli(), Hours: []Hour{}, Days: []Day{}, Credit: Credit,
		Now: Now{Temperature: *d.Temperature, Humidity: d.Humidity, Wind: d.Wind, Clouds: d.Clouds},
	}
	out.Now.Condition, out.Now.Scene = condition(first.Summary.Symbol, cur.Time.In(now.Location()))
	if span == 1 {
		out.Now.Precipitation = first.Details.Precipitation
	}
	best := map[string]time.Duration{}
	var rainTo time.Time
	for _, e := range ahead {
		local := e.Time.In(now.Location())
		n, span := e.next()
		temp := *e.Data.Instant.Details.Temperature
		cond, scene := condition(n.Summary.Symbol, local)
		if span == 1 && len(out.Hours) < maxHours {
			out.Hours = append(out.Hours, Hour{At: e.Time.UnixMilli(), Temperature: temp, Condition: cond, Scene: scene, Precipitation: n.Details.Precipitation})
		}
		date := local.Format(time.DateOnly)
		i := slices.IndexFunc(out.Days, func(d Day) bool { return d.Date == date })
		if i < 0 {
			if len(out.Days) == maxDays {
				break
			}
			i = len(out.Days)
			out.Days = append(out.Days, Day{Date: date, Low: temp, High: temp})
		}
		day := &out.Days[i]
		day.Low, day.High = min(day.Low, temp), max(day.High, temp)
		if !e.Time.Before(rainTo) && span > 0 {
			day.Precipitation = math.Round((day.Precipitation+n.Details.Precipitation)*10) / 10
			rainTo = e.Time.Add(time.Duration(span) * time.Hour)
		}
		noon := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, local.Location()).Sub(local).Abs()
		if was, had := best[date]; n.Summary.Symbol != "" && (!had || noon < was) {
			best[date] = noon
			day.Condition, day.Scene = condition(strings.Replace(n.Summary.Symbol, "_night", "_day", 1), time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, local.Location()))
		}
	}
	return out, true
}

// condition turns a symbol code such as lightrainshowers_day into one of a few words and a scene of a widget's picture.
func condition(symbol string, at time.Time) (cond, scene string) {
	name, part, _ := strings.Cut(symbol, "_")
	night := part == "night" || part == "" && (at.Hour() < 6 || at.Hour() >= 21)
	has := func(s string) bool { return strings.Contains(name, s) }
	switch {
	case has("thunder"):
		return "storm", "storm"
	case has("sleet"):
		return "sleet", "snow"
	case has("snow"):
		return "snow", "snow"
	case has("rain"):
		return "rain", "rain"
	case has("fog"):
		return "fog", "fog"
	case name == "clearsky", name == "fair":
		if night {
			return "clear", "night"
		}
		return "clear", "sun"
	case name == "partlycloudy":
		if night {
			return "partly-cloudy", "night"
		}
		return "partly-cloudy", "cloud"
	}
	return "cloudy", "cloud"
}
