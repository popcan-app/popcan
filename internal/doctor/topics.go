package doctor

import (
	"context"
	"slices"

	"github.com/popcan-app/contracts/bundle"
)

// Look is a check of the server that is made elsewhere. A result without a detail means that it found nothing to say.
type Look func(context.Context) Result

type Looks struct {
	Phone   []Look
	Address []Look
	Backups []Look
}

// ForTopic is what the checks say about a topic of Help, for the owner alone. Topics without checks have none.
func ForTopic(ctx context.Context, p Probe, topic string, l Looks) []Result {
	var host bool
	var looks []Look
	switch topic {
	case bundle.TopicPhone:
		host, looks = true, l.Phone
	case bundle.TopicAddress:
		looks = l.Address
	case bundle.TopicOther:
		host, looks = true, l.Backups
	}
	out := []Result{}
	for _, look := range looks {
		if r := look(ctx); r.Detail != "" {
			out = append(out, r)
		}
	}
	if host {
		out = append(out, Evaluate(p)...)
	}
	slices.SortStableFunc(out, func(a, b Result) int { return worst(a.Status) - worst(b.Status) })
	return out
}

func worst(s Status) int { return slices.Index([]Status{Fail, Warn, OK}, s) }
