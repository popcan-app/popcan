package serverapps

import (
	"context"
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
	Begin(ctx context.Context, app, title string, kind SetupKind, wish string) (chat string, err error)
	// GoOn sends a fixed message. One the owner stopped goes on only when owner is set.
	GoOn(ctx context.Context, chat string, said SetupWord, code string, owner bool) error
	State(ctx context.Context, chat string) (ChatState, error)
}

// SetupWord is a fixed message to the agent of a setup.
type SetupWord string

const (
	SayGoOn    SetupWord = "go-on"
	SayRuns    SetupWord = "runs"
	SayFailed  SetupWord = "failed"
	SayRefused SetupWord = "refused"
)

// ServerAppLook is all an agent needs to know before its next step. Guide, Notes, Says and Links are of others.
type ServerAppLook struct {
	App       string           `json:"app"`
	Title     string           `json:"title"`
	Checked   Checked          `json:"checked,omitempty"`
	Installed bool             `json:"installed"`
	State     State            `json:"state,omitempty"`
	Code      string           `json:"code,omitempty"`
	File      string           `json:"file" enum:"kept,list,none"`
	Draft     *ServerAppPlan   `json:"draft,omitempty"`
	Facts     []ServerAppFact  `json:"facts"`
	Links     []ServerAppLink  `json:"links"`
	Recipe    bool             `json:"recipe"`
	Wish      string           `json:"wish,omitempty"`
	Report    *ServerAppReport `json:"report,omitempty"`
	Guide     string           `json:"-"`
	Notes     string           `json:"-"`
	Says      string           `json:"-"`
}

type ServerAppLink struct {
	Kind string `json:"kind" enum:"site,docs,source,licence"`
	URL  string `json:"url"`
}

// ServerAppForm is a form of a page of an app: names alone, no text of the page and no value.
type ServerAppForm struct {
	Method string           `json:"method"`
	Path   string           `json:"path"`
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

func (m *Manager) Setup(context.Context, string) (ServerAppSetup, error) {
	return ServerAppSetup{}, ErrNotBuilt
}

func (m *Manager) BeginSetup(context.Context, string, ServerAppSetupStart) (ServerAppSetup, error) {
	return ServerAppSetup{}, ErrNotBuilt
}

func (m *Manager) SetupLook(context.Context, string) (ServerAppLook, error) {
	return ServerAppLook{}, ErrNotBuilt
}

func (m *Manager) SetupFiles(context.Context, string) (ServerAppFiles, error) {
	return ServerAppFiles{}, ErrNotBuilt
}

func (m *Manager) SetupForms(context.Context, string, string) ([]ServerAppForm, error) {
	return nil, ErrNotBuilt
}

func (m *Manager) SetupSignIn(_ context.Context, _ string, r *Recipe, _ By) (RecipeTried, error) {
	if r != nil {
		if err := r.Check(); err != nil {
			return RecipeTried{}, err
		}
	}
	return RecipeTried{}, ErrNotBuilt
}

func (m *Manager) SetupCopy(context.Context, string, bool, By) (ServerAppCopyLook, error) {
	return ServerAppCopyLook{}, ErrNotBuilt
}

func (m *Manager) EndSetup(context.Context, string, string, ServerAppReport, string) (ServerAppSetup, error) {
	return ServerAppSetup{}, ErrNotBuilt
}
