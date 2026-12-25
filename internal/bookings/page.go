package bookings

import (
	"errors"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/ical"
	"github.com/popcan-app/popcan/internal/visitorpage"
)

// Root is the first part of the address of a booking's page. No readable link of a page has one letter.
const Root = "b"

const (
	file   = "booking.ics"
	cancel = "cancel"
	// maker stands in the calendar file, which must not say what runs the page.
	maker = "-//Booking//EN"
)

var page = template.Must(template.New("booking").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Heading}}</title>
<style>{{.Style}}
main { display: grid; grid-template-columns: auto minmax(0, 1fr); align-content: start; align-items: start; gap: 2.5rem 5rem; max-width: 50rem; margin: 0 auto; padding: 26vh 1.5rem 4rem }
.leaf { display: grid; justify-items: center; gap: .75rem; color: var(--soft); font-weight: 500 }
.day { position: relative; font-size: 15rem; line-height: .78; font-weight: 600; letter-spacing: -.05em; padding-right: .05em; color: var(--fg) }
.waiting .day { color: var(--bg); -webkit-text-stroke: 3px var(--fg); paint-order: stroke fill }
.off .day { color: var(--pale) }
.struck .day::after { content: ""; position: absolute; inset: 45% -.75rem auto; height: 3px; background: var(--fg); transform: rotate(-38deg) }
.words { display: grid; gap: 1.5rem; min-width: 0 }
h1 { margin-top: .5rem }
.when { border: solid var(--line); border-width: 1px 0; padding: 1rem 0; font-size: 1.15rem; line-height: 1.4; font-variant-numeric: tabular-nums }
.when time, .when span { display: block }
.when time { font-weight: 500 }
.text { display: grid; gap: .75rem }
.act { display: flex; flex-wrap: wrap; align-items: center; gap: .5rem }
.act .quiet:first-child { margin-left: -1.25rem }
form { display: contents }
@media (max-width: 47rem) {
  main { grid-template-columns: minmax(0, 1fr); gap: 2.25rem; padding: 3.5rem 1.5rem 3rem }
  .leaf { justify-items: start; gap: .25rem }
  .leaf span:last-child { display: none }
  .day { font-size: 8.5rem }
  .act { display: grid }
  .act .quiet:first-child { justify-self: start }
}
</style>
</head>
<body><main>
<div class="leaf {{.Look}}" aria-hidden="true"><span>{{.Month}}</span><span class="day">{{.Day}}</span><span>{{.Weekday}}</span></div>
<div class="words">
<header><p class="soft">Your booking</p><h1>{{.Heading}}</h1></header>
<p class="when"><time datetime="{{.ISO}}">{{.Date}}</time><span class="soft">{{.Hours}}</span><span class="soft">{{.Title}}</span></p>
{{if .Asks}}<p class="soft">The time becomes free for others. You cannot undo this, but you can book again if it is still free.</p>
<div class="act"><form method="post" action="cancel"><button class="solid">Yes, cancel it</button></form><a class="quiet" href="./">Keep it</a></div>
{{else}}<div class="text" role="status"><p>{{.Text}}</p>{{with .More}}<p class="soft">{{.}}</p>{{end}}</div>
{{if or .File .Cancel}}<div class="act">{{if .File}}<a class="{{if .Cancel}}solid{{else}}quiet{{end}}" href="{{.File}}" download>Add to calendar</a>{{end}}{{if .Cancel}}<a class="quiet" href="cancel">{{.Cancel}}</a>{{end}}</div>
{{end}}{{end}}</div>
</main></body>
</html>
`))

const (
	waiting   = "waiting"
	confirmed = "confirmed"
	begun     = "begun"
	withdrawn = "withdrawn"
)

type words struct{ heading, text, more, look string }

var texts = map[string]words{
	waiting: {
		"Waiting for confirmation", "", "The answer appears on this page. Keep its address and look here again later.", waiting,
	},
	confirmed: {
		"Confirmed", "The time is yours.",
		"This page is here until your time is over, so keep its address. If the time changes, you see it here, but not in a calendar file you saved before.", "",
	},
	begun:     {"Confirmed", "Your time has begun. It can no longer be cancelled here.", "", ""},
	declined:  {"Not confirmed", "This time was not confirmed, so it is not booked. To ask for another one, go back to the page where you chose it.", "", "off"},
	cancelled: {"Cancelled", "This time is no longer booked.", "If you saved it in your own calendar, please remove it there.", "off struck"},
	withdrawn: {"Request cancelled", "Nothing is booked, and the time is free again.", "", "off struck"},
}

// shows is the state of a booking in the words of its page.
func (v view) shows(now time.Time) string {
	switch {
	case v.Status == Requested:
		return waiting
	case v.Status == Booked && !v.start.After(now):
		return begun
	case v.Status == Booked:
		return confirmed
	case v.Status == cancelled && v.row.EventID == "":
		return withdrawn
	}
	return v.Status
}

// zoneWords names a zone by its place: "Berlin time".
func zoneWords(z *time.Location) string {
	area, place, ok := strings.Cut(z.String(), "/")
	if !ok || area == "Etc" {
		return z.String()
	}
	return strings.ReplaceAll(place[strings.LastIndex(place, "/")+1:], "_", " ") + " time"
}

const (
	dayWords  = "Monday, 2 January"
	hourWords = "15:04"
)

func hours(start, end time.Time, zone *time.Location) string {
	last := end.Format(hourWords)
	if start.Format(time.DateOnly) != end.Format(time.DateOnly) {
		last = end.Format(dayWords + ", " + hourWords)
	}
	return start.Format(hourWords) + " to " + last + ", " + zoneWords(zone)
}

type sheet struct {
	Style                          template.CSS
	Look, Month, Day, Weekday, ISO string
	Heading, Date, Hours, Title    string
	Text, More, File, Cancel       string
	Asks                           bool
}

func (v view) sheet(now time.Time, asks bool) sheet {
	state := v.shows(now)
	w := texts[state]
	start, end := v.start.In(v.zone), v.end.In(v.zone)
	s := sheet{
		Style: visitorpage.Style, Look: w.look, Month: start.Format("January"), Day: start.Format("2"), Weekday: start.Format("Monday"), ISO: start.Format(time.DateOnly),
		Heading: w.heading, Date: start.Format(dayWords + " 2006"), Hours: hours(start, end, v.zone), Title: v.Title, Text: w.text, More: w.more, Asks: asks,
	}
	switch state {
	case waiting:
		s.Cancel = "Cancel request"
		s.Text = "The time is held for you until " + time.Unix(v.row.ExpiresAt, 0).In(v.zone).Format(dayWords+", "+hourWords) + ". If there is no answer by then, it is not booked."
	case confirmed:
		s.File, s.Cancel = file, "Cancel booking"
	case begun:
		s.File = file
	}
	if asks {
		s.Heading = "Cancel this booking?"
		if state == waiting {
			s.Heading = "Cancel your request?"
		}
	}
	return s
}

// Serve answers what is under the link of one booking and says false for everything that is not there: a key that never was,
// a booking that is over and a wrong method all look the same. An error says that nothing could be read now.
func (s *Service) Serve(w http.ResponseWriter, r *http.Request, key, rest string) (bool, error) {
	ctx := r.Context()
	if r.Method == http.MethodPost {
		if from := r.Header.Get("Origin"); rest != cancel || from != "" && from != s.d.Origin(ctx) {
			return false, nil
		}
		if err := s.cancel(ctx, key); err != nil && !errors.Is(err, ErrPast) {
			return missing(err)
		}
		back(w)
		return true, nil
	}
	if rest != "" && rest != file && rest != cancel {
		return false, nil
	}
	v, err := s.at(ctx, s.d.Q, key)
	if err != nil {
		return missing(err)
	}
	now := s.d.Now()
	switch state := v.shows(now); {
	case rest == file:
		if v.Status != Booked {
			return false, nil
		}
		visitorpage.Head(w, "text/calendar")
		w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
		_, _ = w.Write(ical.Encode(ical.Calendar{Maker: maker, Events: []ical.Event{{UID: v.row.ID, Title: v.Title, Start: v.start, End: v.end, Changed: time.Unix(v.row.CreatedAt, 0)}}}, nil))
		return true, nil
	case rest == cancel && state != waiting && state != confirmed:
		back(w)
		return true, nil
	}
	var b strings.Builder
	if err := page.Execute(&b, v.sheet(now, rest == cancel)); err != nil {
		return false, err
	}
	visitorpage.Head(w, "text/html")
	_, _ = w.Write([]byte(b.String()))
	return true, nil
}

func missing(err error) (bool, error) {
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return false, err
}

func back(w http.ResponseWriter) {
	visitorpage.Head(w, "text/html")
	w.Header().Set("Location", "./")
	w.WriteHeader(http.StatusSeeOther)
}
