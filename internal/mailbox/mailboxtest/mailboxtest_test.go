package mailboxtest

import (
	"bytes"
	"testing"
)

func TestMessage(t *testing.T) {
	if !bytes.Contains(Message(3), []byte("Message-Id: <m3@example.com>")) {
		t.Fatal("message id")
	}
}
