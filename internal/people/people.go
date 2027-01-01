// Package people is the people the owner lets into apps of the server.
package people

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
)

const MaxPeople = 100

var (
	ErrNotFound = errors.New("people: no such person, app, passkey or sign-in")
	ErrInvalid  = errors.New("people: this cannot be used")
	ErrLimit    = errors.New("people: too many people or passkeys")
	// ErrOld is a sign-in too long ago for a new passkey.
	ErrOld = errors.New("people: this sign-in is too old")
	// ErrLast: a member without a passkey could not come back.
	ErrLast = errors.New("people: this is the only passkey")
	// ErrMade: nobody else knows the password of an account Popcan made.
	ErrMade = errors.New("people: Popcan made this account")
)

// Person is somebody the owner invited.
type Person struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Created int64  `json:"created"`
	// Invited is until when an unused invitation works, 0 without one.
	Invited  int64    `json:"invited"`
	Passkeys int      `json:"passkeys" doc:"Without one the person has not come yet"`
	Since    int64    `json:"since" doc:"When the oldest of their passkeys was made, 0 without one"`
	LastSeen int64    `json:"lastSeen" doc:"To the minute, 0 before they came"`
	Apps     []string `json:"apps" doc:"The apps they may open"`
	// Accounts has no app that gives them none and that the owner gave no sign-in for.
	Accounts []PersonAccount `json:"accounts" doc:"Their accounts inside the apps"`
}

type AccountState string

const (
	// AccountItself is one the app or Popcan makes for everybody, at the first opening at the latest.
	AccountItself AccountState = "itself"
	// AccountJoined is one the owner gave the sign-in of, and the app knows the person by Popcan too.
	AccountJoined AccountState = "joined"
	// AccountApart is one the owner gave the sign-in of, which Popcan could not join: only an opening from Popcan gets in there.
	AccountApart AccountState = "apart"
	// AccountTaken is one Popcan could not make, since somebody else has the name in the app. Nobody gets in by it.
	AccountTaken AccountState = "taken"
	// AccountGiven is one the owner gave the sign-in of, and nobody else has to know of it.
	AccountGiven AccountState = "given"
)

type PersonAccount struct {
	App   string       `json:"app"`
	State AccountState `json:"state" enum:"itself,joined,apart,taken,given" doc:"itself: made for them without the owner. joined: the owner gave the sign-in, and the person gets in with Popcan. apart: the owner gave the sign-in and it is not joined, so they get in only from their list of apps. taken: Popcan could not make it, because somebody else has the name in the app, and the person does not get in. given: the owner gave the sign-in"`
}

type PersonInput struct {
	Name  string `json:"name" minLength:"1" maxLength:"80"`
	Email string `json:"email,omitempty" maxLength:"254"`
}

type PersonInvitation struct {
	Person  Person `json:"person"`
	Token   string `json:"token" doc:"Opens /invite#<token> once; it is shown only here"`
	Expires int64  `json:"expires"`
}

type PersonLogin struct {
	Login    string `json:"login" minLength:"1" maxLength:"254"`
	Password string `json:"password" minLength:"1" maxLength:"1024"`
}

type Me struct {
	Person  string `json:"person"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Host    string `json:"host" doc:"The name of the owner, who shares the apps"`
	Expires int64  `json:"expires" doc:"When the sign-in ends"`
}

type MyApp struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Icon    string `json:"icon"`
	Address string `json:"address"`
	Works   bool   `json:"works" doc:"It runs and can be opened now"`
	Login   bool   `json:"login" doc:"There is a sign-in of the app to show"`
	// Pages are those of an app with several.
	Pages []MyAppPage `json:"pages,omitempty" doc:"What it opens, the main page last; absent for an app with one page"`
}

type MyAppPage struct {
	Service string `json:"service"`
	Title   string `json:"title"`
	Program string `json:"program,omitempty" doc:"The name of the program behind it, absent when no pack says it"`
	Path    string `json:"path" doc:"Where the panel opens it, a path of this server"`
	Up      bool   `json:"up" doc:"It can be opened now"`
}

type MyPasskey struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Created  int64  `json:"created"`
	LastUsed int64  `json:"lastUsed"`
}

type MySession struct {
	UserAgent string `json:"userAgent"`
	Created   int64  `json:"created"`
	LastUsed  int64  `json:"lastUsed"`
	Here      bool   `json:"here" doc:"The browser that asks"`
}

// Invited is what an invitation says before it is used.
type Invited struct {
	Name  string   `json:"name"`
	Host  string   `json:"host" doc:"The name of the owner, who invites"`
	Apps  []string `json:"apps" doc:"The titles of the apps they may open"`
	Again bool     `json:"again" doc:"They were here before and make a new passkey"`
}

type PersonCeremony struct {
	Ceremony string          `json:"ceremony"`
	Options  json.RawMessage `json:"options"`
}

// Signed is a new session of a member. Token goes into the cookie and nowhere else.
type Signed struct {
	Token   string
	Expires time.Time
}

// Visitor is where a request without a session comes from.
type Visitor struct {
	RP        auth.RP
	Name      string
	UserAgent string
	// Session is the member's sign-in this browser had until now. The next one replaces it.
	Session string
}

// Service is all the API asks for. person is the id of the member who asks, who reaches nothing of anybody else.
type Service interface {
	// Member is api.MemberSignIns.
	Member(ctx context.Context, token string) (auth.Principal, error)

	List(ctx context.Context) ([]Person, error)
	// Invite makes a person with their first invitation.
	Invite(ctx context.Context, in PersonInput, apps []string) (PersonInvitation, error)
	// InviteAgain is for a lost link or passkey: the link before it, every passkey and every session end.
	InviteAgain(ctx context.Context, id string) (PersonInvitation, error)
	Update(ctx context.Context, id string, in PersonInput) (Person, error)
	SetApps(ctx context.Context, id string, apps []string) (Person, error)
	SetLogin(ctx context.Context, id, app string, in PersonLogin) error
	DeleteLogin(ctx context.Context, id, app string) error
	// SignOut ends every session of a person, and with them their doors.
	SignOut(ctx context.Context, id string) error
	Remove(ctx context.Context, id string) error

	CheckInvite(ctx context.Context, v Visitor, token string) (Invited, error)
	BeginInvite(ctx context.Context, v Visitor, token string) (PersonCeremony, error)
	// FinishInvite uses the invitation up and signs in.
	FinishInvite(ctx context.Context, v Visitor, ceremony string, response json.RawMessage) (Signed, error)
	BeginSignIn(ctx context.Context, v Visitor) (PersonCeremony, error)
	FinishSignIn(ctx context.Context, v Visitor, ceremony string, response json.RawMessage) (Signed, error)

	Me(ctx context.Context, person, token string) (Me, error)
	Apps(ctx context.Context, person string) ([]MyApp, error)
	Login(ctx context.Context, person, app string) (PersonLogin, error)
	Passkeys(ctx context.Context, person string) ([]MyPasskey, error)
	// Recent refuses with ErrOld when the person signed in here too long ago to add a passkey.
	Recent(ctx context.Context, person, token string) error
	BeginPasskey(ctx context.Context, person string, v Visitor, name string) (PersonCeremony, error)
	FinishPasskey(ctx context.Context, person, token string, v Visitor, ceremony string, response json.RawMessage) error
	RenamePasskey(ctx context.Context, person, id, name string) error
	// DeletePasskey ends every session of the person but the one that asks: nobody knows which one the passkey made.
	DeletePasskey(ctx context.Context, person, token, id string) error
	Sessions(ctx context.Context, person, token string) ([]MySession, error)
	SignOutOthers(ctx context.Context, person, token string) error
	SignOutMe(ctx context.Context, token string) error
}

// Accounts is how an app comes to an account for each person. Ask: it asks Popcan who somebody is. Make: Popcan makes one for
// them. On is false while that does not work.
type Accounts struct{ Ask, Make, On bool }

// Apps is what people need to know of the apps. An app that is gone or has no page is left out.
type Apps interface {
	ForPeople(ctx context.Context, ids []string) ([]MyApp, error)
	// Accounts leaves out apps that give nobody an account.
	Accounts(ctx context.Context, ids []string) (map[string]Accounts, error)
}
