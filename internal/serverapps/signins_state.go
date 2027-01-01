package serverapps

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// OneSignInState is how far the sign-in of an app with Popcan is.
type OneSignInState string

const (
	// OneSignInWaits is for the login of the owner's account (CodeOneAccount), or for an address (CodeOneAddress).
	OneSignInWaits OneSignInState = "waits"
	OneSignInOn    OneSignInState = "on"
	// OneSignInOwn is an app where the owner set up another one, or switched Popcan's off.
	OneSignInOwn OneSignInState = "own"
	// OneSignInElsewhere is an app on another server, from where it cannot ask Popcan.
	OneSignInElsewhere OneSignInState = "elsewhere"
	OneSignInFails     OneSignInState = "fails"
)

const (
	CodeOneAccount = "account"
	CodeOneAddress = CodeAddress
	// CodeOneWho: the app took the person of a sign-in for another one than their password does.
	CodeOneWho = "who"
)

type ServerAppSettingState string

const (
	SettingWanted ServerAppSettingState = "wanted"
	SettingBegun  ServerAppSettingState = "begun"
	SettingDone   ServerAppSettingState = "done"
	// SettingYours was there before Popcan came to it.
	SettingYours  ServerAppSettingState = "yours"
	SettingFailed ServerAppSettingState = "failed"
)

type ServerAppSetting struct {
	Name  string                `json:"name"`
	Says  string                `json:"says" doc:"What it is, plain text of the file"`
	State ServerAppSettingState `json:"state" enum:"wanted,begun,done,yours,failed" doc:"yours: the owner had it already, so nothing was changed"`
}

// ServerAppOneSignIn is how people get into an app with their Popcan, and what Popcan set up in it once.
type ServerAppOneSignIn struct {
	Way       spec.SignInWay     `json:"way,omitempty" enum:"oidc,accounts" doc:"oidc: the app asks Popcan who somebody is, and members have no password there. accounts: Popcan makes an account for each. Absent when the app has only first settings"`
	State     OneSignInState     `json:"state,omitempty" enum:"waits,on,own,elsewhere,fails" doc:"own: the owner set up another sign-in or switched this one off. elsewhere: the app is on another server. Absent before the first time"`
	Code      string             `json:"code" doc:"What it waits for, account or address, or why it failed"`
	Step      Step               `json:"step,omitempty" enum:"account,signin,people,settings" doc:"Where it failed"`
	Form      string             `json:"form" doc:"The address where the owner signs in with the password, empty while there is none"`
	Members   bool               `json:"members" doc:"Other people may open the app too"`
	Open      bool               `json:"open" doc:"People get in with their Popcan now, also when the last try to set it up failed"`
	NotJoined []string           `json:"notJoined" doc:"The names of people who have an account in the app that Popcan could not join with them, or whose name somebody else has in an app where Popcan makes the accounts"`
	Settings  []ServerAppSetting `json:"settings"`
	At        int64              `json:"at" doc:"When this changed last"`
}

type ServerAppArrange struct {
	Anew bool `json:"anew,omitempty" doc:"Begin as the first time, also where the owner has another sign-in in the app or switched this one off"`
}

// ArrangeService is the part of Service for the sign-in with Popcan and the first settings of an app.
type ArrangeService interface {
	// Arrange tries again what did not work.
	Arrange(ctx context.Context, app string, in ServerAppArrange, by By) (ServerJob, error)
}

func registerArrange(s *api.Server, svc ArrangeService, op operation) {
	api.Register(s, op("server-apps-arrange", http.MethodPost, "/{app}/arrange", "Set up the sign-in with Popcan and the first settings of an app again (owner only)", ""),
		func(ctx context.Context, in *struct {
			AppPath
			Body ServerAppArrange
		},
		) (*body[ServerJob], error) {
			return answer(svc.Arrange(ctx, in.App, in.Body, byOf(ctx)))
		})
}

func (m *Manager) Arrange(ctx context.Context, app string, in ServerAppArrange, by By) (ServerJob, error) {
	return m.orderArrange(ctx, app, in.Anew, by)
}
