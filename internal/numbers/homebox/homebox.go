package homebox

import (
	"context"
	"errors"
)

// Built says that the parts behind the operations are there; without them the panel shows nothing.
const Built = true

var (
	ErrNotBuilt = errors.New("homebox: not built")
	ErrNotFound = errors.New("homebox: not found")
	ErrInvalid  = errors.New("homebox: invalid input")
	ErrFull     = errors.New("homebox: too many services")
	ErrExists   = errors.New("homebox: this box is connected already")
	ErrBusy     = errors.New("homebox: a telephone is being made")
)

type Step string

const (
	StepSignIn  Step = "sign-in"
	StepUser    Step = "user"
	StepNumbers Step = "numbers"
	StepSMS     Step = "sms"
	StepPhone   Step = "phone"
	StepCalls   Step = "calls"
)

type State string

const (
	StateOpen    State = "open"
	StateRunning State = "running"
	StateWaiting State = "waiting"
	StateDone    State = "done"
	StateNone    State = "none"
	StateFailed  State = "failed"
)

// These are the faults the package fritzbox does not know.
const (
	FaultSIP    = "sip"
	FaultSecret = "secret"
	FaultNumber = "number"
	// FaultPhoneGone is a telephone somebody removed on the box.
	FaultPhoneGone = "phone-gone"
	// FaultOwner is a user of Popcan's own that was not made to the end; it needs the administrator's password again.
	FaultOwner = "owner"
)

type NumbersBoxInput struct {
	Name     string `json:"name,omitempty" maxLength:"100"`
	Address  string `json:"address" maxLength:"253" doc:"A name or an address in the home network, such as fritz.box or 192.168.178.1"`
	User     string `json:"user,omitempty" maxLength:"64" doc:"Only when the box does not say who its one user is (fault user-name), or with keep"`
	Password string `json:"password" maxLength:"128" doc:"Of an administrator of the box. Popcan makes a user of its own with it and forgets it"`
	Keep     bool   `json:"keep,omitempty" doc:"Keep this user and password in Stash in place of a user of Popcan's own, for a box that lets it make none"`
}

type NumbersBoxChange struct {
	Name        string `json:"name,omitempty" maxLength:"100"`
	Address     string `json:"address,omitempty" maxLength:"253"`
	User        string `json:"user,omitempty" maxLength:"64"`
	Password    string `json:"password,omitempty" maxLength:"128" doc:"Of an administrator, to make or renew the user of Popcan's own; it is not stored, except with keep. Empty keeps the sign-in"`
	Keep        bool   `json:"keep,omitempty" doc:"Keep this user and password in Stash in place of a user of Popcan's own"`
	Certificate string `json:"certificate,omitempty" pattern:"^([0-9a-f]{64})?$" doc:"The offered certificate the owner accepts; needs a recent sign-in"`
}

type NumbersBoxPhoneInput struct {
	Number string `json:"number" maxLength:"40" doc:"The number as the box names it"`
	Full   string `json:"full,omitempty" maxLength:"40" doc:"The same number with its country, needed when the box does not say it"`
}

type NumbersBoxConfirmInput struct {
	Way    string `json:"way" enum:"phone,code,press"`
	Secret string `json:"secret,omitempty" maxLength:"2048" doc:"The secret of the authenticator app or its otpauth link, for the way code; empty keeps the stored one"`
}

type NumbersBox struct {
	ID          string `json:"id" doc:"The id of the account of Numbers"`
	Name        string `json:"name"`
	Address     string `json:"address"`
	User        string `json:"user"`
	Own         bool   `json:"own" doc:"The user is Popcan's own, made with the password of an administrator"`
	Certificate string `json:"certificate" doc:"SHA-256 of the certificate the box is known by, in hex"`
	Offered     string `json:"offered,omitempty" doc:"SHA-256 of another certificate it shows now; nothing is sent to it before the owner accepts that"`
	Plain       bool   `json:"plain" doc:"The box had no TLS for its pages at the first contact, so SMS cross the home network readable"`

	Steps   []NumbersBoxStep   `json:"steps" doc:"In their order"`
	Numbers []NumbersBoxNumber `json:"numbers"`
	Confirm NumbersBoxConfirm  `json:"confirm"`
}

type NumbersBoxStep struct {
	Step  string `json:"step" enum:"sign-in,user,numbers,sms,phone,calls"`
	State string `json:"state" enum:"open,running,waiting,done,none,failed" doc:"waiting is for a press at the box, none that the box does not have this"`
	Fault string `json:"fault,omitempty" enum:"address,away,certificate,apps-off,auth,sign-in-blocked,rights,old,box,refused,input,no-sms,phones-full,users-full,user-name,clock,codes,confirm-off,confirm-nobody,confirm-busy,confirm-expired,confirm-held,confirm-blocked,sip,secret,number,phone-gone,owner"`
	Until int64  `json:"until,omitempty" doc:"When the press runs out, or when it can be tried again"`
}

type NumbersBoxNumber struct {
	Number string `json:"number" doc:"As the box names it"`
	Full   string `json:"full,omitempty" doc:"With its country; missing when the owner has to say it"`
	SIM    bool   `json:"sim" doc:"The number of the SIM card in the box, which alone has SMS"`
	Line   string `json:"line,omitempty"`
	Phone  string `json:"phone" enum:"none,making,ready" doc:"Popcan's own telephone on the box for this number"`
	Trunk  string `json:"trunk,omitempty" doc:"The SIP account of that telephone"`
}

type NumbersBoxConfirm struct {
	On        bool   `json:"on" doc:"The box has its second confirmation on, without which it sends no SMS"`
	Way       string `json:"way" enum:"phone,code,press"`
	HasCode   bool   `json:"hasCode" doc:"The secret of an authenticator app is stored"`
	NoCode    string `json:"noCode,omitempty" enum:"clock,codes" doc:"Why the user of Popcan's own got no codes: the clock of the box is wrong, or the box did not take them"`
	HeldUntil int64  `json:"heldUntil,omitempty" doc:"Two confirmations failed, and Popcan starts no more before this, because the box would lock"`
	PressBy   int64  `json:"pressBy,omitempty" doc:"The box waits for a press of any of its buttons until then"`
}

// Service sets a box up and keeps it. Every method answers the box as it is now; what takes longer goes on behind it.
type Service interface {
	Create(ctx context.Context, in NumbersBoxInput) (NumbersBox, error)
	Get(ctx context.Context, id string) (NumbersBox, error)
	Update(ctx context.Context, id string, in NumbersBoxChange) (NumbersBox, error)
	Refresh(ctx context.Context, id string) (NumbersBox, error)
	MakePhone(ctx context.Context, id string, in NumbersBoxPhoneInput) (NumbersBox, error)
	StopPhone(ctx context.Context, id string) (NumbersBox, error)
	SetConfirm(ctx context.Context, id string, in NumbersBoxConfirmInput) (NumbersBox, error)
}
