package agent

import (
	"testing"
	"time"
)

func SetChatStreamLife(t *testing.T, d time.Duration) {
	before := chatStreamLife.Swap(int64(d))
	t.Cleanup(func() { chatStreamLife.Store(before) })
}
