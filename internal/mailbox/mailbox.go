package mailbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

var (
	ErrAuth     = errors.New("mailbox: sign-in rejected")
	ErrConnect  = errors.New("mailbox: server unreachable")
	ErrProtocol = errors.New("mailbox: server error")
	ErrRejected = errors.New("mailbox: message rejected")
	ErrInvalid  = errors.New("mailbox: invalid settings")
	ErrNoFolder = errors.New("mailbox: no such folder")
	// ErrUnsure is an ErrConnect after the whole message was handed over: it may have been delivered.
	ErrUnsure = fmt.Errorf("%w before it confirmed the message", ErrConnect)
)

type Security string

const (
	SecurityTLS      Security = "tls"
	SecuritySTARTTLS Security = "starttls"
	SecurityNone     Security = "none"
)

type Server struct {
	Host     string
	Port     int
	Security Security
	Username string
	Password string
}

func (s Server) Addr() string { return net.JoinHostPort(s.Host, strconv.Itoa(s.Port)) }

func (s Server) Valid() bool {
	if s.Host == "" || len(s.Host) > 253 || strings.ContainsAny(s.Host, " /\\@\x00") || s.Port < 1 || s.Port > 65535 {
		return false
	}
	switch s.Security {
	case SecurityTLS, SecuritySTARTTLS, SecurityNone:
		return true
	}
	return false
}

type Cursor struct {
	UIDValidity uint32
	LastUID     uint32
}

type Fetched struct {
	UID  uint32
	Raw  []byte
	Seen bool
}

type Fetcher interface {
	Fetch(ctx context.Context, srv Server, folder string, cur Cursor, limit int) ([]Fetched, Cursor, error)
}

type Sender interface {
	Send(ctx context.Context, srv Server, from string, to []string, raw []byte) error
}

type Role string

const (
	RoleNone    Role = ""
	RoleInbox   Role = "inbox"
	RoleSent    Role = "sent"
	RoleArchive Role = "archive"
	RoleTrash   Role = "trash"
	RoleJunk    Role = "junk"
	RoleDrafts  Role = "drafts"
)

const MaxFolders = 500

type Folder struct {
	Name string
	Role Role
}

type Lister interface {
	Folders(ctx context.Context, srv Server) ([]Folder, error)
}

type Watcher interface {
	Watch(ctx context.Context, srv Server, folder string, changed func()) error
}
