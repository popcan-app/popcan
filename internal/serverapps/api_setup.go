package serverapps

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
)

const (
	MaxWish      = 1000
	MaxReport    = 8
	MaxReportRow = 160
	MaxGuide     = 4000
	// MaxRounds is how often a setup goes on by itself without a word of the owner.
	MaxRounds = 5
	// MaxPages is how many pages an agent reads before the first plan of a setup.
	MaxPages = 6
)

type SetupKind string

const (
	SetupInstall SetupKind = "install"
	SetupFurther SetupKind = "further"
)

type SetupState string

const (
	SetupNone    SetupState = "none"
	SetupWorking SetupState = "working"
	SetupWaits   SetupState = "waits"
	SetupStopped SetupState = "stopped"
	SetupDone    SetupState = "done"
)

// SetupWhy says why no setup can begin, or why one stands still.
type SetupWhy string

const (
	WhyAgent  SetupWhy = "agent"
	WhyRights SetupWhy = "rights"
	WhyBudget SetupWhy = "budget"
	WhyFull   SetupWhy = "full"
	WhyKept   SetupWhy = "kept"
	WhySecure SetupWhy = "secure"
	WhyBroken SetupWhy = "broken"
	WhyOwner  SetupWhy = "owner"
	WhySteps  SetupWhy = "steps"
	WhyRounds SetupWhy = "rounds"
	WhyError  SetupWhy = "error"
)

type FactCode string

const (
	FactRuns   FactCode = "runs"
	FactDoor   FactCode = "door"
	FactSecure FactCode = "secure"
	FactOwned  FactCode = "owned"
	FactSignIn FactCode = "signin"
	FactFrame  FactCode = "frame"
	FactCopy   FactCode = "copy"
	FactTrial  FactCode = "trial"
)

type FactState string

const (
	FactWorks   FactState = "works"
	FactLikely  FactState = "likely"
	FactFails   FactState = "fails"
	FactUnknown FactState = "unknown"
	// FactOff is not there and need not be, such as the sign-in of an app without accounts.
	FactOff FactState = "off"
)

// ServerAppFact is what Popcan itself found, never the word of an agent.
type ServerAppFact struct {
	Code  FactCode  `json:"code" enum:"runs,door,secure,owned,signin,frame,copy,trial"`
	State FactState `json:"state" enum:"works,likely,fails,unknown,off" doc:"likely is a guess of Popcan nobody has seen yet"`
	Why   string    `json:"why,omitempty" doc:"A code that says more"`
}

type OfferKind string

const (
	OfferWidget     OfferKind = "widget"
	OfferService    OfferKind = "service"
	OfferConnection OfferKind = "connection"
)

type ServerAppSetupOffer struct {
	Kind OfferKind `json:"kind" enum:"widget,service,connection"`
	Text string    `json:"text" maxLength:"160"`
}

// ServerAppReport is the list an agent ends a setup with, plain text in its own words.
type ServerAppReport struct {
	Works  []string              `json:"works" maxItems:"8"`
	Fails  []string              `json:"fails" maxItems:"8"`
	Left   []string              `json:"left" maxItems:"8" doc:"What only the owner can do"`
	Offers []ServerAppSetupOffer `json:"offers" maxItems:"3"`
	By     string                `json:"by" doc:"The agent that wrote it, empty when only Popcan did"`
	Proved []ServerAppProved     `json:"proved,omitempty" doc:"What Popcan did and proved itself; the panel has the words"`
	At     int64                 `json:"at"`
}

type ServerAppSetup struct {
	Can    bool             `json:"can" doc:"A press starts or goes on with it now"`
	Cannot SetupWhy         `json:"cannot,omitempty" enum:"agent,rights,budget,full,kept,secure,broken" doc:"Why not; absent when it can"`
	Own    bool             `json:"own" doc:"A press without a wish needs no agent: Popcan does all of it and calls one only when a step fails"`
	NoWish SetupWhy         `json:"noWish,omitempty" enum:"agent,rights,budget,full" doc:"Why nobody could take a wish now; absent when an agent can"`
	Kind   SetupKind        `json:"kind" enum:"install,further" doc:"further sets up an app that is installed; nothing is installed again"`
	State  SetupState       `json:"state" enum:"none,working,waits,stopped,done" doc:"waits: the owner has to say something"`
	Why    SetupWhy         `json:"why,omitempty" enum:"owner,budget,steps,rounds,error" doc:"Why it stopped"`
	Chat   string           `json:"chat,omitempty"`
	Plan   string           `json:"plan,omitempty" doc:"The hash of the plan that waits for the owner's yes"`
	Began  int64            `json:"began"`
	Ended  int64            `json:"ended"`
	Facts  []ServerAppFact  `json:"facts" doc:"What Popcan checked itself"`
	Report *ServerAppReport `json:"report,omitempty" doc:"The last one; the words of an agent"`
	Guide  string           `json:"guide,omitempty" doc:"What the last setup noted for the next one; plain text of an agent"`
}

type ServerAppSetupStart struct {
	Wish string `json:"wish,omitempty" maxLength:"1000" doc:"What the owner wants of it, in their own words"`
}

// SetupService is the part of Service for setting an app up with an agent. An app needs no row for it: the name of one of
// the lists is enough. What a chat may call takes the app of that chat alone.
type SetupService interface {
	Setup(ctx context.Context, app string) (ServerAppSetup, error)
	// BeginSetup answers the setup that goes on already, goes on with one that stopped, or begins one.
	BeginSetup(ctx context.Context, app string, in ServerAppSetupStart) (ServerAppSetup, error)
	SetupLook(ctx context.Context, app string) (ServerAppLook, error)
	// SetupFiles is the file Popcan already has: the last one kept, else the one of a list.
	// The text is its version, the base of an edit, and empty for a list.
	SetupFiles(ctx context.Context, app string) (ServerAppFiles, string, error)
	// SetupText is one of the files beside it, without the passwords of the app. ErrNoText: it is not text.
	SetupText(ctx context.Context, app, path string) (ServerAppText, error)
	// SetupPage counts a page an agent wants to read before the first plan, and is false once it read MaxPages.
	SetupPage(ctx context.Context, app string) (bool, error)
	SetupForms(ctx context.Context, app, page string) ([]ServerAppForm, error)
	// SetupSignIn tries a recipe and keeps it once it worked; nil lets Popcan guess one.
	SetupSignIn(ctx context.Context, app string, r *Recipe, by By) (RecipeTried, error)
	SetupCopy(ctx context.Context, app string, try bool, by By) (ServerAppCopyLook, error)
	// EndSetup keeps the report and the guide of the setup this chat works on.
	EndSetup(ctx context.Context, app, chat string, r ServerAppReport, guide string) (ServerAppSetup, error)
}

func registerSetup(s *api.Server, svc SetupService, op operation) {
	api.Register(s, op("server-apps-setup-get", http.MethodGet, "/{app}/setup", "How far the setup of an app is, what Popcan checked itself and the last report (owner only)", ""),
		func(ctx context.Context, in *AppPath) (*body[ServerAppSetup], error) {
			return answer(svc.Setup(ctx, in.App))
		})
	api.Register(s, op("server-apps-setup", http.MethodPost, "/{app}/setup", "Set an app up, or go on with that; answers the chat (owner only)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Body ServerAppSetupStart
		},
		) (*body[ServerAppSetup], error) {
			return answer(svc.BeginSetup(ctx, in.App, in.Body))
		})
}
