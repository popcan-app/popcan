// Package agentcli is the contract of external agents: agent CLIs that bring their own loop and their own sign-in.
package agentcli

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

const (
	// InputDir is where a turn's files are mounted, read-only.
	InputDir = "/run/popcan"
	// ProgramDir is where the installed program is mounted, read-only.
	ProgramDir = "/opt/agent"
	// WorkspaceDir has the files of the actor's draft in a run that gets them. They are data written by others: a CLI
	// never starts there and never reads its own settings, hooks, plugins or MCP servers from there.
	WorkspaceDir = "/workspace"
	// PackagesDir has a copy of what a run's shell installed, the files of its node_modules a CLI may read. It holds plain
	// files the server wrote and never a link, at the same paths as below WorkspaceDir.
	PackagesDir = "/packages"
	// ServerName is the MCP server name every agent gets.
	ServerName = "popcan"
)

var ErrTurn = errors.New("agentcli: the adapter cannot build this turn")

type Info struct {
	ID     string
	Name   string
	Vendor string
	// TermsURL is the vendor's page about using the CLI with a plan.
	TermsURL string
	Models   []string
	// Quick is a small model of the vendor for Popcan's own short requests, empty for the chat's model.
	Quick string
	// QuickReplies says that a small run was measured to be small, so Popcan may make one after an answer. Without it only
	// the title.
	QuickReplies bool
	// OwnerOnly says that the vendor's terms leave open whether another program may ask on the owner's plan by itself, so
	// Popcan makes no request of its own with it.
	OwnerOnly bool
	// Answer is how many bytes of a tool's answer the CLI passes on whole, measured with TestITAnswersArrive. Zero is more
	// than any answer has.
	Answer       int
	Network      Network
	Capabilities Capabilities
}

// Network names the public hosts the CLI needs, for HTTPS. A name that starts with a dot means every host below it.
// A name with a port other than 443, as host:port, means that port only.
// An empty list allows any public host, for a vendor that does not say which ones.
type Network struct{ Install, Run Hosts }

type Hosts []string

func (h Hosts) Allow(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, n := range h {
		below := strings.HasPrefix(n, ".")
		if host == n && !below || below && len(host) > len(n) && strings.HasSuffix(host, n) {
			return true
		}
	}
	return len(h) == 0
}

type Capabilities struct {
	Resume       bool
	Model        bool
	SystemPrompt bool
	// Files means that the CLI's own file tools can be held inside WorkspaceDir. Without it a run never has that folder.
	Files bool
}

// Recipe says how the published CLI gets into a container. Install is a shell script that runs once,
// as User, with HOME set to an empty volume; that volume is the program afterwards.
type Recipe struct {
	// Image is pinned by digest.
	Image   string
	User    string
	Home    string
	Version string
	Install string
	// Program is the file to verify, relative to the install volume. Programs maps `uname -m` to its SHA-256.
	Program  string
	Programs map[string]string
	// Path is the directory with the command, relative to the install volume.
	Path string
	Env  map[string]string
	// History lists directories below the agent's home with past conversations, which Forget deletes.
	History []string
}

// SignIn is the CLI's own sign-in: it prints a page of its vendor, the owner signs in there, and the CLI exits with 0.
// The one-time code goes one of two ways: the page shows it and the CLI reads it from its standard input, or, with Code
// set, the CLI prints it and the owner types it on the page.
type SignIn struct {
	Command []string
	// Hosts are the vendor's sign-in pages. An address on any other host is never shown.
	Hosts []string
	// Code finds the code the CLI prints, in a line without colours and without the page's address.
	Code *regexp.Regexp
	// Probe exits with 0 when the owner is signed in. Its output is thrown away.
	Probe []string
	// Drop deletes a sign-in the vendor no longer takes, for a CLI whose Probe cannot tell.
	Drop []string
}

type MCP struct {
	URL   string
	Token string
	// CallTimeout is how long one tool call may take, the owner's answer to an approval included.
	CallTimeout time.Duration
}

type Turn struct {
	Prompt  string
	System  string
	Model   string
	Session string
	MCP     MCP
	// Tools are the names of what MCP serves, for a CLI that loads tools by need and does not list them itself.
	Tools []string
	// Workspace lets the CLI read and change files in WorkspaceDir with its own tools, and nothing else.
	Workspace bool
	// Quick is one of Popcan's own short requests: no tools, no session, System as the only system prompt, low effort and
	// nothing kept, as far as the CLI can.
	Quick bool
}

// Command is one run of the CLI. Files are written to InputDir; Stdin names the one the CLI reads.
type Command struct {
	Argv  []string
	Env   map[string]string
	Files map[string][]byte
	Stdin string
	// Dir is where the CLI starts, /tmp when empty. Never WorkspaceDir.
	Dir string
}

type Adapter interface {
	Info() Info
	Recipe() Recipe
	SignIn() SignIn
	// ToolMeta is added to the MCP tools' _meta.
	ToolMeta() map[string]any
	Turn(t Turn) (Command, error)
	// Decoder returns a new decoder for the output of one run.
	Decoder() Decoder
}

// Decoder turns lines of untrusted output into events. It never fails: what it cannot read gives no events.
type Decoder interface {
	Line(line []byte) []Event
}

type Event interface{ event() }

type (
	// Session names the conversation to resume next time.
	Session struct{ ID string }
	Text    struct{ Text string }
	ToolUse struct {
		ID    string
		Name  string
		Input json.RawMessage
		// File is the file a tool of the CLI itself works on, Writes says that it changes it.
		File   string
		Writes bool
	}
	ToolResult struct {
		ID     string
		Text   string
		Failed bool
	}
	// Usage is what one model call used. Calls is 0 for a correction of earlier events. Input is without Cached and Written.
	Usage struct {
		Model   string
		Calls   int
		Input   int64
		Output  int64
		Cached  int64
		Written int64
	}
	// Limited means the plan's limit was hit. Reset is zero when the agent did not say.
	Limited struct{ Reset time.Time }
	// NotKept are files the agent wrote that did not get into the draft, with the reasons. The host says it, after the run.
	NotKept     struct{ Files []string }
	SignedOut   struct{}
	SessionLost struct{}
	// Failed is any other error. The agent's own text never travels with it.
	Failed struct{}
	Done   struct{}
)

func (Session) event()     {}
func (Text) event()        {}
func (ToolUse) event()     {}
func (ToolResult) event()  {}
func (Usage) event()       {}
func (Limited) event()     {}
func (NotKept) event()     {}
func (SignedOut) event()   {}
func (SessionLost) event() {}
func (Failed) event()      {}
func (Done) event()        {}

// Registry holds the adapters of this build, in the order the panel lists them.
type Registry []Adapter

func (r Registry) Find(id string) (Adapter, bool) {
	for _, a := range r {
		if a.Info().ID == id {
			return a, true
		}
	}
	return nil, false
}
