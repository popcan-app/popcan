// Package catalogue is the contract of the places apps come from: F-Droid repositories, Google Play on the phone.
package catalogue

import (
	"context"
	"errors"
	"io"
)

// Reason says why a source cannot answer, as a word the panel turns into text.
type Reason string

const (
	ReasonLoading     Reason = "loading"
	ReasonUnreachable Reason = "unreachable"
	ReasonBroken      Reason = "broken"
	ReasonPhoneOff    Reason = "phone-off"
	ReasonOff         Reason = "off"
	ReasonUnsupported Reason = "unsupported"
	ReasonSignedOut   Reason = "signed-out"
	ReasonRefused     Reason = "refused"
	ReasonLimited     Reason = "rate-limited"
)

var Reasons = []Reason{ReasonLoading, ReasonUnreachable, ReasonBroken, ReasonPhoneOff, ReasonOff, ReasonUnsupported, ReasonSignedOut, ReasonRefused, ReasonLimited}

// UnavailableError is a source that cannot answer now. Nothing from the source itself is in it.
type UnavailableError struct{ Reason Reason }

func (e *UnavailableError) Error() string {
	return "catalogue: the source is unavailable: " + string(e.Reason)
}

func Unavailable(r Reason) error { return &UnavailableError{Reason: r} }

var (
	ErrNotFound  = errors.New("catalogue: no such app in this source")
	ErrInvalid   = errors.New("catalogue: invalid request")
	ErrNoReviews = errors.New("catalogue: this source has no reviews")
)

const (
	MaxPage        = 50
	MaxQuery       = 200
	MaxID          = 320
	MaxScreenshots = 24
	MaxVersions    = 60
	MaxBlocks      = 400
)

type Kind string

const (
	KindFDroid Kind = "fdroid"
	KindPlay   Kind = "play"
)

// Info describes the source without asking it for anything slow.
type Info struct {
	ID        string `json:"id"`
	Kind      Kind   `json:"kind" enum:"fdroid,play"`
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Reason    Reason `json:"reason,omitempty" enum:"loading,unreachable,broken,phone-off,off,unsupported,signed-out,refused,rate-limited" doc:"Why it cannot be used now"`
	Apps      int    `json:"apps,omitempty" doc:"How many apps it lists, when known"`
	CheckedAt int64  `json:"checkedAt,omitempty"`
	Reviews   bool   `json:"reviews" doc:"It has ratings and reviews"`
	Versions  bool   `json:"versions" doc:"Older versions can be chosen"`
}

// Picture is an address of the source. Only the reference leaves the server.
type Picture struct {
	URL string `json:"-"`
	Ref string `json:"ref,omitempty" doc:"For GET /api/v1/apps/pictures/{ref}?size=small|large; empty when there is no picture"`
}

type Entry struct {
	ID        string   `json:"id" doc:"What apps-store-app takes, only with the same source"`
	Source    string   `json:"source"`
	Package   string   `json:"package"`
	Name      string   `json:"name"`
	Summary   string   `json:"summary,omitempty"`
	Developer string   `json:"developer,omitempty"`
	Icon      Picture  `json:"icon"`
	Rating    float64  `json:"rating,omitempty" minimum:"0" maximum:"5"`
	Downloads string   `json:"downloads,omitempty" doc:"As the store writes it, such as 10M+"`
	Price     *Price   `json:"price,omitempty"`
	License   string   `json:"license,omitempty" doc:"As the source writes it, usually an SPDX id"`
	Size      int64    `json:"size,omitempty" doc:"Bytes to download for the suggested version, when the source says"`
	Warnings  []string `json:"warnings" doc:"Ids of anti-features"`
}

type Query struct {
	Text string
	Page string
	Size int
}

type Page struct {
	Items []Entry `json:"items"`
	Next  string  `json:"next,omitempty"`
}

// Block is a piece of a store text: never HTML, never a link.
type Block struct {
	Kind string `json:"kind" enum:"heading,paragraph,item"`
	Text string `json:"text"`
}

type AntiFeature struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason,omitempty"`
}

type Links struct {
	Website   string `json:"website,omitempty"`
	Source    string `json:"source,omitempty"`
	Issues    string `json:"issues,omitempty"`
	Changelog string `json:"changelog,omitempty"`
	Donate    string `json:"donate,omitempty"`
	Privacy   string `json:"privacy,omitempty"`
	Store     string `json:"store,omitempty" doc:"The page of the store itself"`
}

type Developer struct {
	Name    string `json:"name,omitempty"`
	Email   string `json:"email,omitempty"`
	Website string `json:"website,omitempty"`
	Address string `json:"address,omitempty"`
}

type Rating struct {
	Average float64  `json:"average" minimum:"0" maximum:"5"`
	Count   int64    `json:"count"`
	Stars   [5]int64 `json:"stars" doc:"How many gave one star, two, up to five"`
}

type Price struct {
	Free     bool   `json:"free"`
	Amount   string `json:"amount,omitempty" doc:"As the store writes it, with its currency"`
	Currency string `json:"currency,omitempty"`
}

type DataUse struct {
	Kind     string `json:"kind" enum:"collected,shared,security"`
	Name     string `json:"name"`
	Purpose  string `json:"purpose,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

// Version is one build. Suggested is the one the source offers when none is chosen.
type Version struct {
	Code        int64    `json:"code"`
	Name        string   `json:"name,omitempty"`
	Added       int64    `json:"added,omitempty"`
	Size        int64    `json:"size,omitempty"`
	MinSDK      int      `json:"minSdk,omitempty"`
	TargetSDK   int      `json:"targetSdk,omitempty"`
	ABIs        []string `json:"abis"`
	Signers     []string `json:"signers"`
	Permissions []string `json:"permissions"`
	Beta        bool     `json:"beta,omitempty"`
	Fits        bool     `json:"fits" doc:"This phone can run it"`
	Suggested   bool     `json:"suggested,omitempty"`
	WhatsNew    []Block  `json:"whatsNew"`
}

// App is a store page. A pointer that is missing means the source does not say, which is not the same as no.
type App struct {
	Entry
	Description    []Block       `json:"description"`
	WhatsNew       []Block       `json:"whatsNew"`
	Screenshots    []Picture     `json:"screenshots"`
	AntiFeatures   []AntiFeature `json:"antiFeatures"`
	Categories     []string      `json:"categories"`
	Links          Links         `json:"links"`
	By             Developer     `json:"by"`
	Ratings        *Rating       `json:"ratings,omitempty"`
	AgeRating      string        `json:"ageRating,omitempty"`
	Ads            *bool         `json:"ads,omitempty"`
	InAppPurchases *string       `json:"inAppPurchases,omitempty" doc:"The price range as the store writes it; empty when there are none"`
	DataSafety     []DataUse     `json:"dataSafety" doc:"What the developer declares; only Google Play has it"`
	Installable    bool          `json:"installable"`
	NotInstallable string        `json:"notInstallable,omitempty" enum:"country,device,paid,removed,no-version,other" doc:"Why the store does not offer it"`
	Added          int64         `json:"added,omitempty"`
	Updated        int64         `json:"updated,omitempty"`
	Versions       []Version     `json:"versions" doc:"Newest first; a store that only offers the newest has one"`
}

type Review struct {
	Author  string `json:"author"`
	Stars   int    `json:"stars" minimum:"1" maximum:"5"`
	At      int64  `json:"at,omitempty"`
	Text    string `json:"text,omitempty"`
	Reply   string `json:"reply,omitempty"`
	Helpful int64  `json:"helpful,omitempty"`
}

type ReviewPage struct {
	Items []Review `json:"items"`
	Next  string   `json:"next,omitempty"`
}

// Source answers with what it knows, capped and cleaned. Every answer may be a UnavailableError.
type Source interface {
	Info(ctx context.Context) Info
	Search(ctx context.Context, q Query) (Page, error)
	App(ctx context.Context, id string) (App, error)
	// Reviews answers ErrNoReviews when Info.Reviews is false.
	Reviews(ctx context.Context, id, page string) (ReviewPage, error)
}

// Download is one version's file. Body ends after Size bytes, whose digest the caller checks.
type Download struct {
	Package string
	Version Version
	SHA256  string
	Size    int64
	Body    io.ReadCloser
}

// Downloader is a source whose files Popcan brings to the phone. versionCode 0 is the suggested one.
type Downloader interface {
	Open(ctx context.Context, id string, versionCode int64) (Download, error)
}

// Order is one install. Asked again with the same ID it goes on with what the phone is doing for it already.
type Order struct {
	ID          string
	Package     string
	VersionCode int64
	// Signers are what the owner saw; a file signed by nobody of them is refused.
	Signers []string
	// Users are the Android profiles that get the app. None means those that have it.
	Users []int
	// Held leaves the app without the permissions Popcan gives new apps.
	Held bool
}

type Progress struct {
	Received int64
	Total    int64
	// Fixed says that the install can no longer be stopped.
	Fixed bool
}

// Installed is what the phone has now, which is newer than ordered when the store moved on in between.
type Installed struct {
	VersionCode int64
	VersionName string
	Size        int64
}

// RefusedError is an install the phone or the store refused, as a code.
type RefusedError struct{ Code string }

func (e *RefusedError) Error() string { return "catalogue: the install was refused: " + e.Code }

// ErrInterrupted is an install the phone no longer knows, as after a restart. It can be ordered again.
var ErrInterrupted = errors.New("catalogue: the phone forgot the install")

// ErrStop is the cause of a context whose end stops the install. Any other end leaves it to the phone, where the same order
// finds it later.
var ErrStop = errors.New("catalogue: the install is to stop")

// Installer is a source whose own app on the phone installs. Install returns when that ended. One that is stopped when it is
// fixed already goes on, so a result without an error means the app is there in any case.
type Installer interface {
	Install(ctx context.Context, o Order, report func(Progress)) (Installed, error)
}
