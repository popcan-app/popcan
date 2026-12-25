package engine

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
)

const hidden = "[secret]"

// Secret never prints itself. Its text is behind a function because fmt reads unexported fields of a struct around it.
type Secret struct{ open func() string }

func NewSecret(text string) Secret { return Secret{open: func() string { return text }} }

func (s Secret) Open() string {
	if s.open == nil {
		return ""
	}
	return s.open()
}

func (s Secret) Empty() bool { return s.Open() == "" }

func (s Secret) Equal(o Secret) bool {
	return subtle.ConstantTimeCompare([]byte(s.Open()), []byte(o.Open())) == 1
}

func (Secret) String() string               { return hidden }
func (Secret) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, hidden) }
func (Secret) MarshalJSON() ([]byte, error) { return json.Marshal(hidden) }
