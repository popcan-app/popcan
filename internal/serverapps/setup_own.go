package serverapps

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// The steps Popcan does itself once an app of a setup runs, in this order.
	ownSignIn = "signin"
	ownCopy   = "copy"
	ownEnd    = "end"
	// handedInstall and handedPage are what an agent was called for beside a step.
	handedInstall = "install"
	handedPage    = "page"

	ownFor   = 3 * time.Minute
	ownTries = 12
)

// popcanBy is Popcan in a setup. Like an agent it installs nothing without a yes.
var popcanBy = By{Key: "popcan", Label: "Popcan", Setup: true}

// ownWay says whether Popcan can do the whole setup of an app without an agent: a file it checked, which nobody changed and
// which leaves nothing open.
func (m *Manager) ownWay(ctx context.Context, app string, x setupOf) (bool, error) {
	p, ok := m.packOf(ctx, app)
	if !ok || p.App.Broken || m.o.Chats == nil || x.cannot != "" {
		return false, nil
	}
	f, err := m.ownFiles(ctx, app, x)
	if err != nil {
		return false, err
	}
	if mark, _ := m.mark(ctx, p, f); mark != CheckedAsIs {
		return false, nil
	}
	if x.kind() == SetupFurther {
		return !x.r.asks() && slices.Contains([]State{Running, Starting}, State(x.r.State)), nil
	}
	plan, lines := m.parse(ctx, app, f)
	if plan.App != app || spec.Blocked(lines) || len(spec.Unanswered(lines)) > 0 {
		return false, nil
	}
	lacks, err := m.lacks(ctx, app, plan, nil)
	return !lacks, err
}

func (m *Manager) ownFiles(ctx context.Context, app string, x setupOf) (ServerAppFiles, error) {
	if x.r != nil {
		f, err := m.o.Files.Get(ctx, app, "")
		if !errors.Is(err, ErrNotFound) {
			return f, err
		}
	}
	if x.files == nil {
		return ServerAppFiles{}, ErrNotFound
	}
	return *x.files, nil
}

// ownBegins puts the plan before the owner, or goes on with an app that runs.
func (m *Manager) ownBegins(ctx context.Context, app, chat string, x setupOf) error {
	if x.kind() == SetupFurther {
		return m.step(ctx, app, ownSignIn, "")
	}
	f, err := m.ownFiles(ctx, app, x)
	if err != nil {
		return err
	}
	c, err := m.PutDraft(ctx, app, f, popcanBy)
	if err != nil {
		return err
	}
	if c.Plan == nil {
		return ErrInvalid
	}
	if _, err := m.Apply(ctx, app, ServerAppApply{Plan: c.Plan.Hash}, popcanBy); err != nil {
		return err
	}
	return m.o.Chats.Note(ctx, chat, SayPlan, "", false)
}

func (m *Manager) ownGoesOn(ctx context.Context, row db.ServerAppSetup, x setupOf) error {
	if err := m.o.Chats.Note(ctx, row.Chat, SayGoOn, "", true); err != nil {
		return err
	}
	if row.Step != "" || x.r != nil && x.r.asks() {
		return nil
	}
	return m.ownBegins(ctx, row.App, row.Chat, x)
}

func (m *Manager) step(ctx context.Context, app, step, handed string) error {
	_, err := m.o.Store.Q.ServerAppSetupStep(context.WithoutCancel(ctx), db.ServerAppSetupStepParams{Step: step, Handed: handed, App: app})
	return err
}

// writes puts a line of Popcan into the chat. One that takes none any more holds nothing up.
func (m *Manager) writes(ctx context.Context, row db.ServerAppSetup, word SetupWord, code string) {
	if err := m.o.Chats.Note(ctx, row.Chat, word, code, false); err != nil {
		m.warn(ctx, "a step of a setup was not written into its chat", row.App, err)
	}
}

// heard comes after what followed from the news, so that a server that ends in between does it again and forgets nothing.
func (m *Manager) heard(ctx context.Context, row db.ServerAppSetup, n setupNews) error {
	late := context.WithoutCancel(ctx)
	var err, told error
	if n.word == SayRefused {
		_, err = m.o.Store.Q.ServerAppSetupRefused(late, db.ServerAppSetupRefusedParams{App: row.App})
	}
	if n.job != "" {
		_, told = m.o.Store.Q.ServerAppSetupTold(late, db.ServerAppSetupToldParams{Job: n.job, App: row.App})
	}
	m.ring()
	return errors.Join(err, told)
}

// calls wakes the agent for what is open, once for each step. It is false when nobody can be asked.
func (m *Manager) calls(ctx context.Context, x setupOf, row db.ServerAppSetup, step, handed string, word SetupWord, code string) (bool, error) {
	if x.agent != "" || row.Alone == 1 || row.Rounds >= MaxRounds {
		return false, nil
	}
	err := m.o.Chats.GoOn(ctx, row.Chat, word, code, false)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, m.step(ctx, row.App, step, handed)
}

// followOwn does the next step of an installation that is Popcan's own to do. It is false once somebody or something else is
// waited for.
func (m *Manager) followOwn(ctx context.Context, row db.ServerAppSetup, n setupNews) (bool, error) {
	if n.word == SayRefused {
		m.writes(ctx, row, SayRefused, "")
		if err := m.finish(ctx, row, []ServerAppProved{{ListFails, ProvedRefused}}); err != nil {
			return false, err
		}
		return false, m.heard(ctx, row, n)
	}
	x, err := m.setupOf(ctx, row.App)
	if err != nil {
		return false, err
	}
	if n.word != "" {
		return m.ownNews(ctx, x, row, n)
	}
	if x.r == nil || x.r.asks() {
		return false, nil
	}
	switch row.Step {
	case ownSignIn:
		return m.signsInItself(ctx, x, row)
	case ownCopy:
		return m.copiesItself(ctx, x, row)
	}
	return false, m.endsItself(ctx, x, row)
}

func (m *Manager) ownNews(ctx context.Context, x setupOf, row db.ServerAppSetup, n setupNews) (bool, error) {
	goesTo := func(step string, word SetupWord) (bool, error) {
		if err := errors.Join(m.step(ctx, row.App, step, ""), m.heard(ctx, row, n)); err != nil {
			return false, err
		}
		m.writes(ctx, row, word, "")
		return true, nil
	}
	switch {
	case n.kind == Copy && row.Step == ownCopy && row.Handed == "":
		word, open := SayNotTried, ""
		switch {
		case n.word != SayCopied && n.code != CodeStopped:
			open = OpenCopy
		case n.word == SayCopied && m.trialOf(ctx, row.App) == TrialFails:
			open = OpenTrial
		case n.word == SayCopied && m.trialOf(ctx, row.App) == TrialWorks:
			word = SayTried
		}
		if open != "" {
			if asked, err := m.calls(ctx, x, row, ownCopy, ownCopy, SayOpen, open); asked || err != nil {
				return false, errors.Join(err, m.heardIf(ctx, row, n, asked))
			}
		}
		switch open {
		case OpenCopy:
			word = SayNoCopy
		case OpenTrial:
			word = SayTrialFailed
		}
		return goesTo(ownEnd, word)
	case n.kind == Copy:
		// One the agent asked for in its turn: its result is in what Popcan checked.
		return true, m.heard(ctx, row, n)
	case n.word == SayRuns:
		return goesTo(ownSignIn, SayInstalled)
	case n.code == CodeStopped:
		return false, m.heard(ctx, row, n)
	}
	asked, err := m.calls(ctx, x, row, row.Step, handedInstall, SayFailed, n.code)
	if asked || err != nil {
		return false, errors.Join(err, m.heardIf(ctx, row, n, asked))
	}
	if x.kind() == SetupFurther {
		// A change went back, and the app runs as before.
		return goesTo(ownSignIn, SayWentBack)
	}
	m.writes(ctx, row, SayNotInstalled, n.code)
	if err := m.finish(ctx, row, nil); err != nil {
		return false, err
	}
	return false, m.heard(ctx, row, n)
}

func (m *Manager) heardIf(ctx context.Context, row db.ServerAppSetup, n setupNews, is bool) error {
	if !is {
		return nil
	}
	return m.heard(ctx, row, n)
}

func (m *Manager) signsInItself(ctx context.Context, x setupOf, row db.ServerAppSetup) (bool, error) {
	if row.Handed != "" {
		return true, m.step(ctx, row.App, ownCopy, "")
	}
	word, code, err := m.signInOnce(ctx, row.App)
	if err != nil {
		return false, err
	}
	// The recipe of a checked app is Popcan's own and no other is taken, so an agent could do nothing.
	if word == SayOpen && m.fileOfPack(ctx, row.App, x.r.runs.Tree) == nil {
		if asked, err := m.calls(ctx, x, row, ownSignIn, ownSignIn, SayOpen, code); asked || err != nil {
			return false, err
		}
	}
	if word != "" {
		m.writes(ctx, row, map[bool]SetupWord{true: SayNoSignIn, false: word}[word == SayOpen], "")
	}
	return true, m.step(ctx, row.App, ownCopy, "")
}

func (m *Manager) copiesItself(ctx context.Context, x setupOf, row db.ServerAppSetup) (bool, error) {
	skip := func() (bool, error) { return true, m.step(ctx, row.App, ownEnd, "") }
	if row.Handed != "" || len(x.r.runs.plan.Folders) == 0 {
		return skip()
	}
	all, err := m.Copies(ctx, row.App)
	if errors.Is(err, ErrNotBuilt) || err == nil && all.Problem != "" {
		return skip()
	}
	if err != nil {
		return false, err
	}
	look, err := m.SetupCopy(ctx, row.App, true, popcanBy)
	switch {
	case errors.Is(err, ErrState), errors.Is(err, ErrNoData), errors.Is(err, run.ErrAway):
		return skip()
	case err != nil:
		return false, err
	case look.Job == nil:
		m.writes(ctx, row, SayNotTried, "")
		return skip()
	}
	m.writes(ctx, row, SayCopying, "")
	return false, nil
}

func (m *Manager) endsItself(ctx context.Context, x setupOf, row db.ServerAppSetup) error {
	page, err := m.pageAnswers(ctx, row.App)
	if err != nil {
		return err
	}
	if page == FactFails && row.Handed == "" {
		if asked, err := m.calls(ctx, x, row, ownEnd, handedPage, SayOpen, OpenPage); asked || err != nil {
			return err
		}
	}
	if row.Wished == 1 && row.Handed != ownEnd {
		if asked, err := m.calls(ctx, x, row, ownEnd, ownEnd, SayProved, ""); asked || err != nil {
			return err
		}
	}
	lines := []ServerAppProved{}
	switch page {
	case FactWorks:
		lines = append(lines, ServerAppProved{ListWorks, ProvedPage})
	case FactFails:
		lines = append(lines, ServerAppProved{ListFails, ProvedPage})
	}
	return m.finish(ctx, row, lines)
}

// signInOnce proves the sign-in of an app that runs. It answers a word for the chat, or SayOpen with the reason.
func (m *Manager) signInOnce(ctx context.Context, app string) (word SetupWord, code string, err error) {
	ctx, done := context.WithTimeout(ctx, ownFor)
	defer done()
	for try := 1; ; try++ {
		again := false
		word, code, again, err = m.signInTry(ctx, app)
		switch {
		case errors.Is(err, ErrState), errors.Is(err, ErrNoPage), errors.Is(err, ErrNotFound):
			return "", "", nil
		case err != nil || !again || try == ownTries:
			return word, code, err
		}
		if err := m.wait(ctx, signInEvery); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return word, code, nil
			}
			return "", "", err
		}
	}
}

func (m *Manager) signInTry(ctx context.Context, app string) (word SetupWord, code string, again bool, err error) {
	at, err := m.runningPage(ctx, app)
	if err != nil {
		return "", "", false, err
	}
	if at.runs.plan.First == spec.FirstNone {
		return "", "", false, nil
	}
	if m.fileOfPack(ctx, app, at.runs.Tree) == nil {
		tried, err := m.SetupSignIn(ctx, app, nil, popcanBy)
		if err != nil {
			return "", "", false, err
		}
		if tried.Code == TriedWorked {
			return SaySignedIn, "", false, nil
		}
		return SayOpen, string(tried.Code), tried.Code == TriedSilent, nil
	}
	_, t, err := m.enters(ctx, app)
	if err != nil {
		return "", "", false, err
	}
	if t.Enter == nil {
		return SayByHand, "", false, nil
	}
	_, err = m.visits(ctx, app)
	word = SaySignedIn
	if err == nil && t.Enter.Old != "" {
		word, err = SayReplaced, m.replaced(ctx, app, at, t)
	}
	switch {
	case err == nil:
		return word, "", false, nil
	case errors.Is(ctx.Err(), context.Canceled):
		return "", "", false, ctx.Err()
	case errors.Is(err, errSilent), errors.Is(err, context.DeadlineExceeded):
		return SayOpen, string(TriedSilent), true, nil
	case errors.Is(err, errTells):
		return SayOpen, string(TriedTells), false, nil
	case errors.Is(err, ErrKnown):
		return SayOpen, OpenKnown, false, nil
	}
	m.warn(ctx, "a server app of a setup did not let its owner in", app, err)
	return SayOpen, string(TriedRefused), false, nil
}

// visits signs the owner in as their browser would. It never says it has a session, and hands what it got to nobody.
func (m *Manager) visits(ctx context.Context, app string) (Entry, error) {
	within, done := context.WithTimeout(ctx, enterFor)
	defer done()
	return m.signIn(within, app, Visit{Once: true, Address: m.o.Address(ctx, app)})
}

// replaced is ErrKnown while the password the app came with still gets in.
func (m *Manager) replaced(ctx context.Context, app string, r record, t shelf.Test) error {
	v := Visit{Address: m.o.Address(ctx, app)}
	_, err := m.enter(ctx, app, *r.runs.plan.Web, v.Address, r.InnerHost, stepsOf(t), m.words(app, v, t.Enter.Login, t.Enter.Old), visitor{})
	switch {
	case err == nil:
		return ErrKnown
	case errors.Is(err, errRefused):
		return nil
	}
	return err
}

// pageAnswers opens the page of the app, signed in where Popcan can. No browser looks at it.
func (m *Manager) pageAnswers(ctx context.Context, app string) (FactState, error) {
	outer := ctx
	ctx, done := context.WithTimeout(ctx, ownFor)
	defer done()
	r, t, err := m.enters(ctx, app)
	if errors.Is(err, ErrNotFound) || err == nil && m.o.Dial == nil {
		return FactUnknown, nil
	}
	if err != nil {
		return "", err
	}
	in := &trying{m: m, app: app, r: r, web: *r.runs.plan.Web, address: m.o.Address(ctx, app)}
	for try := 1; ; try++ {
		is, again := in.answers(ctx, t.Enter != nil)
		if !again || try == ownTries || m.wait(ctx, signInEvery) != nil {
			return is, outer.Err()
		}
	}
}

func (t *trying) answers(ctx context.Context, signedIn bool) (is FactState, again bool) {
	v := visitor{}
	if signedIn {
		if e, err := t.m.visits(ctx, t.app); err == nil {
			v.cookie = cookiesOf(e)
		}
	}
	g, err := t.m.guest(t.app, t.web, t.address, t.r.InnerHost, map[string]string{}, v)
	if err != nil {
		return FactUnknown, false
	}
	defer g.leave()
	p, err := t.follow(ctx, g, t.web.Path)
	switch {
	case errors.Is(err, errSilent):
		return FactFails, true
	case err != nil:
		return FactUnknown, false
	case p.status >= http.StatusInternalServerError:
		return FactFails, false
	case p.status == http.StatusOK && isPage.MatchString(p.body):
		return FactWorks, false
	}
	return FactUnknown, false
}

func cookiesOf(e Entry) string {
	out := []string{}
	for _, line := range e.Cookies {
		if c, _, _ := strings.Cut(line, ";"); strings.Contains(c, "=") {
			out = append(out, c)
		}
	}
	return strings.Join(out, "; ")
}

// SetupPage counts a page an agent wants to read before the first plan. It is false when it read enough of them.
func (m *Manager) SetupPage(ctx context.Context, app string) (bool, error) {
	row, err := some(m.o.Store.Q.ServerAppGet(ctx, app))
	if err != nil {
		return false, err
	}
	if row != nil {
		if r, err := m.record(ctx, *row); err != nil || r.newest != nil {
			return true, err
		}
	}
	n, err := m.o.Store.Q.ServerAppSetupPage(ctx, db.ServerAppSetupPageParams{App: app, Most: MaxPages})
	return n > 0, err
}

func bit(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
