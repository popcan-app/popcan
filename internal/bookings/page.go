package bookings

import (
	"errors"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/ical"
)

// Root is the first part of the address of a booking's page. No readable link of a page has one letter.
const Root = "b"

const (
	file   = "booking.ics"
	policy = "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"
)

var page = template.Must(template.New("booking").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Your booking</title>
<style>
:root { color-scheme: light dark; font: 16px/1.5 system-ui, sans-serif }
main { max-width: 32rem; margin: 10vh auto; padding: 0 1.25rem }
h1 { font-size: 1.5rem; margin: 0 0 1rem }
a, button { display: inline-block; font: inherit; padding: .6rem 1rem; margin: 1rem .5rem 0 0; border: 1px solid; border-radius: .6rem; background: none; color: inherit; text-decoration: none; cursor: pointer }
form { display: inline }
</style>
</head>
<body><main>
<h1>Your booking</h1>
<p>{{.Title}}<br><strong>{{.When}}</strong></p>
<p role="status">{{.Text}}</p>
{{if .File}}<a href="{{.File}}" download>Add to calendar</a>{{end}}
{{if .Open}}<form method="post" action="cancel"><button>Cancel</button></form>{{end}}
</main></body>
</html>
`))

var texts = map[string]string{
	Booked:    "It is confirmed.",
	Requested: "It waits for confirmation. Look here again later.",
	declined:  "It was not confirmed. The time is not booked.",
	cancelled: "It is cancelled.",
}

// Serve answers what is under the link of one booking and says false for everything that is not there: a key that never was,
// a booking that is over and a wrong method all look the same.
func (s *Service) Serve(w http.ResponseWriter, r *http.Request, key, rest string) bool {
	ctx := r.Context()
	if r.Method == http.MethodPost {
		if from := r.Header.Get("Origin"); rest != "cancel" || from != "" && from != s.d.Origin(ctx) {
			return false
		}
		if err := s.cancel(ctx, key); err != nil && !errors.Is(err, ErrPast) {
			return false
		}
		head(w)
		w.Header().Set("Location", "./")
		w.WriteHeader(http.StatusSeeOther)
		return true
	}
	if rest != "" && rest != file {
		return false
	}
	v, err := s.at(ctx, s.d.Q, key)
	if err != nil {
		return false
	}
	if rest == file {
		if v.Status != Booked {
			return false
		}
		head(w)
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
		_, _ = w.Write(ical.Encode(ical.Calendar{Events: []ical.Event{{UID: v.row.ID, Title: v.Title, Start: v.start, End: v.end, Changed: time.Unix(v.row.CreatedAt, 0)}}}, nil))
		return true
	}
	data := struct {
		Title, When, Text, File string
		Open                    bool
	}{Title: v.Title, When: when(v.start, v.end, v.zone), Text: texts[v.Status]}
	data.Open = (v.Status == Booked || v.Status == Requested) && v.start.After(s.d.Now())
	if v.Status == Booked {
		data.File = file
	}
	var b strings.Builder
	if page.Execute(&b, data) != nil {
		return false
	}
	head(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
	return true
}

func head(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", policy)
	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Cache-Control", "no-store")
}
