package wire

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const maxName = 64

// Hello is what anybody may read at HelloPath while a code is open.
type Hello struct {
	Protocol int `json:"protocol"`
	Main     Key `json:"main"`
	// UDP are the addresses of the tunnel, host and port, best first. The panel's own address always works as well.
	UDP []string `json:"udp"`
}

func (h Hello) Check() error {
	if h.Protocol <= 0 || h.Main.IsZero() || !addresses(h.UDP) {
		return ErrMessage
	}
	return nil
}

// Join is what a machine sends through the tunnel it opened with the code.
type Join struct {
	Protocol int   `json:"protocol"`
	Key      Key   `json:"key"`
	Facts    Facts `json:"facts"`
	// Back is the id of a machine that belonged to this main one before and has its key still.
	Back string `json:"back,omitempty"`
}

func (j Join) Check() error {
	if j.Protocol <= 0 || j.Key.IsZero() || j.Back != "" && !ValidMachine(j.Back) {
		return ErrMessage
	}
	return j.Facts.Check()
}

// Joined is all a machine keeps of its main machine.
type Joined struct {
	Machine string     `json:"machine"`
	Name    string     `json:"name"`
	Address netip.Addr `json:"address"`
	Main    Key        `json:"main"`
	Term    Term       `json:"term"`
	UDP     []string   `json:"udp"`
	Panel   string     `json:"panel"`
	// PhoneElsewhere says that the phone of this Popcan is on another machine.
	PhoneElsewhere bool `json:"phoneElsewhere,omitempty"`
}

func (j Joined) Check() error {
	if !ValidMachine(j.Machine) || !word(j.Name, maxName) || !Helper(j.Address) || j.Main.IsZero() || !addresses(j.UDP) || !word(j.Panel, 512) {
		return ErrMessage
	}
	return j.Term.Check()
}

func addresses(list []string) bool {
	if len(list) > MaxAddresses {
		return false
	}
	for _, a := range list {
		host, port, err := net.SplitHostPort(a)
		n, perr := strconv.Atoi(port)
		if err != nil || perr != nil || n < 1 || n > 65535 || host == "" || len(host) > 253 || !word(host, 253) || strings.ContainsAny(host, " /@") {
			return false
		}
	}
	return true
}

// Peer is one key the main machine's end of the tunnel lets in.
type Peer struct {
	Key     Key
	Address netip.Addr
	// Machine is empty for the temporary key of a code. Such a peer reaches JoinPath alone, until Until.
	Machine string
	Until   time.Time
}

// Desk is the main machine as those see it who come to join, and as its end of the tunnel sees it.
type Desk interface {
	// Hello answers ErrClosed while no code is open.
	Hello(ctx context.Context) (Hello, error)
	// Join takes in the machine behind the temporary key by. The code is used up in the same transaction. The same j.Key
	// gets the same answer again until the code runs out or the machine is removed, another one ErrClosed. The main key
	// and by itself are no key of a machine: ErrMessage. A j.Back that is still known gets the answer it had, with a new
	// code; an unknown or removed one is ErrClosed and leaves the code open.
	Join(ctx context.Context, by Key, j Join) (Joined, error)
	// Peers is everybody who may enter now, in the order of their addresses.
	Peers(ctx context.Context) ([]Peer, error)
	// Changed is closed when Peers answers something else than before. Whoever waits asks for the next one.
	Changed() <-chan struct{}
}
