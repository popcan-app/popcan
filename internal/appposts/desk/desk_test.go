package desk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/appposts/apppoststest"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	notesAt = "https://notes.example.com"
	resetAt = notesAt + "/reset-password?token=abc"
)

type apps map[string]appposts.App

func (a apps) App(_ context.Context, id string) (appposts.App, error) {
	if x, ok := a[id]; ok {
		return x, nil
	}
	return appposts.App{}, appposts.ErrNoApp
}
func (apps) Setup(_ context.Context, app string) (string, error) { return "setup-" + app, nil }
func (apps) Try(_ context.Context, app string) (string, error)   { return "try-" + app, nil }

type env struct {
	*Desk
	t    *testing.T
	now  time.Time
	in   *inbox.Service
	apps apps
	full bool
	zone *time.Location
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{t: t, now: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC), zone: time.UTC}
	both := appposts.Offer{Sets: true, Tests: true}
	e.apps = apps{
		"notes": {ID: "notes", Title: "Notes", IconPath: "/icons/notes", Login: "Lena@example.com", Own: []string{notesAt, "http://192.0.2.7:8100"}, Here: true, Pack: true, Messages: both, Mail: both},
		"shelf": {ID: "shelf", Title: "Shelf", Here: true},
		"far":   {ID: "far", Title: "Far", Pack: true, Messages: both},
		"quiet": {ID: "quiet", Title: "Quiet", Here: true, Pack: true},
	}
	clock := func() time.Time { return e.now }
	e.in = inbox.New(st.Q, clock, store.NopLogger())
	e.in.OnPush(func(context.Context, inbox.PushKind) bool { return true }, func(context.Context) {})
	e.Desk = New(Options{
		Store: st, Apps: e.apps, Inbox: e.in, Now: clock, Log: store.NopLogger(), Full: func() bool { return e.full },
		Owner: func(context.Context) string { return "Lena" }, Zone: func(context.Context) *time.Location { return e.zone },
		Mail: func(app, person string) string { return "made-" + app + "-" + person + "@people.example.com" },
	})
	e.in.SetPostsKeeper(e.Desk)
	for id := range e.apps {
		e.did(st.Q.ServerAppCreate(t.Context(), db.ServerAppCreateParams{ID: id, Title: id, State: "running"}))
	}
	for _, p := range []db.PersonCreateParams{{ID: "anna", Name: "Anna", Email: "shared@example.com"}, {ID: "ben", Name: "Ben", Email: "ben@example.com"}, {ID: "cleo", Name: "Cleo", Email: "Shared@example.com"}, {ID: "dora", Name: "Dora", Email: "dora@example.com"}} {
		p.WebauthnID = []byte(p.ID)
		e.did(st.Q.PersonCreate(t.Context(), p))
		if p.ID != "dora" {
			e.did(st.Q.PersonAppPut(t.Context(), db.PersonAppPutParams{Person: p.ID, App: "notes"}))
		}
	}
	return e
}

func (e *env) did(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) took(p appposts.Post) {
	e.t.Helper()
	e.did(e.Take(e.t.Context(), p))
}

func message(title string) appposts.Post {
	return appposts.Post{App: "notes", Kind: appposts.Message, Title: title}
}

func mail(title string, to ...string) appposts.Post {
	return appposts.Post{App: "notes", Kind: appposts.Mail, Title: title, To: to}
}

func reset(title string, to ...string) appposts.Post {
	p := mail(title, to...)
	p.Text, p.Links = "Press here:\n"+resetAt+"\nor ignore it.", []msgscan.Anchor{{URL: resetAt}}
	return p
}

func (e *env) rows() []inbox.InboxItem {
	e.t.Helper()
	all, _, err := e.in.List(e.t.Context(), inbox.FilterAll, "", 100)
	e.did(err)
	return all
}

func (e *env) list(q appposts.Query) appposts.AppPostList {
	e.t.Helper()
	l, err := e.List(e.t.Context(), q)
	e.did(err)
	return l
}

func (e *env) mines(person string) []appposts.AppPost {
	e.t.Helper()
	l, err := e.Mine(e.t.Context(), person, "", 100)
	e.did(err)
	return l.Items
}

func (e *env) set(place appposts.Place, people ...string) {
	e.t.Helper()
	in := appposts.ServerAppMessagesChange{Place: place}
	if people != nil {
		in.People = &people
	}
	_, err := e.Change(e.t.Context(), "notes", in)
	e.did(err)
}

func says(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheDeskIsATaker(t *testing.T) {
	t.Parallel()
	apppoststest.Run(t, "notes", func(t *testing.T) appposts.Taker { return newEnv(t) })
}

func TestWhoseAMailIs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	q, ctx := e.o.Store.Q, t.Context()
	for who, login := range map[string]string{"ben": "ben.login@example.com", "anna": "no-address"} {
		e.did(q.PersonLoginPut(ctx, db.PersonLoginPutParams{Person: who, App: "notes", Login: login, Secret: "s"}))
	}
	e.did(q.PersonLoginPut(ctx, db.PersonLoginPutParams{Person: "cleo", App: "notes", Login: "taken@example.com", Secret: "s"}))
	if _, err := e.o.Store.DB.ExecContext(ctx, "UPDATE people_logins SET good_at = ? WHERE person = 'cleo'", store.LoginTaken); err != nil {
		t.Fatal(err)
	}
	e.did(q.AppPostAddressPut(ctx, db.AppPostAddressPutParams{App: "notes", Address: "said@example.com", Person: "anna"}))
	e.did(q.AppPostAddressPut(ctx, db.AppPostAddressPutParams{App: "shelf", Address: "elsewhere@example.com", Person: "anna"}))
	e.did(q.AppPostAddressPut(ctx, db.AppPostAddressPutParams{App: "notes", Address: "lost@example.com", Person: "dora"}))
	for name, c := range map[string]struct {
		to   []string
		want []string
	}{
		"the address of the owner":                {[]string{"Owner@Popcan.internal"}, []string{""}},
		"the login of the owner":                  {[]string{"lena@example.com"}, []string{""}},
		"an address Popcan made for the owner":    {[]string{"made-notes-@people.example.com"}, []string{""}},
		"an address Popcan made":                  {[]string{"made-notes-ben@people.example.com"}, []string{"ben"}},
		"one Popcan made for another app":         {[]string{"made-shelf-ben@people.example.com"}, []string{"?"}},
		"a login":                                 {[]string{"BEN.login@example.com"}, []string{"ben"}},
		"a login that somebody else has":          {[]string{"taken@example.com"}, []string{"?"}},
		"the address of a person, in upper case":  {[]string{"BEN@EXAMPLE.COM"}, []string{"ben"}},
		"two people with one address":             {[]string{"shared@example.com"}, []string{"?"}},
		"one the owner said":                      {[]string{"said@example.com"}, []string{"anna"}},
		"one the owner said in another app":       {[]string{"elsewhere@example.com"}, []string{"?"}},
		"one the owner said, without the app now": {[]string{"lost@example.com"}, []string{"?"}},
		"a person without the app":                {[]string{"dora@example.com"}, []string{"?"}},
		"a stranger":                              {[]string{"martin@example.com"}, []string{"?"}},
		"two people":                              {[]string{"ben@example.com", "said@example.com"}, []string{"anna", "ben"}},
		"two strangers":                           {[]string{"martin@example.com", "mia@example.com"}, []string{"?", "?"}},
		"one person twice":                        {[]string{"ben@example.com", "ben.login@example.com", "BEN@example.com"}, []string{"ben"}},
	} {
		e.took(mail(name, c.to...))
		got := []string{}
		for _, p := range e.list(appposts.Query{}).Items {
			full, err := e.Show(ctx, p.ID)
			e.did(err)
			if full.Title == name {
				got = append(got, map[appposts.Who]string{appposts.You: "", appposts.Nobodys: "?", appposts.Person: full.For.Person}[full.For.Who])
			}
		}
		if slices.Sort(got); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		e.now = e.now.Add(time.Hour)
	}
}

func TestEachGetsOnlyTheirOwn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.took(reset("For Ben", "ben@example.com", "martin@example.com"))
	e.set(appposts.Inbox, "ben")
	e.took(message("A message for Ben"))
	items := e.list(appposts.Query{}).Items
	if len(items) != 2 {
		t.Fatalf("%+v", items)
	}
	for _, p := range items {
		got, err := e.Get(ctx, p.ID)
		e.did(err)
		if text := says(t, []any{p, got}); !p.Hidden || !got.Hidden || strings.Contains(text, "reset") || strings.Contains(text, "For Ben") {
			t.Errorf("%s", text)
		}
		if !errors.Is(e.Read(ctx, p.ID), appposts.ErrNotFound) {
			t.Error("the owner read a mail of somebody else")
		}
	}
	hers := e.mines("ben")
	if len(hers) != 2 || !slices.ContainsFunc(hers, func(p appposts.AppPost) bool {
		return p.Title == "For Ben" && p.Link != nil && p.Link.URL == resetAt && p.Link.Own && p.Risk == msgscan.RiskReset && p.For == (appposts.AppPostFor{Who: appposts.You}) && !strings.Contains(p.Text, "token")
	}) || strings.Contains(says(t, hers), "martin") {
		t.Errorf("%s", says(t, hers))
	}
	if len(e.mines("anna")) != 0 {
		t.Error("Anna has one")
	}
	for _, p := range hers {
		for _, who := range []string{"anna", "", "?"} {
			_, err := e.GetMine(ctx, who, p.ID)
			if !errors.Is(err, appposts.ErrNotFound) || !errors.Is(e.ReadMine(ctx, who, p.ID), appposts.ErrNotFound) || !errors.Is(e.DeleteMine(ctx, who, p.ID), appposts.ErrNotFound) {
				t.Errorf("%q reaches one of Ben: %v", who, err)
			}
		}
		if p.Kind == appposts.Message {
			_, err := e.Get(ctx, p.ID)
			_, shown := e.Show(ctx, p.ID)
			if !errors.Is(err, appposts.ErrNotFound) || !errors.Is(shown, appposts.ErrNotFound) || !errors.Is(e.Delete(ctx, p.ID), appposts.ErrNotFound) {
				t.Errorf("the owner hears of a message for Ben: %v %v", err, shown)
			}
		}
	}
	if n := e.list(appposts.Query{App: "notes", Day: "2027-01-01"}).Count; n != 1 {
		t.Errorf("the number tells of a message for Ben: %d", n)
	}
	e.did(e.o.Store.Q.PersonAppsClear(ctx, "ben"))
	if len(e.mines("ben")) != 0 {
		t.Error("Ben still reads the messages of an app he may not use")
	}
}

func TestTheOwnerCanBeShownAMailAndThePersonSeesThat(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.took(reset("For Ben", "ben@example.com"))
	id := e.list(appposts.Query{}).Items[0].ID
	e.now = e.now.Add(time.Minute)
	got, err := e.Show(ctx, id)
	if err != nil || got.Hidden || got.Title != "For Ben" || got.Link == nil || got.For.Name != "Ben" || got.Shown != e.now.Unix() {
		t.Fatalf("%+v %v", got, err)
	}
	if again, err := e.Get(ctx, id); err != nil || !again.Hidden || again.Title != "" || again.Shown != e.now.Unix() {
		t.Errorf("%+v %v", again, err)
	}
	if his := e.mines("ben"); his[0].Shown != e.now.Unix() || !his[0].Unread {
		t.Errorf("%+v", his)
	}
}

func TestTheOwnerSaysWhoseAnAddressIs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.took(reset("First", "martin@example.com"))
	e.took(reset("Second", "martin@example.com"))
	e.took(reset("Other", "mia@example.com"))
	if rows := e.rows(); len(rows) != 1 || rows[0].Posts.Count != 3 || strings.Contains(says(t, rows), "First") || strings.Contains(says(t, rows), "token") {
		t.Fatalf("%s", says(t, rows))
	}
	id := ""
	for _, p := range e.list(appposts.Query{}).Items {
		if p.For.Address == "martin@example.com" {
			id = p.ID
		}
	}
	for _, who := range []string{"dora", "nobody", "?"} {
		if _, err := e.Whose(ctx, id, who); !errors.Is(err, appposts.ErrInvalid) {
			t.Errorf("%s: %v", who, err)
		}
	}
	got, err := e.Whose(ctx, id, "ben")
	if err != nil || !got.Hidden || got.For != (appposts.AppPostFor{Who: appposts.Person, Person: "ben", Name: "Ben"}) {
		t.Fatalf("%+v %v", got, err)
	}
	e.took(reset("Third", "Martin@Example.com"))
	if got := len(e.mines("ben")); got != 3 {
		t.Errorf("Ben has %d", got)
	}
	if rows := e.rows(); len(rows) != 1 || strings.Contains(says(t, rows), "martin") || !strings.Contains(says(t, rows), "mia@example.com") {
		t.Errorf("%s", says(t, rows))
	}
	if _, err := e.Whose(ctx, id, ""); !errors.Is(err, appposts.ErrInvalid) {
		t.Errorf("a mail of Ben was given away: %v", err)
	}
}

func TestACodeStandsOnceAndOnlyInItsBox(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	p := mail("482913 is your sign-in code", appposts.OwnerMail)
	p.Text = "Type this code in the app:\n\n482913\n\nIt works for 10 minutes. See https://elsewhere.example.net/help?token=zzz"
	p.Links = []msgscan.Anchor{{URL: "https://elsewhere.example.net/help?token=zzz"}}
	e.took(p)
	l := e.list(appposts.Query{}).Items
	got, err := e.Get(t.Context(), l[0].ID)
	if err != nil || got.Code != "482913" || strings.Contains(got.Title+got.Text, "482913") || strings.Contains(got.Text, "zzz") || !strings.Contains(got.Text, "elsewhere.example.net") || got.Link == nil || got.Link.Own {
		t.Errorf("%+v %v", got, err)
	}
	rows := e.rows()
	if text := says(t, rows); len(rows) != 1 || strings.Contains(text, "482913") || strings.Contains(text, "zzz") || rows[0].Posts.Has != inbox.HasCode || rows[0].Posts.Post != got.ID {
		t.Errorf("%s", text)
	}
}

func TestTheLinkWorthAButton(t *testing.T) {
	t.Parallel()
	own := []string{notesAt, "http://192.0.2.7:8100", "https://shelf.example.com:8443/"}
	for name, c := range map[string]struct {
		links []string
		want  string
		own   bool
	}{
		"a picture first":                     {[]string{"https://pictures.example.net/logo.png", resetAt}, resetAt, true},
		"a page of a film first":              {[]string{"https://films.example.net/title/1", notesAt + "/film/1"}, notesAt + "/film/1", true},
		"the one that resets before the home": {[]string{notesAt, resetAt}, resetAt, true},
		"the first of its own":                {[]string{notesAt + "/b", notesAt + "/a"}, notesAt + "/b", true},
		"its port is the usual one":           {[]string{"https://NOTES.example.com:443/a"}, "https://notes.example.com:443/a", true},
		"at home":                             {[]string{"http://192.0.2.7:8100/a"}, "http://192.0.2.7:8100/a", true},
		"another port":                        {[]string{notesAt + ":8443/a"}, notesAt + ":8443/a", false},
		"without encryption":                  {[]string{"http://notes.example.com/login"}, "http://notes.example.com/login", false},
		"a name that only begins like it":     {[]string{notesAt + ".evil.example.net/a"}, notesAt + ".evil.example.net/a", false},
		"a name that only ends like it":       {[]string{"https://my-notes.example.com/a"}, "https://my-notes.example.com/a", false},
		"the name as a user":                  {[]string{"https://notes.example.com@evil.example.net/a"}, "", false},
		"the name as a user with a password":  {[]string{"https://a:b@notes.example.com/a"}, "", false},
		"a service inside":                    {[]string{"http://web:3000/a", "https://web/a"}, "https://web/a", false},
		"a script":                            {[]string{"javascript:alert(1)//" + notesAt}, "", false},
		"a back slash":                        {[]string{`https://evil.example.net\@notes.example.com/a`}, "", false},
		"nothing but a picture":               {[]string{"https://pictures.example.net/logo.png"}, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := []msgscan.Anchor{}
			for _, u := range c.links {
				in = append(in, msgscan.Anchor{URL: u})
			}
			l, ok := linkOf(in, own)
			if l.URL != c.want || ok != (c.want != "") || leadsTo(l.URL, own) != c.own {
				t.Errorf("%q own %v", l.URL, leadsTo(l.URL, own))
			}
		})
	}
}

func TestAThousandMessagesAreOneRow(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for i := range 1000 {
		e.now = e.now.Add(60 * time.Millisecond)
		e.took(message(fmt.Sprintf("Wind %d", i)))
	}
	rows := e.rows()
	if len(rows) != 1 || rows[0].Posts.Count != 1000 || rows[0].Posts.LeftOut != 1000-perHour || len(rows[0].Posts.Last) != 3 || rows[0].Posts.Last[0].Title != "Wind 59" || rows[0].Title != "1000 messages" {
		t.Fatalf("%s", says(t, rows))
	}
	l := e.list(appposts.Query{App: "notes", Day: "2027-01-01", Limit: 200})
	if len(l.Items) != perHour || l.Count != 1000 || l.LeftOut != 1000-perHour {
		t.Errorf("%d kept, %d, %d left out", len(l.Items), l.Count, l.LeftOut)
	}
	other := message("Hello")
	other.App = "shelf"
	e.took(other)
	for i := range neededADay + 5 {
		e.took(reset(fmt.Sprintf("Reset %d", i), "ben@example.com"))
	}
	if n := len(e.mines("ben")); n != neededADay {
		t.Errorf("Ben got %d of his mails", n)
	}
	if rows = e.rows(); len(rows) != 2 {
		t.Errorf("%s", says(t, rows))
	}
	e.now = e.now.Add(time.Hour)
	e.took(message("Calm"))
	if rows = e.rows(); rows[0].Posts.App != "notes" || rows[0].Posts.Last[0].Title != "Calm" {
		t.Errorf("an hour later: %s", says(t, rows))
	}
}

func TestTheSameIsCountedAndNotRepeated(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for range 4 {
		e.took(message("Wind 64"))
		e.now = e.now.Add(time.Minute)
	}
	l := e.list(appposts.Query{}).Items
	if len(l) != 1 || l[0].Times != 4 {
		t.Fatalf("%+v", l)
	}
	if rows := e.rows(); len(rows) != 1 || rows[0].Posts.Count != 4 || len(rows[0].Posts.Last) != 1 {
		t.Errorf("%s", says(t, rows))
	}
	e.now = e.now.Add(sameWithin)
	e.took(message("Wind 64"))
	if l = e.list(appposts.Query{}).Items; len(l) != 2 {
		t.Errorf("%+v", l)
	}
	first, second := reset("Reset", "ben@example.com"), reset("Reset", "ben@example.com")
	second.Links = []msgscan.Anchor{{URL: resetAt + "d"}}
	e.took(first)
	e.took(second)
	if n := len(e.mines("ben")); n != 2 {
		t.Errorf("a new link counts as the old one: %d", n)
	}
	e.now = time.Date(2027, 1, 1, 23, 59, 0, 0, time.UTC)
	e.took(message("Late"))
	e.now = e.now.Add(2 * time.Minute)
	e.took(message("Late"))
	if rows := e.rows(); rows[0].Posts.Day != "2027-01-02" || rows[0].Posts.Count != 1 {
		t.Errorf("the new day: %s", says(t, rows))
	}
}

func TestWhatMattersHasARowOfItsOwn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for i := range importantly + 2 {
		p := message(fmt.Sprintf("Backup %d failed", i))
		p.Important = true
		e.took(p)
	}
	e.took(reset("Reset", appposts.OwnerMail))
	own, day := 0, 0
	for _, r := range e.rows() {
		if r.Posts.Post == "" {
			day = int(r.Posts.Count)
			continue
		}
		own++
		if r.Posts.Important == (r.Posts.Has != "") {
			t.Errorf("%s", says(t, r))
		}
	}
	if own != importantly+1 || day != 2 {
		t.Errorf("%d rows of their own, %d in the one of the day", own, day)
	}
}

func TestANightOfFalseCodesIsNotANightOfRows(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for i := range 300 {
		e.now = e.now.Add(2 * time.Minute)
		p := mail(fmt.Sprintf("Sign in %d", i), appposts.OwnerMail)
		p.Text = fmt.Sprintf("Your code is %d.", 300100+i)
		e.took(p)
	}
	own := map[string]int{}
	for _, r := range e.rows() {
		if r.Posts.Post != "" {
			own[r.Posts.Day]++
		}
		if s := says(t, r); strings.Contains(s, "3001") || strings.Contains(s, "3002") {
			t.Errorf("a code stands in a row: %s", s)
		}
	}
	if len(own) == 0 {
		t.Error("no code has a row of its own")
	}
	for day, n := range own {
		if n != neededADay {
			t.Errorf("%d rows on %s", n, day)
		}
	}
}

func TestARowAndItsPostsAreReadTogether(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	unread := func() (posts, rows int) {
		for _, p := range e.list(appposts.Query{}).Items {
			if p.Unread {
				posts++
			}
		}
		for _, r := range e.rows() {
			if r.Unread {
				rows++
			}
		}
		return posts, rows
	}
	want := func(what string, posts, rows int) {
		t.Helper()
		if p, r := unread(); p != posts || r != rows {
			t.Errorf("%s: %d posts and %d rows are unread, want %d and %d", what, p, r, posts, rows)
		}
	}
	e.took(message("One"))
	e.took(message("Two"))
	e.took(reset("Reset", appposts.OwnerMail))
	want("at first", 3, 2)
	dayRow := func() inbox.InboxItem {
		rows := e.rows()
		return rows[slices.IndexFunc(rows, func(r inbox.InboxItem) bool { return r.Posts.Post == "" })]
	}
	e.did(e.in.MarkRead(ctx, dayRow().ID))
	want("the row of the day", 1, 1)
	e.now = e.now.Add(time.Minute)
	e.took(message("Three"))
	if r := dayRow(); !r.Unread || r.Posts.Count != 3 || r.Posts.New != 1 {
		t.Errorf("%s", says(t, r))
	}
	want("one more", 2, 2)
	for _, p := range e.list(appposts.Query{}).Items {
		if p.Unread {
			e.did(e.Read(ctx, p.ID))
		}
	}
	want("read in Mail", 0, 0)
	e.took(message("Four"))
	e.took(reset("Again", appposts.OwnerMail))
	e.did(e.in.MarkAllRead(ctx))
	want("all at once", 0, 0)
	e.took(message("Five"))
	e.did(e.in.MarkDone(ctx, dayRow().ID))
	want("done", 0, 0)
}

func TestOffKeepsMailAndThrowsMessagesAway(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.set("", "", "ben")
	e.took(message("Before"))
	e.did(e.in.Mute(ctx, e.rows()[0].ID))
	if p, err := e.Page(ctx, "notes"); err != nil || p.Place != appposts.Off || !p.People[0].On || !slices.ContainsFunc(p.People, func(r appposts.AppPostReader) bool { return r.ID == "ben" && r.On }) {
		t.Errorf("%+v %v", p, err)
	}
	if m, err := e.in.Mutes(ctx); err != nil || len(m) != 0 {
		t.Errorf("a second switch: %+v %v", m, err)
	}
	e.took(message("After"))
	e.took(reset("Reset", appposts.OwnerMail))
	e.took(mail("A stranger", "martin@example.com"))
	if rows := e.rows(); len(rows) != 0 {
		t.Errorf("%s", says(t, rows))
	}
	if l := e.list(appposts.Query{}).Items; len(l) != 3 {
		t.Errorf("%+v", l)
	}
	if his := e.mines("ben"); len(his) != 2 {
		t.Errorf("Ben, who was chosen: %+v", his)
	}
	e.set(appposts.Inbox, []string{}...)
	empty := []string{}
	if p, err := e.Change(ctx, "notes", appposts.ServerAppMessagesChange{People: &empty}); err != nil || slices.ContainsFunc(p.People, func(r appposts.AppPostReader) bool { return r.On }) {
		t.Errorf("nobody at all: %+v %v", p, err)
	}
	for _, in := range []appposts.ServerAppMessagesChange{{Place: "roof"}, {People: &[]string{"dora"}}, {People: &[]string{"?"}}} {
		if _, err := e.Change(ctx, "notes", in); !errors.Is(err, appposts.ErrInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

func TestOnlyTheChoiceOfTheAppDecidesAboutThePhone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.took(message("One"))
	if k := e.rows()[0].Push(); k != "" {
		t.Errorf("%q", k)
	}
	e.set(appposts.Phone)
	e.took(message("Two"))
	if k := e.rows()[0].Push(); k != inbox.PushServerApp {
		t.Errorf("%q", k)
	}
}

func TestADeletedPostLeavesNothingInTheInbox(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.took(message("Harbour"))
	e.took(message("Lights"))
	done := e.rows()[0].ID
	e.did(e.in.MarkDone(ctx, done))
	e.took(message("Ferry"))
	for _, p := range e.list(appposts.Query{}).Items {
		if p.Title != "Lights" {
			e.did(e.Delete(ctx, p.ID))
		}
	}
	it, err := e.in.Get(ctx, done)
	e.did(err)
	if text := says(t, []any{it, e.rows()}); strings.Contains(text, "Harbour") || strings.Contains(text, "Ferry") || !strings.Contains(text, "Lights") {
		t.Errorf("%s", text)
	}
}

func TestWhatIsOldGoes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	e.took(message("Mine"))
	e.took(mail("A stranger", "martin@example.com"))
	e.now = e.now.Add(keepStrangers + time.Hour)
	e.did(e.Tidy(ctx))
	if l := e.list(appposts.Query{}).Items; len(l) != 1 || l[0].Title != "Mine" || strings.Contains(says(t, e.rows()), "martin") {
		t.Errorf("%+v %s", l, says(t, e.rows()))
	}
	e.now = e.now.Add(keepFor)
	e.did(e.Tidy(ctx))
	if l := e.list(appposts.Query{}).Items; len(l) != 0 || len(e.rows()) != 0 {
		t.Errorf("%+v %s", l, says(t, e.rows()))
	}
}

func TestATestProvesAWay(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	state := func(kind appposts.Kind) appposts.Way {
		t.Helper()
		w, err := e.Way(ctx, "notes", kind)
		e.did(err)
		return w
	}
	e.did(e.SetWay(ctx, "notes", appposts.Mail, appposts.Begun, ""))
	if came, err := e.Prove(ctx, "notes", appposts.Mail, func(ctx context.Context) error {
		return errors.Join(e.Take(ctx, message("Another kind")), e.Take(ctx, mail("Test", appposts.OwnerMail)))
	}); err != nil || !came {
		t.Fatalf("%v %v", came, err)
	}
	if w := state(appposts.Mail); w.State != appposts.Working || w.Tried.IsZero() || w.Came.IsZero() {
		t.Errorf("%+v", w)
	}
	if rows := e.rows(); len(rows) != 1 || rows[0].Title != "Another kind" {
		t.Errorf("the test is in the Inbox: %s", says(t, rows))
	}
	if l := e.list(appposts.Query{Kind: appposts.Mail}).Items; len(l) != 1 {
		t.Errorf("%+v", l)
	}
	e.wait = 10 * time.Millisecond
	if came, err := e.Prove(ctx, "notes", appposts.Mail, func(context.Context) error { return nil }); err != nil || came || state(appposts.Mail).Why != appposts.WhySilent {
		t.Errorf("%v %v %+v", came, err, state(appposts.Mail))
	}
	bad := errors.New("refused")
	if came, err := e.Prove(ctx, "notes", appposts.Mail, func(context.Context) error { return bad }); !errors.Is(err, bad) || came || state(appposts.Mail).Why != appposts.WhyRefused {
		t.Errorf("%v %v %+v", came, err, state(appposts.Mail))
	}
	e.took(mail("Later", appposts.OwnerMail))
	if w := state(appposts.Mail); w.State != appposts.Working || w.Why != "" {
		t.Errorf("%+v", w)
	}
	stopped, stop := context.WithCancel(ctx)
	if came, err := e.Prove(stopped, "notes", appposts.Mail, func(context.Context) error { stop(); return nil }); err == nil || came || state(appposts.Mail).State != appposts.Working {
		t.Errorf("%v %v", came, err)
	}
	for _, s := range []appposts.State{appposts.Working, appposts.New, appposts.None, appposts.Elsewhere, ""} {
		if err := e.SetWay(ctx, "notes", appposts.Mail, s, ""); !errors.Is(err, appposts.ErrInvalid) {
			t.Errorf("%s was written down: %v", s, err)
		}
	}
	if err := e.SetWay(ctx, "gone", appposts.Mail, appposts.Begun, ""); !errors.Is(err, appposts.ErrNoApp) {
		t.Error(err)
	}
}

func TestThePageOfAnApp(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	ctx := t.Context()
	page := func(app string) appposts.ServerAppMessages {
		t.Helper()
		p, err := e.Page(ctx, app)
		e.did(err)
		return p
	}
	if p := page("notes"); p.Place != appposts.Inbox || p.Messages != (appposts.AppPostWay{State: appposts.New, Tests: true}) || p.Hand != nil || len(p.People) != 4 || p.People[0] != (appposts.AppPostReader{Name: "Lena", On: true}) || p.People[1].On {
		t.Errorf("%+v", p)
	}
	if p := page("shelf"); p.Messages.State != appposts.New || p.Hand == nil || p.Hand.Messages != "http://popcan.internal:9002" || p.Hand.MailPort != 9003 || p.Hand.Token != "shelf" {
		t.Errorf("%+v", p)
	}
	if p := page("far"); p.Messages.State != appposts.Elsewhere || p.Mail.State != appposts.Elsewhere || p.Messages.Tests || p.Hand != nil {
		t.Errorf("%+v", p)
	}
	if p := page("quiet"); p.Messages.State != appposts.None || p.Mail.State != appposts.None {
		t.Errorf("%+v", p)
	}
	e.did(e.SetWay(ctx, "notes", appposts.Mail, appposts.Wanted, ""))
	e.did(e.SetWay(ctx, "notes", appposts.Message, appposts.Yours, ""))
	if p := page("notes"); p.Mail.State != appposts.Begun || p.Messages.State != appposts.Yours || p.Messages.Tests {
		t.Errorf("%+v", p)
	}
	for app, want := range map[string]error{"notes": nil, "shelf": nil, "far": appposts.ErrElsewhere, "quiet": appposts.ErrNothing, "gone": appposts.ErrNoApp} {
		if j, err := e.Setup(ctx, app); !errors.Is(err, want) || want == nil && j.Job != "setup-"+app {
			t.Errorf("setup of %s: %+v %v", app, j, err)
		}
	}
	for app, want := range map[string]error{"notes": nil, "shelf": appposts.ErrNothing, "far": appposts.ErrElsewhere} {
		if _, err := e.Try(ctx, app); !errors.Is(err, want) {
			t.Errorf("test of %s: %v", app, err)
		}
	}
}

func TestADiskWithoutRoomIsSaid(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.full = true
	if err := e.Take(t.Context(), mail("One", "ben@example.com")); !errors.Is(err, appposts.ErrFull) {
		t.Error(err)
	}
	e.took(message("Backup failed: the disk is full"))
	if rows := e.rows(); len(rows) != 1 || rows[0].Title != "Backup failed: the disk is full" {
		t.Errorf("the owner does not hear of the disk: %s", says(t, rows))
	}
	e.full = false
	e.did(e.o.Store.Close())
	if err := e.Take(t.Context(), message("One")); !errors.Is(err, appposts.ErrUnavailable) {
		t.Error(err)
	}
}

func TestTheListGoesOnWhereItEnded(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.zone = time.FixedZone("", 10*3600)
	for i := range 5 {
		e.took(message(fmt.Sprintf("Number %d", i)))
	}
	seen, next := []string{}, ""
	for range 5 {
		l := e.list(appposts.Query{Cursor: next, Limit: 2})
		for _, p := range l.Items {
			seen = append(seen, p.ID)
		}
		if next = l.Next; next == "" {
			break
		}
	}
	if slices.Sort(seen); len(slices.Compact(seen)) != 5 {
		t.Errorf("%v", seen)
	}
	e.now = e.now.Add(3 * time.Hour)
	e.took(message("Tomorrow there"))
	if l := e.list(appposts.Query{Day: "2027-01-02"}); len(l.Items) != 1 {
		t.Errorf("the day is not the one of the owner: %+v", l.Items)
	}
	for _, q := range []appposts.Query{{Cursor: "x"}, {Day: "2027-13-01"}} {
		if _, err := e.List(t.Context(), q); !errors.Is(err, appposts.ErrInvalid) {
			t.Errorf("%+v: %v", q, err)
		}
	}
}
