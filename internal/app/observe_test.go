package app

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/digest"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/work"
)

func TestChatWorkTakesTheChatsReportLevel(t *testing.T) {
	a := &App{Works: work.New(work.Options{Slots: slots.NewManager(nil, time.Now)})}
	for _, c := range []struct {
		observe string
		want    digest.Mode
	}{{"none", digest.None}, {"full", digest.Full}, {"", digest.Brief}} {
		ctx, done := a.chatWork(context.Background(), agent.Chat{Title: "c", Observe: c.observe})
		w, ok := work.From(ctx)
		if !ok || digest.Of(w).Mode() != c.want {
			t.Fatalf("%q: %v", c.observe, digest.Of(w).Mode())
		}
		done()
	}
}

func TestAgentTrafficVisibleWithoutSettings(t *testing.T) {
	if !(agentTraffic{Ring: traffic.NewRing(1)}).Visible(t.Context()) {
		t.Fatal("hidden by default")
	}
}
