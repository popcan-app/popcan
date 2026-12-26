// Package carry copies the folder of an app or of the phone from one machine to another with rsync, while it is in use
// and once more after it stopped. Each side is a container with that one folder and one socket, and no network.
package carry

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"time"
)

const (
	// Data is where the container has the folder: read-only at the side that gives.
	Data = "/carry/data"
	// Sockets is the folder where it answers, Socket the name of one that is told no other.
	Sockets = "/carry/run"
	Socket  = Sockets + "/carry.sock"

	Give = "give"
	Take = "take"

	// MaxStreams is how many parts are copied at once at most.
	MaxStreams = 16
	// more parts than streams, so that a few large files do not leave most streams idle at the end.
	partsEach = 4
	maxParts  = MaxStreams * partsEach

	maxLine   = 64 << 10
	greet     = 20 * time.Second
	beat      = 5 * time.Second
	maxSilent = time.Minute

	yes = '+'
	no  = '-'
)

// Rights a container needs on each side, and it needs no other.
var (
	GiveRights = []string{"DAC_OVERRIDE"}
	TakeRights = []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID", "SETFCAP"}
)

var (
	ErrRoom    = errors.New("carry: not enough room")
	ErrDiffers = errors.New("carry: the two sides differ")
	ErrPartial = errors.New("carry: some files could not be copied")
	ErrFailed  = errors.New("carry: the copy failed")
	ErrRefused = errors.New("carry: the other side refused")
	// ErrBroken is a disk that did not take what it was given. A repeat may say yes and is wrong then.
	ErrBroken  = errors.New("carry: the disk failed")
	ErrMessage = errors.New("carry: not a message")
	errCut     = errors.New("carry: the line was cut")
)

type kind string

const (
	// part copies a share of all names. fresh compares by content what changed around the time it was copied. whole copies
	// what is left and deletes what the giving side does not have.
	part  kind = "part"
	fresh kind = "fresh"
	whole kind = "whole"
	// over compares every file by content while the folder is in use, for a side that had one before.
	over kind = "over"
	// check compares both sides, deep also what is in the files.
	check kind = "check"
	deep  kind = "deep"
)

const (
	doRound = "round"
	doTold  = "told"
	doSize  = "size"
)

// ask is the first line of a connection. All connections of one attempt have the same turn, and a new turn ends the
// work of the one before.
type ask struct {
	Do    string `json:"do"`
	Turn  string `json:"turn,omitempty"`
	Kind  kind   `json:"kind,omitempty"`
	Part  int    `json:"part,omitempty"`
	Of    int    `json:"of,omitempty"`
	Since int64  `json:"since,omitempty"`
}

func (a ask) ok() bool {
	if a.Do == doSize {
		return a == ask{Do: doSize}
	}
	if len(a.Turn) < 16 || len(a.Turn) > 64 || a.Of < 1 || a.Of > maxParts || a.Part < 0 || a.Part >= a.Of {
		return false
	}
	if a.Do == doTold {
		return true
	}
	switch a.Kind {
	case part, fresh, whole, over, check, deep:
		return a.Do == doRound
	}
	return false
}

// Size is what a folder holds and what its disk has left. Inodes is 0 where the file system does not count them.
type Size struct {
	Files  int64 `json:"files"`
	Disk   int64 `json:"disk"`
	Free   int64 `json:"free"`
	Inodes int64 `json:"inodes"`
	// Now is the clock there.
	Now int64 `json:"now"`
	// Taken says of the side that takes that a shared folder there is not a new one. Only Sizes of a Carrying says it.
	Taken bool `json:"-"`
}

// Difference is one name that is not the same on both sides. The name is quoted: it can have any bytes.
type Difference struct {
	Name string `json:"name"`
	What string `json:"what"`
}

// Report is the comparison of both sides.
type Report struct {
	Files int64 `json:"files"`
	Bytes int64 `json:"bytes"`
	// Deep says that the contents were compared too.
	Deep        bool         `json:"deep"`
	Different   int64        `json:"different"`
	Differences []Difference `json:"differences,omitempty"`
	// LeftOut counts device files, which are never copied.
	LeftOut int64 `json:"leftOut,omitempty"`
}

// told is how a round is going, one line each time.
type told struct {
	Ended  bool    `json:"ended,omitempty"`
	Fault  string  `json:"fault,omitempty"`
	Exit   int     `json:"exit,omitempty"`
	Report *Report `json:"report,omitempty"`
}

var faults = map[string]error{"cut": errCut, "room": ErrRoom, "partial": ErrPartial, "broken": ErrBroken, "failed": ErrFailed}

func fault(err error) string {
	if err == nil {
		return ""
	}
	for w, e := range faults {
		if errors.Is(err, e) {
			return w
		}
	}
	return "failed"
}

func (t told) err() error {
	if t.Fault == "" {
		return nil
	}
	if err := faults[t.Fault]; err != nil {
		return err
	}
	return ErrFailed
}

func writeLine(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// readLine reads byte by byte, so that nothing after the line is lost.
func readLine(r io.Reader, into any) error {
	var b strings.Builder
	one := make([]byte, 1)
	for {
		if _, err := io.ReadFull(r, one); err != nil {
			return err
		}
		if one[0] == '\n' {
			break
		}
		if b.Len() >= maxLine {
			return ErrMessage
		}
		b.WriteByte(one[0])
	}
	d := json.NewDecoder(strings.NewReader(b.String()))
	d.DisallowUnknownFields()
	if d.Decode(into) != nil || d.More() {
		return ErrMessage
	}
	return nil
}

func halfClose(c net.Conn) {
	if h, ok := c.(interface{ CloseWrite() error }); ok {
		_ = h.CloseWrite()
	}
}
