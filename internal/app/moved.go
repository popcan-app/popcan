package app

import (
	"context"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/textcap"
)

// movedLately is how long a new address is taken for the one of another server after Popcan came to it.
const movedLately = time.Hour

// movedHere says that Popcan came to this server a moment ago, by a move or from a backup.
func (a *App) movedHere(ctx context.Context) bool {
	if m, err := a.Store.Q.MachineMain(ctx); err == nil && time.Since(time.Unix(m.Since, 0)) < movedLately {
		return true
	}
	t, err := a.machines.service.Taking(ctx)
	return err == nil && t.State == "asks"
}

// movedNotice is said instead of a new address given by the router.
func movedNotice(n serverapps.Notice, home string) (title, body string) {
	names := []string{}
	for _, t := range n.Apps {
		names = append(names, textcap.Quote(t, 80))
	}
	if home != "" {
		body = "Its address is " + home + ". Save it again on your devices, and your apps too: the old bookmarks do not open any more. " + serverAppAddress + "\n\n"
	}
	return "Popcan is on another server now", body + "These apps hold the address in their settings and were restarted with the new one:\n" + strings.Join(names, ", ")
}
