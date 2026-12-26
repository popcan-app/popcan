package carry

import (
	"context"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"
)

// cutOnce is a side whose first turn loses the connection of one part, while those of the others go on without an end.
func cutOnce(t *testing.T) Dial {
	var mu sync.Mutex
	var first string
	return func(context.Context) (net.Conn, error) {
		here, there := net.Pipe()
		t.Cleanup(func() { _ = there.Close() })
		go func() {
			defer there.Close()
			var a ask
			if readLine(there, &a) != nil {
				return
			}
			mu.Lock()
			if first == "" {
				first = a.Turn
			}
			lost := a.Turn == first
			mu.Unlock()
			if _, err := there.Write([]byte{yes}); err != nil {
				return
			}
			switch {
			case lost && a.Part == 0:
			case lost:
				_, _ = io.Copy(io.Discard, there)
			case a.Do == doTold:
				_ = writeLine(there, told{Ended: true})
			}
		}()
		return here, nil
	}
}

func TestACutOfOnePartHoldsNobodyBack(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithTimeout(t.Context(), 25*time.Second)
	defer stop()
	c := &Carrier{From: cutOnce(t), To: cutOnce(t), Streams: 4, Log: slog.New(slog.DiscardHandler)}
	ends, err := c.round(ctx, part, 8, 0)
	if err != nil || len(ends) != 8 {
		t.Fatal(err)
	}
	for i, e := range ends {
		if !e.Ended {
			t.Errorf("part %d did not end", i)
		}
	}
}
