package appposts

import "context"

type Place string

const (
	Phone Place = "phone"
	Inbox Place = "inbox"
	Off   Place = "off"
)

// Owner and Unknown stand where a person has their id.
const (
	Owner   = ""
	Unknown = "?"
)

// ServerAppMessages is the part "Messages and mail" on the page of an app.
type ServerAppMessages struct {
	Place    Place           `json:"place" enum:"phone,inbox,off" doc:"Where they reach the owner: the Inbox and the phone, the Inbox alone, or nowhere. Mail can be read under Mail whatever this is"`
	Messages AppPostWay      `json:"messages"`
	Mail     AppPostWay      `json:"mail"`
	People   []AppPostReader `json:"people" doc:"Everybody who may use the app, the owner first, and whether they get its messages. A mail goes to whom it is written to"`
	Hand     *AppPostHand    `json:"hand,omitempty" doc:"What the owner enters in the app; only for an app whose pack does not do it"`
}

type AppPostWay struct {
	State State `json:"state" enum:"none,elsewhere,new,begun,waiting,working,failed,yours,hand" doc:"none: the app sends nothing of this kind. elsewhere: it is on another machine and cannot write to Popcan. new: not set up yet, server-apps-messages-setup does it. begun: Popcan is setting it up. waiting: set up, nothing came yet. working: something came. failed: see why. yours: the owner set it up and Popcan changes nothing. hand: open, waits for what the owner enters in the app"`
	Why   Why   `json:"why,omitempty" enum:"silent,refused" doc:"Why it failed. silent: the app sent a test and nothing came within a minute. refused: the app did not take the settings"`
	Tests bool  `json:"tests" doc:"Popcan can have the app send a test"`
	Came  int64 `json:"came,omitempty" doc:"When the last one came, in seconds"`
	Tried int64 `json:"tried,omitempty" doc:"When Popcan last tried it, in seconds"`
}

type AppPostReader struct {
	ID   string `json:"id" doc:"Empty is the owner"`
	Name string `json:"name"`
	On   bool   `json:"on"`
}

type AppPostHand struct {
	Messages string `json:"messages" doc:"The address of a Gotify server"`
	Token    string `json:"token" doc:"Any text will do"`
	Priority int    `json:"priority"`
	MailHost string `json:"mailHost"`
	MailPort int    `json:"mailPort"`
	MailTo   string `json:"mailTo"`
}

type ServerAppMessagesChange struct {
	Place  Place     `json:"place,omitempty" enum:"phone,inbox,off"`
	People *[]string `json:"people,omitempty" maxItems:"200" doc:"Everybody who gets the messages from now on. Empty text is the owner"`
}

type AppPostJob struct {
	Job string `json:"job" doc:"For server-jobs-get"`
}

// AppPost is one message or mail for one recipient.
type AppPost struct {
	ID        string       `json:"id"`
	App       string       `json:"app"`
	AppTitle  string       `json:"appTitle"`
	IconPath  string       `json:"iconPath,omitempty" doc:"As in server-apps-list"`
	Kind      Kind         `json:"kind" enum:"message,mail"`
	For       AppPostFor   `json:"for"`
	At        int64        `json:"at" doc:"When it came last, in seconds"`
	Hidden    bool         `json:"hidden" doc:"It is for somebody else. Nothing of what it says is in this answer, not even that it has a code or a link"`
	Shown     int64        `json:"shown,omitempty" doc:"When the owner opened this mail of somebody else, in seconds"`
	Until     int64        `json:"until" doc:"When Popcan deletes it, in seconds"`
	Unread    bool         `json:"unread"`
	Important bool         `json:"important"`
	Times     int64        `json:"times" doc:"How often the same came within 10 minutes; 0 when hidden"`
	Title     string       `json:"title"`
	Text      string       `json:"text" doc:"Untrusted words of an app, without the code and the link"`
	Code      string       `json:"code,omitempty"`
	Link      *AppPostLink `json:"link,omitempty"`
	Risk      string       `json:"risk,omitempty" enum:"reset,payment,device,email" doc:"What to warn of before the link is opened"`
}

type AppPostFor struct {
	Who     Who    `json:"who" enum:"you,person,unknown"`
	Person  string `json:"person,omitempty"`
	Name    string `json:"name,omitempty"`
	Address string `json:"address,omitempty" doc:"With unknown, the address the mail was written to"`
}

type Who string

const (
	You     Who = "you"
	Person  Who = "person"
	Nobodys Who = "unknown"
)

type AppPostLink struct {
	URL  string `json:"url"`
	Host string `json:"host"`
	Kind string `json:"kind" enum:"confirm,magic,reset,other"`
	Own  bool   `json:"own" doc:"It leads to the app itself. Only then the panel opens it"`
}

// Hide is all that anybody but the recipient gets. What is not named here stays away, a new field too.
func (p AppPost) Hide() AppPost {
	out := AppPost{
		ID: p.ID, App: p.App, AppTitle: p.AppTitle, IconPath: p.IconPath, Kind: p.Kind, For: p.For, At: p.At, Hidden: true, Shown: p.Shown, Until: p.Until,
	}
	if out.For.Who != Nobodys {
		out.For.Address = ""
	}
	return out
}

type AppPostList struct {
	Items   []AppPost `json:"items"`
	Next    string    `json:"next,omitempty"`
	Count   int64     `json:"count" doc:"How often the app wrote on the day asked for; 0 without an app and a day"`
	LeftOut int64     `json:"leftOut" doc:"How many of them were only counted"`
}

type Query struct {
	App    string
	Kind   Kind
	Day    string
	Cursor string
	Limit  int
}

// Service is what the operations ask. The owner never gets what a message said to somebody else, nor that it came; of a mail
// for somebody else they get what Hide leaves.
type Service interface {
	Page(ctx context.Context, app string) (ServerAppMessages, error)
	Change(ctx context.Context, app string, in ServerAppMessagesChange) (ServerAppMessages, error)
	Setup(ctx context.Context, app string) (AppPostJob, error)
	Try(ctx context.Context, app string) (AppPostJob, error)

	List(ctx context.Context, q Query) (AppPostList, error)
	Get(ctx context.Context, id string) (AppPost, error)
	Read(ctx context.Context, id string) error
	Delete(ctx context.Context, id string) error
	// Show hands out a mail of somebody else and writes that into the history.
	Show(ctx context.Context, id string) (AppPost, error)
	// Whose says whose an unknown address is, for this mail and every later one of the app, and writes it into the history.
	Whose(ctx context.Context, id, person string) (AppPost, error)

	// These answer ErrNotFound for what is not this person's, or is from an app they may not use any more.
	Mine(ctx context.Context, person, cursor string, limit int) (AppPostList, error)
	GetMine(ctx context.Context, person, id string) (AppPost, error)
	ReadMine(ctx context.Context, person, id string) error
	DeleteMine(ctx context.Context, person, id string) error
}
