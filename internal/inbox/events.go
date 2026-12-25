package inbox

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

// eventAsker marks messages about a call or an SMS conversation. Nobody waits for an answer to them.
const eventAsker = "event"

// CloseEvents closes the messages about calls the owner has seen, about conversations without an SMS that failed and
// about the event or conversation named by seen, and deletes those whose call or conversation is gone.
func CloseEvents(ctx context.Context, q *db.Queries, seen string, now time.Time) error {
	if err := q.InboxEventsGone(ctx); err != nil {
		return err
	}
	return q.InboxEventsSeen(ctx, db.InboxEventsSeenParams{Now: now.Unix(), Seen: seen})
}
