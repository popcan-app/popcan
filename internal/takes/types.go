package takes

import (
	"encoding/json"
	"errors"
	"time"
)

const Format = 1

type App struct {
	Version  string `json:"version"`
	Code     int64  `json:"code"`
	Language string `json:"language"`
}

type Call struct {
	Kind   string          `json:"kind" enum:"call,check,skip"`
	Name   string          `json:"name"`
	Args   json.RawMessage `json:"args,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

type Take struct {
	Format        int             `json:"format"`
	Ref           string          `json:"ref"`
	App           *App            `json:"app,omitempty"`
	On            string          `json:"on"`
	Params        json.RawMessage `json:"params"`
	Settings      json.RawMessage `json:"settings,omitempty"`
	Now           []int64         `json:"now,omitempty"`
	Calls         []Call          `json:"calls"`
	StoppedBefore string          `json:"stoppedBefore,omitempty"`
	Returns       json.RawMessage `json:"returns,omitempty"`
}

type Mode int

const (
	Loose  Mode = iota // reading may be missing or repeated, what changes something may not
	Follow             // name and order only; what the code asks is recorded
)

type Result struct {
	OK       bool   `json:"ok"`
	Calls    int    `json:"calls"`
	Of       int    `json:"of"`
	Diverged string `json:"diverged,omitempty"`
	Error    string `json:"error,omitempty"`
}

// Player answers one replay. Its methods may be called from several goroutines.
type Player struct{}

func NewPlayer(t Take, mode Mode, mutates func(name string) bool) *Player {
	return &Player{}
}

func (p *Player) Next(kind, name string, args json.RawMessage) (Call, error) {
	return Call{}, errors.ErrUnsupported
}

func (p *Player) Skips(name string) (json.RawMessage, bool) {
	return nil, false
}

func (p *Player) Now() time.Time {
	return time.Time{}
}

func (p *Player) End(returns json.RawMessage, failed error) (Result, Take) {
	return Result{Error: errors.ErrUnsupported.Error()}, Take{}
}

type Private struct{ Kind, Text string }

type Find struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Kind   string `json:"kind" enum:"secret,contact,mail,number,address,login,device,pattern"`
	Text   string `json:"text"`
	Secret bool   `json:"secret,omitempty"`
}

// Cleaner keeps one stand-in for each original in all takes of one share.
type Cleaner struct{}

func NewCleaner(code map[string]string, keep []string) *Cleaner {
	return &Cleaner{}
}

func (c *Cleaner) Clean(t Take) (clean Take, stayed []string, err error) {
	return Take{}, nil, errors.ErrUnsupported
}

// Files cleans fixtures and the texts of tests.
func (c *Cleaner) Files(files map[string]string) map[string]string { return nil }

func SameShape(real, cleaned json.RawMessage) bool {
	return false
}

func FindPrivate(files map[string]string, known []Private) []Find {
	return []Find{{Kind: "pattern", Text: errors.ErrUnsupported.Error(), Secret: true}}
}

func Parse(b []byte) (Take, error) {
	return Take{}, errors.ErrUnsupported
}
