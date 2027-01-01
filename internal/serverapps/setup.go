package serverapps

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	// maxTrialCopy is the size of an app whose copy is tried within a setup, and trialRoom how often that has to be free.
	maxTrialCopy = 2 << 30
	trialRoom    = 3
)

// SetupError says why no setup begins. It is a conflict with the code Why.
type SetupError struct{ Why SetupWhy }

func (e *SetupError) Error() string { return "serverapps: no setup can begin now: " + string(e.Why) }

// ChatState is how the chat of a setup stands.
type ChatState struct {
	State SetupState
	Why   SetupWhy
}

// SetupChats are the chats setups work in. Popcan writes every message; the wish is the owner's.
type SetupChats interface {
	// Can answers empty when a chat could begin now.
	Can(ctx context.Context) SetupWhy
	// Begin has keep called with the chat before the first message goes out.
	Begin(ctx context.Context, app, title string, kind SetupKind, wish string, keep func(chat string) error) error
	// Open is Begin without an agent: the chat has the first message and rests. An error of keep takes it back.
	Open(ctx context.Context, app, title string, kind SetupKind, keep func(chat string) error) error
	// Note writes what Popcan did into a chat that rests and wakes nobody. One the owner stopped goes on only when owner is set.
	Note(ctx context.Context, chat string, said SetupWord, code string, owner bool) error
	// GoOn sends a fixed message. One the owner stopped goes on only when owner is set. ErrNotFound: the chat is gone or full.
	GoOn(ctx context.Context, chat string, said SetupWord, code string, owner bool) error
	// Wish is GoOn with the owner's own words.
	Wish(ctx context.Context, chat, wish string) error
	// State is SetupNone for a chat that rests and has asked nothing.
	State(ctx context.Context, chat string) (ChatState, error)
}

// SetupWord is a fixed message to the agent of a setup.
type SetupWord string

const (
	SayGoOn    SetupWord = "go-on"
	SayRuns    SetupWord = "runs"
	SayFailed  SetupWord = "failed"
	SayRefused SetupWord = "refused"
	// SayCopied follows a copy the agent asked for, and its trial.
	SayCopied SetupWord = "copied"
	// SayOpen calls the agent for what Popcan could not do itself, SayProved for the wish of the owner once the rest is done.
	SayOpen   SetupWord = "open"
	SayProved SetupWord = "proved"

	// The others are notes for the owner.
	SayPlan         SetupWord = "plan"
	SayInstalled    SetupWord = "installed"
	SayNotInstalled SetupWord = "not-installed"
	SaySignedIn     SetupWord = "signed-in"
	SayReplaced     SetupWord = "replaced"
	SayByHand       SetupWord = "by-hand"
	SayNoSignIn     SetupWord = "no-sign-in"
	SayCopying      SetupWord = "copying"
	SayTried        SetupWord = "tried"
	SayNotTried     SetupWord = "not-tried"
	SayNoCopy       SetupWord = "no-copy"
	SayTrialFailed  SetupWord = "trial-failed"
	SayWentBack     SetupWord = "went-back"
	SayReported     SetupWord = "reported"
)

// What an agent is called for beside the codes of a sign-in.
const (
	OpenTrial = "trial"
	OpenCopy  = "copy"
	OpenPage  = "page"
	OpenKnown = "known-password"
)

// ServerAppLook is all an agent needs to know before its next step. Guide, Notes, Says and Links are of others.
type ServerAppLook struct {
	App       string  `json:"app"`
	Title     string  `json:"title"`
	Checked   Checked `json:"checked,omitempty"`
	Installed bool    `json:"installed"`
	State     State   `json:"state,omitempty"`
	Code      string  `json:"code,omitempty"`
	// Trouble says it in words when it lies with the server.
	Trouble string          `json:"trouble,omitempty"`
	File    string          `json:"file" enum:"kept,list,none"`
	Job     *ServerJob      `json:"job,omitempty"`
	Draft   *ServerAppPlan  `json:"draft,omitempty"`
	Facts   []ServerAppFact `json:"facts"`
	Links   []ServerAppLink `json:"links"`
	Recipe  bool            `json:"recipe"`
	// Known is a password that is no secret: the image brings it.
	Known  *ServerAppKnown  `json:"known,omitempty"`
	Report *ServerAppReport `json:"report,omitempty"`
	Guide  string           `json:"-"`
	Notes  string           `json:"-"`
	Says   string           `json:"-"`
	// Files are for reading alone: a first password that Popcan replaced stands in none of them.
	Files *ServerAppFiles `json:"-"`
	// Beside are the own files of the app, by name.
	Beside []ServerAppOwnFile `json:"-"`
}

// ServerAppText is an own file as an agent reads it.
type ServerAppText struct {
	Text string
	// Hidden: a password was taken out, so this is not what stands in the file.
	Hidden bool
}

type ServerAppLink struct {
	Kind string `json:"kind" enum:"docs,site,source,support"`
	URL  string `json:"url"`
}

// ServerAppForm is a form of a page of an app: names alone, no text of the page and no value.
type ServerAppForm struct {
	Method string           `json:"method"`
	Path   string           `json:"path" doc:"Where it is sent"`
	Page   string           `json:"page" doc:"Where it stands, after redirects"`
	Fields []ServerAppField `json:"fields"`
}

type ServerAppField struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// ServerAppCopyLook is what a copy of an app holds and what not.
type ServerAppCopyLook struct {
	Folders   []string   `json:"folders"`
	Databases []string   `json:"databases" doc:"Written out while the app runs"`
	Outside   []string   `json:"outside" doc:"Shared folders, which are in no copy of an app"`
	Stands    bool       `json:"stands" doc:"The app stands still for a moment while it is copied"`
	Last      int64      `json:"last"`
	Trial     CopyTrial  `json:"trial" enum:"none,running,works,fails,big"`
	Job       *ServerJob `json:"job,omitempty"`
}

type CopyTrial string

const (
	TrialNone    CopyTrial = "none"
	TrialRunning CopyTrial = "running"
	TrialWorks   CopyTrial = "works"
	TrialFails   CopyTrial = "fails"
	// TrialBig leaves it to the monthly trial.
	TrialBig CopyTrial = "big"
)

// setupOf is an app as a setup sees it: of this server, of a list, or both.
type setupOf struct {
	// ours: the owner's account has a password of Popcan or of the owner.
	ours   bool
	title  string
	r      *record
	files  *ServerAppFiles
	links  []ServerAppLink
	cannot SetupWhy
	// agent says why none can be asked, own that none is needed.
	agent SetupWhy
	own   bool
	// beside: PackApp.Beside.
	beside bool
}

func (x setupOf) kind() SetupKind {
	if x.r != nil && x.r.runs != nil && State(x.r.State) != Removed {
		return SetupFurther
	}
	return SetupInstall
}

func (m *Manager) setupOf(ctx context.Context, app string) (setupOf, error) {
	out, plan := setupOf{links: []ServerAppLink{}}, spec.Plan{}
	broken, site, code := false, "", ""
	row, err := some(m.o.Store.Q.ServerAppGet(ctx, app))
	if err != nil {
		return out, err
	}
	if p, ok := m.packOf(ctx, app); ok {
		f := offeredFiles(p.App)
		out.files, broken, out.beside = &f, p.App.Broken, p.Beside
		plan, _ = m.parse(ctx, app, *out.files)
		if by := p.App.About.MadeBy; len(by) > 0 {
			site, code = by[0].Site, by[0].Code
		}
	} else if taken, err := m.listed(); err != nil {
		return out, err
	} else if i := slices.IndexFunc(taken, func(x listedApp) bool { return x.Name == app }); i >= 0 {
		out.files, plan = &taken[i].files, taken[i].plan
	}
	if row == nil && out.files == nil {
		return out, ErrNotFound
	}
	if out.files != nil {
		f := m.factsOf(ctx, app)
		out.links = linksOf("docs", f.Docs, "site", cmp.Or(site, f.Site), "source", cmp.Or(code, f.Code), "support", f.Support)
	}
	out.title = cmpTitle(plan.Title, app)
	if row != nil {
		r, err := m.record(ctx, *row)
		if err != nil {
			return out, err
		}
		if out.r, out.title = &r, cmpTitle(r.Title, app); r.newest != nil {
			plan, out.title = r.newest.plan, cmpTitle(r.newest.plan.Title, out.title)
		}
	}
	out.ours = plan.Admin != nil
	if out.r != nil && out.r.runs != nil && !out.ours {
		_, err := m.owners(ctx, app, out.r.runs.plan)
		if err != nil && !errors.Is(err, ErrNoSignIn) {
			return out, err
		}
		out.ours = err == nil
	}
	install := out.kind() == SetupInstall
	switch {
	case row != nil && State(row.State) == Removed:
		out.cannot = WhyKept
	case install && broken:
		out.cannot = WhyBroken
	case install && plan.Web != nil && plan.Web.Secure && !m.o.Secure(ctx):
		out.cannot = WhySecure
	}
	if out.agent = WhyAgent; m.o.Chats != nil {
		out.agent = m.o.Chats.Can(ctx)
	}
	out.own, err = m.ownWay(ctx, app, out)
	return out, err
}

func cmpTitle(title, app string) string {
	if title = textcap.Line(title, 80); title == "" {
		return app
	}
	return title
}

// linksOf takes kinds and addresses in turn and leaves out what is no https address.
func linksOf(pairs ...string) []ServerAppLink {
	out := []ServerAppLink{}
	for p := range slices.Chunk(pairs, 2) {
		u, err := url.Parse(strings.TrimSpace(p[1]))
		if err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && len(p[1]) <= 500 && plain(p[1]) {
			out = append(out, ServerAppLink{p[0], u.String()})
		}
	}
	return out
}

func (m *Manager) Setup(ctx context.Context, app string) (ServerAppSetup, error) {
	x, err := m.setupOf(ctx, app)
	if err != nil {
		return ServerAppSetup{}, err
	}
	row, err := some(m.o.Store.Q.ServerAppSetupGet(ctx, app))
	if err != nil {
		return ServerAppSetup{}, err
	}
	return m.setupState(ctx, x, app, row)
}

func (m *Manager) setupState(ctx context.Context, x setupOf, app string, row *db.ServerAppSetup) (ServerAppSetup, error) {
	out := ServerAppSetup{Own: x.own, Cannot: x.cannot, NoWish: x.agent, Kind: x.kind(), State: SetupNone, Facts: []ServerAppFact{}}
	if out.Cannot == "" && !x.own {
		out.Cannot = x.agent
	}
	out.Can = out.Cannot == ""
	var err error
	if x.r != nil {
		if out.Facts, err = m.facts(ctx, *x.r); err != nil {
			return out, err
		}
		if x.r.asks() {
			out.Plan = x.r.newest.Hash
		}
	}
	if row == nil {
		return out, nil
	}
	out.Began, out.Ended, out.Report, out.Guide = row.BeganAt, row.EndedAt, reportOf(row.Report), row.Guide
	st, err := ChatState{State: SetupStopped}, ErrNotFound
	if m.o.Chats != nil && row.Chat != "" {
		st, err = m.o.Chats.State(ctx, row.Chat)
	}
	switch {
	case errors.Is(err, ErrNotFound):
		st = ChatState{State: SetupStopped}
	case err != nil:
		return out, err
	default:
		out.Chat = row.Chat
	}
	if row.EndedAt > 0 {
		out.State = SetupDone
		return out, nil
	}
	n, err := m.setupNews(ctx, *row)
	if err != nil {
		return out, err
	}
	reported := out.Report != nil && out.Report.At >= row.BeganAt
	switch {
	case st.State != SetupNone:
		out.State, out.Why = st.State, st.Why
	case out.Plan != "":
		out.State = SetupWaits
	case row.Step != "":
		out.State = SetupWorking
	case row.Rounds >= MaxRounds:
		out.State, out.Why = SetupStopped, WhyRounds
	case n.word != "" && row.Kind == string(SetupInstall):
		out.State = SetupWorking
	case n.word != "" && x.agent == WhyBudget:
		out.State, out.Why = SetupStopped, WhyBudget
	case n.word != "" && (x.agent == WhyAgent || x.agent == WhyRights):
		out.State, out.Why = SetupStopped, WhyError
	case n.comes || n.word != "":
		out.State = SetupWorking
	case reported && out.Chat != "":
		// What the owner wrote after the report needed no other one.
		out.State, out.Ended = SetupDone, out.Report.At
	default:
		out.State = SetupStopped
		if last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+app)); err == nil && last != nil && last.ID == row.ToldJob && last.Code == CodeStopped {
			out.Why = WhyOwner
		}
	}
	return out, nil
}

func reportOf(text string) *ServerAppReport {
	var r ServerAppReport
	if text == "" || json.Unmarshal([]byte(text), &r) != nil {
		return nil
	}
	return &r
}

func (m *Manager) BeginSetup(ctx context.Context, app string, in ServerAppSetupStart) (ServerAppSetup, error) {
	return m.beginSetup(ctx, app, in, false)
}

func (m *Manager) beginSetup(ctx context.Context, app string, in ServerAppSetupStart, alone bool) (ServerAppSetup, error) {
	if utf8.RuneCountInString(in.Wish) > MaxWish || !utf8.ValidString(in.Wish) {
		return ServerAppSetup{}, ErrInvalid
	}
	x, err := m.setupOf(ctx, app)
	if err != nil {
		return ServerAppSetup{}, err
	}
	if x.r == nil && !m.agreed(ctx) {
		return ServerAppSetup{}, ErrNotice
	}
	if x.beside && x.kind() == SetupInstall {
		return ServerAppSetup{}, ErrPack
	}
	// A step of a setup that goes on may hold the place for a while.
	if is, err := m.Setup(ctx, app); err != nil || is.State == SetupWorking || is.State == SetupWaits {
		return is, err
	}
	leave, err := m.locks.take(ctx, "setup:"+app)
	if err != nil {
		return ServerAppSetup{}, err
	}
	defer leave()
	q := m.o.Store.Q
	row, err := some(q.ServerAppSetupGet(ctx, app))
	if err != nil {
		return ServerAppSetup{}, err
	}
	if x, err = m.setupOf(ctx, app); err != nil {
		return ServerAppSetup{}, err
	}
	is, err := m.setupState(ctx, x, app, row)
	if err != nil || is.State == SetupWorking || is.State == SetupWaits {
		return is, err
	}
	if x.cannot != "" {
		return ServerAppSetup{}, &SetupError{x.cannot}
	}
	wished := strings.TrimSpace(in.Wish) != ""
	own := x.own && !wished
	if alone && !own {
		return ServerAppSetup{}, ErrNotAlone
	}
	if !own && x.agent != "" {
		return ServerAppSetup{}, &SetupError{x.agent}
	}
	went := false
	if is.State == SetupStopped && is.Chat != "" && (!alone || row.Alone == 1) {
		switch {
		case wished:
			if err = m.o.Chats.Wish(ctx, is.Chat, in.Wish); err == nil {
				_, err = q.ServerAppSetupWished(ctx, app)
			}
		case alone, row.Handed == "" && (row.Step != "" || own && row.Own == 1), own && x.agent != "":
			err = m.ownGoesOn(ctx, *row, x)
		default:
			err = m.o.Chats.GoOn(ctx, is.Chat, SayGoOn, "", true)
		}
		if went = err == nil; err != nil && !errors.Is(err, ErrNotFound) {
			return ServerAppSetup{}, err
		}
	}
	if !went {
		// The new row is there before the first word, since an agent may end its work at once.
		keep := func(chat string) error {
			if err := errors.Join(q.ServerAppSetupPut(ctx, db.ServerAppSetupPutParams{App: app, Kind: string(x.kind()), Chat: chat, Own: bit(own), Alone: bit(alone), Wished: bit(wished), Now: m.o.Now().Unix()}), m.setupKnows(ctx, app)); err != nil || !own {
				return err
			}
			return m.ownBegins(ctx, app, chat, x)
		}
		if own {
			err = m.o.Chats.Open(ctx, app, x.title, x.kind(), keep)
		} else {
			err = m.o.Chats.Begin(ctx, app, x.title, x.kind(), in.Wish, keep)
		}
		if err != nil {
			if row == nil {
				_, gone := q.ServerAppSetupDelete(context.WithoutCancel(ctx), app)
				err = errors.Join(err, gone)
			}
			return ServerAppSetup{}, err
		}
	} else if err := m.setupKnows(ctx, app); err != nil {
		return ServerAppSetup{}, err
	}
	m.SetupRests()
	m.ring()
	return m.Setup(ctx, app)
}

// setupKnows notes that the agent looks at everything anew, so that what ended before is not told again.
func (m *Manager) setupKnows(ctx context.Context, app string) error {
	last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+app))
	if err == nil && last != nil && last.Status != string(JobRunning) {
		_, err = m.o.Store.Q.ServerAppSetupTold(ctx, db.ServerAppSetupToldParams{Job: last.ID, App: app})
	}
	return errors.Join(err, m.SetupHeard(ctx, app))
}

func (m *Manager) SetupLook(ctx context.Context, app string) (ServerAppLook, error) {
	x, err := m.setupOf(ctx, app)
	if err != nil {
		return ServerAppLook{}, err
	}
	out := ServerAppLook{App: app, Title: x.title, File: "none", Facts: []ServerAppFact{}, Links: x.links}
	if x.files != nil {
		out.File = "list"
	}
	row, err := some(m.o.Store.Q.ServerAppSetupGet(ctx, app))
	if err != nil {
		return out, err
	}
	if row != nil {
		out.Report, out.Guide = reportOf(row.Report), row.Guide
	}
	files := x.files
	if x.r != nil {
		a, err := m.app(ctx, *x.r)
		if err != nil {
			return out, err
		}
		out.Checked, out.Installed, out.State, out.Code, out.Job = a.Checked, x.r.runs != nil && a.State != Removed, a.State, a.Code, a.Job
		if out.Trouble = Trouble(out.Code); out.Trouble == "" && a.Job != nil {
			out.Trouble = Trouble(a.Job.Code)
		}
		if out.Facts, err = m.facts(ctx, *x.r); err != nil {
			return out, err
		}
		if x.r.runs != nil {
			out.Known = knownFor(knownOf(x.r.ServerApp, x.r.runs.plan))
		}
		if x.r.newest != nil && x.r.newest.Hash != x.r.Plan {
			given, err := m.secretsOf(ctx, app, x.r.newest.plan)
			if err != nil {
				return out, err
			}
			d := describe(*x.r, x.r.newest.plan, x.r.newest.ServerAppPlan, given)
			out.Draft = &d
		}
		if f, err := m.o.Files.Get(ctx, app, ""); err == nil {
			out.File, files = "kept", &f
			own, err := m.OwnFiles(ctx, app, "")
			if err != nil {
				return out, err
			}
			out.Beside = own.Files
		} else if !errors.Is(err, ErrNotFound) {
			return out, err
		}
		if x.r.runs != nil && x.r.runs.plan.Web != nil {
			_, t, err := m.enters(ctx, app)
			out.Recipe = err == nil && t.Enter != nil
		}
	} else if p, ok := m.packOf(ctx, app); ok {
		out.Checked, out.Recipe = p.says(CheckedAsIs), p.Test.Enter != nil
	}
	if files != nil {
		told := *files
		told.Compose = string(compose.Told([]byte(files.Compose), []byte(files.Override), !x.ours))
		out.Files, out.Says = &told, compose.Tips([]byte(told.Compose))
	}
	return out, nil
}

func (m *Manager) SetupFiles(ctx context.Context, app string) (ServerAppFiles, string, error) {
	trees, err := m.o.Files.Newest(ctx)
	if err != nil {
		return ServerAppFiles{}, "", err
	}
	if version := trees[app]; version != "" {
		f, err := m.o.Files.Get(ctx, app, version)
		return f, version, err
	}
	x, err := m.setupOf(ctx, app)
	if err != nil {
		return ServerAppFiles{}, "", err
	}
	if x.files == nil {
		return ServerAppFiles{}, "", ErrNotFound
	}
	return *x.files, "", nil
}

func (m *Manager) SetupText(ctx context.Context, app, path string) (ServerAppText, error) {
	data, err := m.o.Files.Data(ctx, app, "", path)
	if err != nil {
		return ServerAppText{}, err
	}
	if !isText(data) {
		return ServerAppText{}, ErrNoText
	}
	have, _, err := m.values(ctx, app)
	if err != nil {
		return ServerAppText{}, err
	}
	text := m.o.Hide(hider(m.o.Now, have).Text(string(data)))
	return ServerAppText{Text: text, Hidden: text != string(data)}, nil
}

// EndSetup hides the passwords of the app, which an agent may have from elsewhere.
func (m *Manager) EndSetup(ctx context.Context, app, chat string, r ServerAppReport, guide string) (ServerAppSetup, error) {
	row, err := found(m.o.Store.Q.ServerAppSetupGet(ctx, app))
	if err != nil {
		return ServerAppSetup{}, err
	}
	if chat == "" || row.Chat != chat {
		return ServerAppSetup{}, ErrNotFound
	}
	have, _, err := m.values(ctx, app)
	if err != nil {
		return ServerAppSetup{}, err
	}
	hide := hider(m.o.Now, have)
	line := func(s string) string { return textcap.Line(m.o.Hide(hide.Text(s)), MaxReportRow) }
	lines := func(in []string) []string {
		out := []string{}
		for _, s := range in {
			if s = line(s); s != "" && len(out) < MaxReport {
				out = append(out, s)
			}
		}
		return out
	}
	out := ServerAppReport{Works: lines(r.Works), Fails: lines(r.Fails), Left: lines(r.Left), Offers: []ServerAppSetupOffer{}, By: textcap.Line(r.By, 80), At: m.o.Now().Unix()}
	for _, o := range r.Offers {
		if o.Text = line(o.Text); slices.Contains([]OfferKind{OfferWidget, OfferService, OfferConnection}, o.Kind) && o.Text != "" && len(out.Offers) < 3 {
			out.Offers = append(out.Offers, o)
		}
	}
	if len(out.Works)+len(out.Fails)+len(out.Left) == 0 {
		return ServerAppSetup{}, ErrInvalid
	}
	if row.Step == "" {
		if out.Proved, err = m.proved(ctx, app, nil); err != nil {
			return ServerAppSetup{}, err
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return ServerAppSetup{}, err
	}
	guide = textcap.Clean(m.o.Hide(hide.Text(guide)), MaxGuide)
	var n int64
	if row.Step != "" {
		// The rest is Popcan's to do, and it ends the setup then.
		n, err = m.o.Store.Q.ServerAppSetupReport(ctx, db.ServerAppSetupReportParams{Report: string(b), Guide: guide, App: app, Chat: chat})
	} else {
		n, err = m.o.Store.Q.ServerAppSetupEnd(ctx, db.ServerAppSetupEndParams{Report: string(b), Guide: guide, Now: out.At, App: app, Chat: chat})
	}
	if err != nil || n == 0 {
		return ServerAppSetup{}, firstOf(err, ErrNotFound)
	}
	m.ring()
	return m.Setup(ctx, app)
}
