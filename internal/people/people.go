// Package people is the contract of the people the owner lets into apps of the server.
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
	// ErrLast: a member without a passkey could not come back.
	ErrLast = errors.New("people: this is the only passkey")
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
	LastSeen int64    `json:"lastSeen"`
	Apps     []string `json:"apps" doc:"The apps they may open"`
	Logins   []string `json:"logins" doc:"The apps the owner gave them a sign-in of the app for"`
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
	Expires int64  `json:"expires" doc:"When the sign-in ends"`
}

type MyApp struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Icon    string `json:"icon"`
	Address string `json:"address"`
	Works   bool   `json:"works" doc:"It runs and can be opened now"`
	Login   bool   `json:"login" doc:"There is a sign-in of the app to show"`
}

type MyPasskey struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Created  int64  `json:"created"`
	LastUsed int64  `json:"lastUsed"`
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
}

// Service is all the API asks for. person is the id of the member who asks, who reaches nothing of anybody else.
type Service interface {
	// Member is api.MemberSignIns.
	Member(ctx context.Context, token string) (auth.Principal, error)

	List(ctx context.Context) ([]Person, error)
	// Invite makes a person with their first invitation.
	Invite(ctx context.Context, in PersonInput, apps []string) (PersonInvitation, error)
	// InviteAgain ends the invitation before it.
	InviteAgain(ctx context.Context, id string) (PersonInvitation, error)
	Update(ctx context.Context, id string, in PersonInput) (Person, error)
	SetApps(ctx context.Context, id string, apps []string) (Person, error)
	SetLogin(ctx context.Context, id, app string, in PersonLogin) error
	DeleteLogin(ctx context.Context, id, app string) error
	// SignOut ends every session of a person, and with them their doors.
	SignOut(ctx context.Context, id string) error
	Remove(ctx context.Context, id string) error

	// CheckInvite answers the name of who is invited.
	CheckInvite(ctx context.Context, v Visitor, token string) (string, error)
	BeginInvite(ctx context.Context, v Visitor, token string) (PersonCeremony, error)
	// FinishInvite uses the invitation up and signs in.
	FinishInvite(ctx context.Context, v Visitor, ceremony string, response json.RawMessage) (Signed, error)
	BeginSignIn(ctx context.Context, v Visitor) (PersonCeremony, error)
	FinishSignIn(ctx context.Context, v Visitor, ceremony string, response json.RawMessage) (Signed, error)

	Me(ctx context.Context, person, token string) (Me, error)
	Apps(ctx context.Context, person string) ([]MyApp, error)
	Login(ctx context.Context, person, app string) (PersonLogin, error)
	Passkeys(ctx context.Context, person string) ([]MyPasskey, error)
	BeginPasskey(ctx context.Context, person string, v Visitor, name string) (PersonCeremony, error)
	FinishPasskey(ctx context.Context, person string, v Visitor, ceremony string, response json.RawMessage) error
	RenamePasskey(ctx context.Context, person, id, name string) error
	DeletePasskey(ctx context.Context, person, id string) error
	SignOutMe(ctx context.Context, token string) error
}

// Apps is what people need to know of the apps. An app that is gone or has no page is left out.
type Apps interface {
	ForPeople(ctx context.Context, ids []string) ([]MyApp, error)
}
