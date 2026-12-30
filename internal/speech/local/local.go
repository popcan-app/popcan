// Package local is the speech that runs on this server: which languages Popcan understands and speaks, their voices, and the program behind both.
package local

import (
	"context"
	"errors"
	"net/http"
)

var (
	ErrNotBuilt    = errors.New("speech: not built")
	ErrNotFound    = errors.New("speech: not found")
	ErrInvalid     = errors.New("speech: invalid")
	ErrTerms       = errors.New("speech: terms of use are not accepted")
	ErrSpace       = errors.New("speech: not enough room")
	ErrMissing     = errors.New("speech: not downloaded")
	ErrUsed        = errors.New("speech: the voice is in use")
	ErrBusy        = errors.New("speech: a job is running")
	ErrNewest      = errors.New("speech: nothing newer is known")
	ErrSource      = errors.New("speech: the address of the file did not answer")
	ErrUnavailable = errors.New("speech: the container engine does not answer")
)

const (
	CodeNotBuilt    = "not-built"
	CodeTerms       = "terms"
	CodeSpace       = "space"
	CodeMissing     = "missing"
	CodeUsed        = "used"
	CodeBusy        = "busy"
	CodeNewest      = "newest"
	CodeSource      = "source"
	CodeUnavailable = "engine"
)

// Own is what the owner has of a language on this server.
type Own struct {
	Understood bool   `json:"understood"`
	Voice      string `json:"voice,omitempty" doc:"The id of the voice in use; absent without one"`
	VoiceName  string `json:"voiceName,omitempty"`
}

type Language struct {
	Code       string `json:"code"`
	Name       string `json:"name" doc:"In English"`
	Native     string `json:"native" doc:"In the language itself"`
	Understood bool   `json:"understood" doc:"Popcan can understand it once it is downloaded"`
	Spoken     bool   `json:"spoken" doc:"There is a voice for it"`
	Own        *Own   `json:"own,omitempty" doc:"Absent while the owner has not added it"`
}

type Languages struct {
	Languages  []Language `json:"languages" doc:"All of them, by their English name"`
	Understood int        `json:"understood" doc:"How many can be understood"`
	Spoken     int        `json:"spoken" doc:"How many have a voice"`
	Disk       int64      `json:"disk" doc:"Bytes that the languages and voices here take"`
	Jobs       []Job      `json:"jobs" doc:"Those that run or wait, in their order"`
}

type Hearing struct {
	Here  bool     `json:"here" doc:"What it needs is on this server, perhaps for another language"`
	Bytes int64    `json:"bytes" doc:"Still to download; 0 when it is here"`
	Disk  int64    `json:"disk"`
	With  []string `json:"with" doc:"Codes of the other languages that come in the same download"`
}

type Voice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Region   string `json:"region,omitempty" doc:"A country code, such as BR"`
	Bytes    int64  `json:"bytes" doc:"Still to download; 0 when it is here. Several voices can share one download"`
	Disk     int64  `json:"disk"`
	Here     bool   `json:"here"`
	Used     bool   `json:"used" doc:"The one that speaks this language; at most one is"`
	Proposed bool   `json:"proposed" doc:"The one Popcan proposes"`
	Author   string `json:"author"`
	Licence  string `json:"licence"`
	Link     string `json:"link" doc:"The page of its author"`
	Terms    string `json:"terms,omitempty" doc:"The id of terms of use to show and accept before the download; absent without any or once accepted"`
}

type LanguageDetail struct {
	Language
	Hearing *Hearing `json:"hearing,omitempty" doc:"Absent when Popcan cannot understand it"`
	Voices  []Voice  `json:"voices" doc:"The proposed one first"`
	Job     *Job     `json:"job,omitempty" doc:"The one that runs or waits for this language, else the last one if it failed"`
}

type Choice struct {
	Language   string  `json:"language" minLength:"1" maxLength:"16"`
	Understand *bool   `json:"understand,omitempty" doc:"Absent: if Popcan can"`
	Voice      *string `json:"voice,omitempty" maxLength:"80" doc:"The id of a voice. Absent: the one in use, else the proposed one. Empty: none"`
}

type Wish struct {
	Browser []string `json:"browser,omitempty" maxItems:"20" doc:"navigator.languages, for a proposal. Read only while choices is absent"`
	Choices []Choice `json:"choices,omitempty" maxItems:"100"`
}

type Planned struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	Native     string `json:"native"`
	Understand bool   `json:"understand"`
	Voice      *Voice `json:"voice,omitempty" doc:"Absent without one"`
}

type Terms struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Link  string `json:"link"`
}

type TermsText struct {
	Terms
	Text string `json:"text" doc:"Plain text, as its author wrote it"`
}

type Plan struct {
	Choices []Planned `json:"choices"`
	Hearing int64     `json:"hearing" doc:"Bytes to download to understand them; what several share counts once"`
	Voices  int64     `json:"voices" doc:"The same for the voices"`
	Program int64     `json:"program" doc:"Bytes of the program, 0 when it is here"`
	Bytes   int64     `json:"bytes" doc:"All of it: the size for the button"`
	Disk    int64     `json:"disk" doc:"What it takes when it is unpacked"`
	Free    int64     `json:"free" doc:"Bytes free on the disk"`
	Fits    bool      `json:"fits"`
	Terms   []Terms   `json:"terms" doc:"To be accepted with speech-add"`
}

type Add struct {
	Choices []Choice `json:"choices" minItems:"1" maxItems:"100"`
	Terms   []string `json:"terms,omitempty" maxItems:"10" doc:"The ids of the terms of use the owner has read and accepted"`
}

type Change struct {
	Understand *bool   `json:"understand,omitempty"`
	Voice      *string `json:"voice,omitempty" maxLength:"80" doc:"A voice that is here, or empty for none"`
}

type (
	JobKind   string
	JobStatus string
	JobStep   string
)

const (
	JobAdd    JobKind = "add"
	JobUpdate JobKind = "update"

	Waiting JobStatus = "waiting"
	Running JobStatus = "running"
	Done    JobStatus = "done"
	Failed  JobStatus = "failed"
	Stopped JobStatus = "stopped"
	Back    JobStatus = "back"

	StepProgram JobStep = "program"
	StepModels  JobStep = "models"
	StepTrial   JobStep = "trial"
	StepSwitch  JobStep = "switch"
)

type Job struct {
	ID        string    `json:"id"`
	Kind      JobKind   `json:"kind" enum:"add,update"`
	Status    JobStatus `json:"status" enum:"waiting,running,done,failed,stopped,back" doc:"waiting: another job runs before it. back: the new version failed its trial and the old one works again"`
	Step      JobStep   `json:"step,omitempty" enum:"program,models,trial,switch"`
	Languages []string  `json:"languages" doc:"Codes; empty for an update"`
	From      string    `json:"from,omitempty" doc:"Of an update: the version before"`
	To        string    `json:"to,omitempty"`
	Bytes     int64     `json:"bytes" doc:"Downloaded so far; it stays when the job ended"`
	Total     int64     `json:"total"`
	MovedAt   int64     `json:"movedAt,omitempty" doc:"When something last arrived, in Unix seconds"`
	Started   int64     `json:"started"`
	Ended     int64     `json:"ended,omitempty"`
	Code      string    `json:"code,omitempty" enum:"network,space,changed,trial,engine,failed" doc:"Why it failed or went back. changed: a file is not the one of the list"`
	NextTry   int64     `json:"nextTry,omitempty" doc:"While it runs after a cut connection: when it goes on"`
}

type Part struct {
	ID        string   `json:"id" enum:"hear,speak"`
	Languages []string `json:"languages" doc:"Codes of those the owner has"`
	Disk      int64    `json:"disk" doc:"Bytes of its models or voices"`
	Memory    int64    `json:"memory" doc:"Bytes it takes while it works; none when it is quiet"`
}

type Credit struct {
	Author  string   `json:"author"`
	Licence string   `json:"licence"`
	Link    string   `json:"link"`
	Voices  []string `json:"voices,omitempty" doc:"Names of the voices; absent for a model that understands"`
}

type Components struct {
	State     string   `json:"state" enum:"none,ready,unavailable" doc:"unavailable: this server cannot run containers now"`
	Version   string   `json:"version,omitempty" doc:"The one here"`
	Newest    string   `json:"newest,omitempty" doc:"The newest one Popcan knows; absent before the first look"`
	Newer     bool     `json:"newer" doc:"newest is newer than version"`
	CheckedAt int64    `json:"checkedAt,omitempty"`
	Program   int64    `json:"program" doc:"Bytes of the program on the disk"`
	Parts     []Part   `json:"parts" doc:"Both come in one program and have one version"`
	Update    *Job     `json:"update,omitempty" doc:"The update that runs or waits, else the last one if it failed or went back"`
	Credits   []Credit `json:"credits" doc:"Who made the models and voices that are here"`
}

type Sample struct {
	Type string
	Data []byte
}

// Service is the owner's side of local speech.
type Service interface {
	Languages(ctx context.Context) (Languages, error)
	Language(ctx context.Context, code string) (LanguageDetail, error)
	Plan(ctx context.Context, w Wish) (Plan, error)
	Add(ctx context.Context, a Add) (Job, error)
	Change(ctx context.Context, code string, c Change) (LanguageDetail, error)
	RemoveLanguage(ctx context.Context, code string) error
	RemoveVoice(ctx context.Context, id string) error
	Sample(ctx context.Context, voice string) (Sample, error)
	Terms(ctx context.Context, id string) (TermsText, error)

	Components(ctx context.Context) (Components, error)
	Look(ctx context.Context) (Components, error)
	Update(ctx context.Context) (Job, error)
	Remove(ctx context.Context) error

	Job(ctx context.Context, id string) (Job, error)
	StopJob(ctx context.Context, id string) (Job, error)
	Events(w http.ResponseWriter, r *http.Request)
}
