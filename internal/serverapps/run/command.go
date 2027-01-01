package run

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	MaxCommandArgs  = spec.MaxRunArgs
	MaxCommandSize  = 16 << 10
	MaxCommandInput = 64 << 10
	MaxCommandOut   = 64 << 10
	// CommandTime is how long a program may take before Do answers ErrLate.
	CommandTime = 2 * time.Minute
	// NoProgram is the code of a program that is not in the image.
	NoProgram = 127
)

// Command is a program of the image that runs in the container of a service, without a shell.
type Command struct {
	Service string `json:"service"`
	// User is one of the image, or that of the service when it is empty.
	User string `json:"user,omitempty"`
	// Args begin with the program. The engine keeps them where others can read them, so a secret goes into Input.
	Args []string `json:"args"`
	// Input is a text the program reads, and then the end. It is in no log, state or error.
	Input string `json:"input,omitempty"`
}

func (c Command) Check() error {
	size := 0
	for _, a := range c.Args {
		size += len(a)
		if !utf8.ValidString(a) || strings.ContainsRune(a, 0) {
			return ErrInvalid
		}
	}
	if !spec.ValidService(c.Service) || c.User != "" && !spec.ValidUser(c.User) || len(c.Args) == 0 || c.Args[0] == "" || len(c.Args) > MaxCommandArgs || size > MaxCommandSize ||
		len(c.Input) > MaxCommandInput || !utf8.ValidString(c.Input) || strings.ContainsFunc(c.Input, unprintable) {
		return ErrInvalid
	}
	return nil
}

// unprintable also covers the keys that part an engine from a container.
func unprintable(r rune) bool { return unicode.IsControl(r) && !strings.ContainsRune("\n\r\t", r) }

// Result is how a program ended. Out is what it printed, errors too, and untrusted. It may hold secrets and is in no log.
type Result struct {
	Exit int    `json:"exit"`
	Out  string `json:"out"`
	// More says that it printed more than Out has, so nothing can be said to be missing there.
	More bool `json:"more,omitempty"`
}

func (r Result) Check() error {
	if r.Exit < 0 || r.Exit > 255 || len(r.Out) > MaxCommandOut || !utf8.ValidString(r.Out) {
		return ErrInvalid
	}
	return nil
}
