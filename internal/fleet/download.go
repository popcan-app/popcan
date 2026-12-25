package fleet

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	fetchAgain    = 30 * time.Second
	fetchAgainMax = 10 * time.Minute

	Downloading    = "downloading"
	DownloadFailed = "failed"
)

// PhoneDownload is the first download of the phone's Android. It goes on without the page, and after a failure by itself.
type PhoneDownload struct {
	State    string `json:"state" enum:"downloading,failed"`
	Bytes    int64  `json:"bytes" doc:"What has arrived, of the parts the container engine has named so far"`
	Total    int64  `json:"total,omitempty" doc:"The size of those parts; it can grow, and is absent until the first is known"`
	Since    int64  `json:"since" doc:"When this try began, in Unix seconds"`
	MovedAt  int64  `json:"movedAt" doc:"When something last arrived; a slow connection shows by it"`
	Code     string `json:"code,omitempty" enum:"space,failed" doc:"Why it failed: the disk is full, or the image did not arrive"`
	FailedAt int64  `json:"failedAt,omitempty"`
	NextTry  int64  `json:"nextTry,omitempty" doc:"When Popcan tries again; device-start does so at once. The container engine keeps the parts that are complete"`
}

// fetch downloads the image of a phone that is to be made. A copy asks for it without the phone's lock, so a second one is refused.
func (m *Manager) fetch(ctx context.Context) error {
	p, ok := m.p.(devices.ImageFetcher)
	if !ok {
		return nil
	}
	if has, err := p.HasImage(ctx); err != nil || has {
		m.setDownload(nil)
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	now := m.now().Unix()
	m.mu.Lock()
	if m.stopping > 0 {
		m.mu.Unlock()
		return context.Canceled
	}
	if m.stopFetch != nil {
		m.mu.Unlock()
		return devices.ErrState
	}
	d := PhoneDownload{State: Downloading, Since: now, MovedAt: now}
	show := func() { shown := d; m.download = &shown }
	show()
	m.stopFetch = cancel
	m.mu.Unlock()
	err := p.FetchImage(ctx, func(f devices.Fetched) {
		m.mu.Lock()
		defer m.mu.Unlock()
		d.Bytes, d.Total, d.MovedAt = f.Bytes, f.Total, m.now().Unix()
		show()
	})
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopFetch = nil
	if !errors.Is(err, devices.ErrDownload) && !errors.Is(err, devices.ErrDiskFull) || ctx.Err() != nil {
		m.download, m.fetchTries = nil, 0
		return errors.Join(err, ctx.Err())
	}
	at := m.now()
	d.State, d.Code, d.FailedAt = DownloadFailed, "failed", at.Unix()
	d.NextTry = at.Add(min(fetchAgainMax, fetchAgain<<min(m.fetchTries, 5))).Unix()
	if errors.Is(err, devices.ErrDiskFull) {
		d.Code = "space"
	}
	show()
	m.fetchTries++
	return err
}

func (m *Manager) setDownload(d *PhoneDownload) {
	m.mu.Lock()
	m.download, m.fetchTries = d, 0
	m.mu.Unlock()
}

func (m *Manager) downloading() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stopFetch != nil
}

// endFetch ends the download that runs and lets none begin until the answer is called.
func (m *Manager) endFetch() func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopping++
	if m.stopFetch != nil {
		m.stopFetch()
	}
	return func() {
		m.mu.Lock()
		m.stopping--
		m.mu.Unlock()
	}
}

// fetchDue says that no failed download waits for its next try.
func (m *Manager) fetchDue() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.download == nil || m.download.State != DownloadFailed || m.now().Unix() >= m.download.NextTry
}

// needsFetch says that the phone was never made here and its image is not here either, so a start takes minutes.
func (m *Manager) needsFetch(ctx context.Context) bool {
	p, ok := m.p.(devices.ImageFetcher)
	if !ok {
		return false
	}
	if _, err := m.p.Get(ctx, PhoneID); !errors.Is(err, devices.ErrNotFound) {
		return false
	}
	has, err := p.HasImage(ctx)
	return err == nil && !has
}

// later leaves the start to Run, which goes on with it until it works or the owner turns the phone off.
func (m *Manager) later(ctx context.Context) error {
	if err := m.setDesired(ctx, desiredRunning); err != nil {
		return err
	}
	m.fresh()
	m.setDownload(nil)
	m.resumed.Store(false)
	return nil
}

func (m *Manager) wakeUp() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}
