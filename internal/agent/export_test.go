package agent

import (
	"testing"
	"time"
)

const MaxChatListeners = maxChatListeners

func SetChatStreamLife(t *testing.T, d time.Duration) {
	before := chatStreamLife.Swap(int64(d))
	t.Cleanup(func() { chatStreamLife.Store(before) })
}
