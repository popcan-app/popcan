package appposts

import (
	"context"
	"time"
)

// ProofWait is how long a test may take to arrive.
const ProofWait = time.Minute

type State string

const (
	// Wanted and Begun are kept apart so that what was cut off is done again. The panel sees both as Begun.
	Wanted State = "wanted"
	Begun  State = "begun"
	// Waiting is set up, without a test that could prove it.
	Waiting State = "waiting"
	Working State = "working"
	Failed  State = "failed"
	Yours   State = "yours"
	// Hand is open for what the owner enters in the app.
	Hand State = "hand"

	// The rest is never kept. New was not set up yet, None sends nothing, Elsewhere is on another machine.
	New       State = "new"
	None      State = "none"
	Elsewhere State = "elsewhere"
)

type Why string

const (
	// WhySilent is a test that did not arrive, WhyRefused an app that did not take a step.
	WhySilent  Why = "silent"
	WhyRefused Why = "refused"
)

type Way struct {
	State State
	Why   Why
	Tried time.Time
	Came  time.Time
}

// Ways is how far the messages and the mail of each app are. Whoever sets an app up writes it.
type Ways interface {
	// Way has the state New for an app that was never set up.
	Way(ctx context.Context, app string, kind Kind) (Way, error)
	// SetWay refuses Working, which only something that arrived makes, and the states that are never kept.
	SetWay(ctx context.Context, app string, kind Kind, state State, why Why) error
	// Prove runs try and waits up to ProofWait for anything of this kind from the app. What comes meanwhile is kept, without a
	// row in the Inbox and without a push. It leaves the way as Working or Failed and says whether something came. An error of
	// try is handed back and leaves WhyRefused.
	Prove(ctx context.Context, app string, kind Kind, try func(context.Context) error) (bool, error)
}

// Offer is what Popcan can do about one kind: set it up, and have the app send a test.
type Offer struct{ Sets, Tests bool }

type App struct {
	ID, Title, IconPath string
	// Login is what the owner signs in with there, if Popcan knows.
	Login string
	// Own are the addresses the app opens at, each scheme, host and port. A link opens only when it begins with one of them.
	Own []string
	// Here is an app on the main machine, Pack one whose pack says what it sends.
	Here, Pack     bool
	Messages, Mail Offer
}

// Apps is what the store asks of whatever runs the apps.
type Apps interface {
	// App is ErrNoApp for one that is not there.
	App(ctx context.Context, id string) (App, error)
	// Setup and Try answer with the id of a job of server apps. Setup opens the ways of an app, which restarts it, and does
	// what its pack says. Try sends the tests there are.
	Setup(ctx context.Context, app string) (job string, err error)
	Try(ctx context.Context, app string) (job string, err error)
}
