package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (a *App) wireZone(ctx context.Context) {
	changed := make(chan struct{}, 1)
	a.Settings.Subscribe(func(key, _ string) {
		if key == "server.timeZone" {
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	})
	a.background(ctx, func(ctx context.Context) {
		for {
			select {
			case <-ctx.Done():
				return
			case <-changed:
				a.giveZone(ctx)
			}
		}
	})
}

// giveZone sets the server's time zone on the phone, once for each value of the setting and each phone's data, so that a
// zone somebody set on the phone afterwards stays.
func (a *App) giveZone(ctx context.Context) {
	a.zoneMu.Lock()
	defer a.zoneMu.Unlock()
	zone := a.Settings.Get(ctx, "server.timeZone")
	d, err := a.Store.Q.GetDevice(ctx, fleet.PhoneID)
	if zone == "" || err != nil || d.Zone == zone {
		return
	}
	if err := a.Fleet.Do(ctx, func(c *deviceapi.Client) error { return c.SetTime(ctx, zone, nil) }); err != nil {
		a.Log.Info("the phone did not take the time zone yet", "code", deviceapi.Code(err))
		return
	}
	if err := a.Store.Q.SetDeviceZone(ctx, db.SetDeviceZoneParams{Zone: zone, ID: fleet.PhoneID, DataID: d.DataID}); err != nil {
		a.Log.Warn("the time zone of the phone is not noted", "err", err)
	}
}
