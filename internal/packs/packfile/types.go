package packfile

import (
	"errors"
)

const (
	Format        = 1
	Folder        = "packs"
	File          = "pack.yaml"
	WithdrawnFile = "withdrawn.yaml"
	WithdrawnRef  = "withdrawn"
	FilesFolder   = "files"
	TakesFolder   = "takes"
	CommunityName = "Community"
)

type Kind string

const (
	Phone  Kind = "phone"
	Server Kind = "server"
	Other  Kind = "other"
)

type Author struct {
	GitHub string `yaml:"github,omitempty" json:"github,omitempty"`
	Name   string `yaml:"name,omitempty" json:"name,omitempty"`
}

type Origin struct {
	Address string `yaml:"address" json:"address"`
	Licence string `yaml:"licence" json:"licence"`
	What    string `yaml:"what" json:"what"`
}

type Tried struct {
	Version  string `yaml:"version" json:"version"`
	Code     int64  `yaml:"code" json:"code"`
	Language string `yaml:"language" json:"language"`
	On       string `yaml:"on" json:"on"`
}

type PhoneApp struct {
	Package string   `yaml:"package" json:"package"`
	Signers []string `yaml:"signers" json:"signers"`
	From    int64    `yaml:"from" json:"from"`
	Tried   []Tried  `yaml:"tried" json:"tried"`
}

type Picture struct {
	Address string `yaml:"address" json:"address"`
	SHA256  string `yaml:"sha256" json:"sha256"`
	Width   int    `yaml:"width" json:"width"`
	Height  int    `yaml:"height" json:"height"`
}

type ServerApp struct {
	Purpose    string            `yaml:"purpose" json:"purpose"`
	Words      []string          `yaml:"words,omitempty" json:"words,omitempty"`
	Replaces   []string          `yaml:"replaces,omitempty" json:"replaces,omitempty"`
	Download   int64             `yaml:"download" json:"download"`
	Disk       int64             `yaml:"disk" json:"disk"`
	Processors []string          `yaml:"processors" json:"processors"`
	Does       []string          `yaml:"does,omitempty" json:"does,omitempty"`
	Phones     string            `yaml:"phones,omitempty" json:"phones,omitempty"`
	Site       string            `yaml:"site,omitempty" json:"site,omitempty"`
	Code       string            `yaml:"code,omitempty" json:"code,omitempty"`
	Maker      string            `yaml:"maker,omitempty" json:"maker,omitempty"`
	Licence    string            `yaml:"licence,omitempty" json:"licence,omitempty"`
	Reach      map[string]string `yaml:"reach,omitempty" json:"reach,omitempty"`
	Pictures   []Picture         `yaml:"pictures,omitempty" json:"pictures,omitempty"`
	Person     bool              `yaml:"person,omitempty" json:"person,omitempty"`
}

type Setup struct {
	Ready string   `yaml:"ready,omitempty" json:"ready,omitempty"`
	First string   `yaml:"first,omitempty" json:"first,omitempty"`
	Home  []string `yaml:"home,omitempty" json:"home,omitempty"`
}

type Broken struct {
	Since string `yaml:"since" json:"since"`
	Why   string `yaml:"why" json:"why"`
}

type Header struct {
	ID      string     `yaml:"-" json:"id"`
	Format  int        `yaml:"format" json:"format"`
	Version int        `yaml:"version" json:"version"`
	Name    string     `yaml:"name" json:"name"`
	Text    string     `yaml:"text" json:"text"`
	News    string     `yaml:"news,omitempty" json:"news,omitempty"`
	Authors []Author   `yaml:"authors" json:"authors"`
	Popcan  string     `yaml:"popcan" json:"popcan"`
	Licence string     `yaml:"licence,omitempty" json:"licence,omitempty"`
	From    []Origin   `yaml:"from,omitempty" json:"from,omitempty"`
	App     *PhoneApp  `yaml:"app,omitempty" json:"app,omitempty"`
	Server  *ServerApp `yaml:"server,omitempty" json:"server,omitempty"`
	Setup   *Setup     `yaml:"setup,omitempty" json:"setup,omitempty"`
	Broken  *Broken    `yaml:"broken,omitempty" json:"broken,omitempty"`
}

// Pack holds every file by its path in the pack's folder.
type Pack struct {
	Header
	Digest string
	Files  map[string][]byte
}

type Problem struct {
	File string `json:"file"`
	Line int    `json:"line,omitempty"`
	Code string `json:"code"`
	Text string `json:"text"`
}

type Withdrawal struct {
	Pack     string `yaml:"pack" json:"pack"`
	Versions []int  `yaml:"versions" json:"versions"`
	Why      string `yaml:"why" json:"why"`
	On       string `yaml:"on" json:"on"`
}

func (h Header) Kind() Kind {
	switch {
	case h.App != nil:
		return Phone
	case h.Server != nil:
		return Server
	}
	return Other
}

// Installed are the files by their path in the workspace.
func (p Pack) Installed() map[string][]byte { return nil }

// Takes are the takes by their path below TakesFolder.
func (p Pack) Takes() map[string][]byte { return nil }

func Parse(id string, text []byte) (Header, []Problem) {
	return Header{}, unsupported()
}

func Write(h Header) ([]byte, error) {
	return nil, errors.ErrUnsupported
}

func Read(id string, files map[string][]byte, community bool) (Pack, []Problem) {
	return Pack{}, unsupported()
}

func Compare(before *Pack, after Pack) []Problem {
	return unsupported()
}

func Digest(files map[string][]byte) string {
	return ""
}

func Fits(h Header, popcan string) bool {
	return false
}

func ReadWithdrawn(text []byte) ([]Withdrawal, []Problem) {
	return nil, unsupported()
}

func Schema() []byte { return nil }

func unsupported() []Problem {
	return []Problem{{Code: "unsupported", Text: errors.ErrUnsupported.Error()}}
}
