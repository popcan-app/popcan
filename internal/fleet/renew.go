package fleet

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

// renewTries is how often the image of an update is asked for before the update fails. The phone goes on meanwhile.
const renewTries = 4

// renew downloads the configured image and says whether it is another one than the phone's. The phone is not touched.
func (m *Manager) renew(ctx context.Context, u devices.ImageUpdater) (devices.ImageChange, error) {
	m.mu.Lock()
	if m.renewing {
		m.mu.Unlock()
		return devices.ImageChange{}, devices.ErrState
	}
	m.renewing = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.renewing, m.renewal = false, nil
		m.mu.Unlock()
	}()
	for tries := 0; ; tries++ {
		d := PhoneDownload{Update: true, State: Downloading, Since: m.now().Unix(), MovedAt: m.now().Unix()}
		if tries > 0 {
			m.showRenewal(d)
		}
		ch, err := u.PullImage(ctx, PhoneID, func(f devices.Fetched) {
			// An image that is here already has nothing to show.
			if f.Total == 0 && d.Total == 0 {
				return
			}
			d.Bytes, d.Total, d.Unpacking, d.MovedAt = f.Bytes, f.Total, f.Unpacking, m.now().Unix()
			m.showRenewal(d)
		})
		if ended := ctx.Err(); ended != nil {
			return devices.ImageChange{}, errors.Join(ended, err)
		}
		if !errors.Is(err, devices.ErrDownload) || tries+1 == renewTries {
			return ch, err
		}
		wait := again(m.renewWait, tries)
		d.failed(err, m.now(), wait)
		m.showRenewal(d)
		select {
		case <-ctx.Done():
			return devices.ImageChange{}, ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (m *Manager) showRenewal(d PhoneDownload) {
	m.mu.Lock()
	m.renewal = &d
	m.mu.Unlock()
}

func again(first time.Duration, tries int) time.Duration {
	return min(fetchAgainMax, first<<min(tries, 5))
}

func (d *PhoneDownload) failed(err error, at time.Time, wait time.Duration) {
	d.State, d.Code, d.FailedAt, d.NextTry, d.Unpacking = DownloadFailed, "failed", at.Unix(), at.Add(wait).Unix(), false
	if errors.Is(err, devices.ErrDiskFull) {
		d.Code = "space"
	}
	if errors.Is(err, devices.ErrUnsigned) {
		d.Code = "signature"
	}
}
