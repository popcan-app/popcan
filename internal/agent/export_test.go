package agent

import (
	"testing"
	"time"
)

const MaxChatListeners = maxChatListeners

func SetChatStreamLife(t *testing.T, d time.Duration) {
	before := chatStreamLife
	chatStreamLife = d
	t.Cleanup(func() { chatStreamLife = before })
}
