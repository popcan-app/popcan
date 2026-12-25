package engine

import (
	"encoding/json"
	"fmt"
)

// SFTPCommand is the value of restic's option sftp.command without the path of the file SFTP.File makes.
const SFTPCommand = "popcan sidecar sftp "

// The lines the SFTP helper writes to its standard error a second before it ends; an engine answers ErrHostKey,
// ErrRefused or ErrPlaceGone. Without that second the program sometimes ends first and the line is lost.
const (
	HostKeyChanged = "popcan-sftp: host key changed"
	HostRefused    = "popcan-sftp: the host refused"
	HostGone       = "popcan-sftp: the host is away"
)

// SFTP is what the helper needs to open a connection: Key or Password, never both.
type SFTP struct {
	Host string
	Port int
	User string
	// HostKey is the accepted key as a line of authorized_keys.
	HostKey string
	// Key is a private key in PEM.
	Key      Secret
	Password Secret
}

type sftpFile struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	HostKey  string `json:"hostKey"`
	Key      string `json:"key,omitempty"`
	Password string `json:"password,omitempty"`
}

func (s SFTP) check() error {
	if s.Host == "" || s.Port < 1 || s.Port > 65535 || s.User == "" || s.HostKey == "" || s.Key.Empty() == s.Password.Empty() {
		return invalid("sftp")
	}
	return nil
}

func (s SFTP) File(name string) (File, error) {
	if err := s.check(); err != nil {
		return File{}, err
	}
	b, err := json.Marshal(sftpFile{s.Host, s.Port, s.User, s.HostKey, s.Key.Open(), s.Password.Open()})
	if err != nil {
		return File{}, err
	}
	return File{Name: name, Data: NewSecret(string(b))}, nil
}

// ReadSFTP is for the helper.
func ReadSFTP(b []byte) (SFTP, error) {
	var f sftpFile
	if json.Unmarshal(b, &f) != nil {
		return SFTP{}, fmt.Errorf("%w: sftp file", ErrInvalid)
	}
	s := SFTP{Host: f.Host, Port: f.Port, User: f.User, HostKey: f.HostKey, Key: NewSecret(f.Key), Password: NewSecret(f.Password)}
	return s, s.check()
}
