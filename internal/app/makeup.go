package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/upkeep"
)

const (
	imageAsker    = "phone-image"
	answerInstall = "Update"
	answerNotNow  = "Not now"
	imageAskTTL   = 7 * 24 * time.Hour
)

// phoneIdle says that nobody would notice work on the phone now. A phone that is off is idle.
func (a *App) phoneIdle(ctx context.Context) bool {
	if a.Fleet == nil {
		return true
	}
	return !a.phoneInUse() && !a.Fleet.Used(usedSince) && (!a.Fleet.Ready() || !a.phoneCalling(ctx))
}

// askPhoneImage downloads what the night missed and asks the owner once for each image, since installing it by day would
// turn the phone off.
func (a *App) askPhoneImage(ctx context.Context) (upkeep.Outcome, error) {
	image, out, err := a.fetchPhoneImage(ctx)
	if err != nil || !image.Changed {
		return out, err
	}
	out, ref := upkeep.Outcome{Status: upkeep.Skipped, Code: codeDownloaded}, imageRef(image.To)
	n, err := a.Store.Q.InboxAsked(ctx, db.InboxAskedParams{Asker: imageAsker, Ref: ref})
	if err != nil || n > 0 {
		return out, err
	}
	a.Surfaces.Inbox.TakeBackAll(ctx, imageAsker, "", "A newer update took its place.")
	_, err = a.Surfaces.Inbox.Ask(ctx, inbox.QuestionRequest{
		Asker: imageAsker, Ref: ref, Sender: "Phone", SenderKey: "system:phone", TTL: imageAskTTL,
		Title:   "Update the phone's system now?",
		Body:    "The update is downloaded. Service time did not get to it, for example because the server was off or asleep. Popcan installs it once nobody uses the phone, which is off for a few minutes then. Otherwise it waits for the next service time.",
		Options: []string{answerInstall, answerNotNow},
	})
	return out, err
}

// imageRef names an image the same way however the engine writes its id.
func imageRef(id string) string { return strings.TrimPrefix(id, "sha256:") }

func (a *App) phoneImageAnswered(ctx context.Context, r inbox.Resolution) error {
	if r.Answer != answerInstall {
		return nil
	}
	if !a.Settings.Bool(ctx, "upkeep.phoneImage") {
		return &inbox.NothingError{Why: "Updates of the phone's system in service time are turned off."}
	}
	err := a.Upkeep.RunNow(ctx, "phoneImage")
	if errors.Is(err, upkeep.ErrBusy) {
		return &inbox.NothingError{Why: "Service time is running. Start the update on the page of the phone's software later."}
	}
	return err
}

// phoneImageThere closes the question about an image the phone got another way.
func (a *App) phoneImageThere(ctx context.Context) {
	if d, err := a.Fleet.Get(ctx); err == nil && d.ImageID != "" && a.Surfaces.Inbox != nil {
		a.Surfaces.Inbox.TakeBackAll(ctx, imageAsker, imageRef(d.ImageID), "The phone has this update.")
	}
}
