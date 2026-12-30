package takes

import "encoding/json"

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
	// Unused are the names of recorded calls the code never made.
	Unused []string `json:"unused,omitempty"`
}

type Private struct{ Kind, Text string }

type Find struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Kind   string `json:"kind" enum:"secret,contact,mail,number,address,login,device,pattern"`
	Text   string `json:"text"`
	Secret bool   `json:"secret,omitempty"`
}
