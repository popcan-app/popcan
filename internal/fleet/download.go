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

// PhoneDownload is a download of the phone's Android. The first one begins with the server, before anybody asks for the
// phone, and goes on without the page and after a failure by itself. The one of an update goes on beside the phone.
type PhoneDownload struct {
	State     string `json:"state" enum:"downloading,failed"`
	Update    bool   `json:"update,omitempty" doc:"A newer Android for a phone that is here. The phone goes on as it is until everything has arrived"`
	Bytes     int64  `json:"bytes" doc:"What has arrived, of the parts the container engine has named so far"`
	Total     int64  `json:"total,omitempty" doc:"The size of those parts; it can grow, and is absent until the first is known"`
	Unpacking bool   `json:"unpacking,omitempty" doc:"Everything has arrived and is being unpacked; the numbers stand still for up to a minute or so, which is no slow connection"`
	Since     int64  `json:"since" doc:"When this try began, in Unix seconds"`
	MovedAt   int64  `json:"movedAt" doc:"When something last arrived; a slow connection shows by it"`
	Code      string `json:"code,omitempty" enum:"space,signature,failed" doc:"Why it failed: the disk is full, nobody of Popcan signed the image, or it did not arrive"`
	FailedAt  int64  `json:"failedAt,omitempty"`
	NextTry   int64  `json:"nextTry,omitempty" doc:"When Popcan tries again; device-start does so at once for a phone that is not here yet. It begins at zero, unless the engine had unpacked the first parts already"`
}

// fetch downloads the image of a phone that is to be made. A copy asks for it without the phone's lock, so a second one is refused.
func (m *Manager) fetch(ctx context.Context) error {
	run, err := m.beginFetch(ctx, false)
	if run == nil {
		return err
	}
	return run()
}

// beginFetch claims the one download and answers what does it, or nothing when the image is here or a Stop came before a download ahead.
func (m *Manager) beginFetch(ctx context.Context, ahead bool) (func() error, error) {
	p, ok := m.p.(devices.ImageFetcher)
	if !ok {
		return nil, nil
	}
	if has, err := p.HasImage(ctx); err != nil || has {
		m.forgetDownload()
		return nil, err
	}
	now := m.now().Unix()
	m.mu.Lock()
	defer m.mu.Unlock()
	if ahead && m.fetchedAhead.Load() {
		return nil, nil
	}
	if m.stopping > 0 {
		return nil, context.Canceled
	}
	if m.stopFetch != nil {
		return nil, devices.ErrState
	}
	ctx, m.stopFetch = context.WithCancel(ctx)
	d := PhoneDownload{State: Downloading, Since: now, MovedAt: now}
	m.download = &d
	return func() error { return m.runFetch(ctx, p, d) }, nil
}

func (m *Manager) runFetch(ctx context.Context, p devices.ImageFetcher, d PhoneDownload) error {
	show := func() { shown := d; m.download = &shown }
	err := p.FetchImage(ctx, func(f devices.Fetched) {
		m.mu.Lock()
		defer m.mu.Unlock()
		d.Bytes, d.Total, d.Unpacking, d.MovedAt = f.Bytes, f.Total, f.Unpacking, m.now().Unix()
		show()
	})
	m.mu.Lock()
	defer m.mu.Unlock()
	ended := ctx.Err()
	if err == nil {
		m.arrivedLocked()
	}
	m.stopFetch()
	m.stopFetch = nil
	if !notFetched(err) || ended != nil {
		m.download, m.fetchTries = nil, 0
		return errors.Join(err, ended)
	}
	d.failed(err, m.now(), again(fetchAgain, m.fetchTries))
	show()
	m.fetchTries++
	return err
}

func notFetched(err error) bool {
	return errors.Is(err, devices.ErrDownload) || errors.Is(err, devices.ErrDiskFull) || errors.Is(err, devices.ErrUnsigned)
}

// fetchAhead downloads the image of a phone nobody has asked for yet, so that its first start is short. Only Run calls it.
func (m *Manager) fetchAhead(ctx context.Context) {
	if m.fetchedAhead.Load() || m.downloading() || !m.fetchDue() || !m.mayOrder() {
		return
	}
	if _, err := m.look(ctx); !errors.Is(err, devices.ErrNotFound) {
		if err == nil {
			m.fetchedAhead.Store(true)
		}
		return
	}
	run, err := m.beginFetch(ctx, true)
	if run == nil {
		if err == nil {
			m.fetchedAhead.Store(true)
		}
		return
	}
	m.reviving.Go(func() {
		err := m.told(run())
		if waits(err) {
			return
		}
		if err == nil || errors.Is(err, devices.ErrHost) {
			m.fetchedAhead.Store(true)
		} else if notFetched(err) {
			_ = m.started(err)
		}
		m.wakeUp()
	})
}

// forgetDownload drops what a download that ended left; one that runs keeps its progress.
func (m *Manager) forgetDownload() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopFetch == nil {
		m.download, m.fetchTries = nil, 0
	}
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
	m.forgetDownload()
	m.resumed.Store(false)
	return nil
}

func (m *Manager) wakeUp() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}
