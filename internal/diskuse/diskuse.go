package diskuse

import (
	"context"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/popcan-app/popcan/internal/devices"
)

const (
	DefaultTTL = 30 * time.Second
	failTTL    = 5 * time.Second
	readWait   = 20 * time.Second
)

type Disk struct {
	Total int64
	Free  int64
}

type Part struct {
	ID    string `json:"id" enum:"phone,snapshots,phones,images,popcan,system"`
	Bytes int64  `json:"bytes"`
}

type Image struct {
	Role  string `json:"role" enum:"device,server,agents"`
	Bytes int64  `json:"bytes"`
}

type Breakdown struct {
	Available   bool    `json:"available" doc:"False when the devices provider cannot tell what takes the disk or the disk's size is unknown; the panel then hides the breakdown"`
	Source      string  `json:"source" enum:"phone,server,none" doc:"phone: total and free from the phone's own report on its data partition; server: from the disk of Popcan's data directory"`
	Total       int64   `json:"total"`
	Free        int64   `json:"free"`
	Used        int64   `json:"used"`
	Parts       []Part  `json:"parts" doc:"In a fixed order; system is used minus the rest, never negative"`
	Images      []Image `json:"images" doc:"Popcan's images by role; a layer shared by several counts once, for the first role"`
	OtherPhones int     `json:"otherPhones" doc:"Other devices on the same engine whose data is in the phones part"`
}

type Options struct {
	Phone     string
	PhoneDisk func(ctx context.Context) (Disk, bool)
	DataDisk  func(ctx context.Context) (Disk, bool)
	Popcan    func(ctx context.Context) (int64, error)
	Provider  func(ctx context.Context) (devices.DiskUsage, error)
	Now       func() time.Time
	TTL       time.Duration
}

type Service struct {
	o     Options
	group singleflight.Group

	mu    sync.Mutex
	last  Breakdown
	until time.Time
	held  bool
}

func New(o Options) *Service {
	if o.TTL <= 0 {
		o.TTL = DefaultTTL
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o}
}

func (s *Service) Breakdown(ctx context.Context) Breakdown {
	s.mu.Lock()
	if s.held && s.o.Now().Before(s.until) {
		b := s.last
		s.mu.Unlock()
		return b
	}
	s.mu.Unlock()
	ch := s.group.DoChan("breakdown", func() (any, error) {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readWait)
		defer cancel()
		b := s.read(rctx)
		ttl := s.o.TTL
		if !b.Available {
			ttl = min(ttl, failTTL)
		}
		s.mu.Lock()
		s.last, s.until, s.held = b, s.o.Now().Add(ttl), true
		s.mu.Unlock()
		return b, nil
	})
	select {
	case r := <-ch:
		return r.Val.(Breakdown)
	case <-ctx.Done():
		return Breakdown{Source: "none", Parts: []Part{}, Images: []Image{}}
	}
}

func (s *Service) read(ctx context.Context) Breakdown {
	source := "none"
	var disk Disk
	if s.o.PhoneDisk != nil {
		if d, ok := s.o.PhoneDisk(ctx); ok && d.Total > 0 {
			disk, source = d, "phone"
		}
	}
	if source == "none" && s.o.DataDisk != nil {
		if d, ok := s.o.DataDisk(ctx); ok && d.Total > 0 {
			disk, source = d, "server"
		}
	}
	var usage devices.DiskUsage
	ok := false
	if s.o.Provider != nil {
		u, err := s.o.Provider(ctx)
		ok = err == nil && u.Valid()
		usage = u
	}
	var popcan int64
	if s.o.Popcan != nil {
		if n, err := s.o.Popcan(ctx); err == nil {
			popcan = n
		}
	}
	return Compose(s.o.Phone, source, disk, usage, ok, popcan)
}

func Compose(phone, source string, disk Disk, usage devices.DiskUsage, known bool, popcan int64) Breakdown {
	b := Breakdown{Source: source, Parts: []Part{}, Images: []Image{}}
	if source == "none" || disk.Total <= 0 {
		b.Source = "none"
		return b
	}
	b.Total = disk.Total
	b.Free = min(max(disk.Free, 0), disk.Total)
	b.Used = b.Total - b.Free
	if !known {
		return b
	}
	b.Available = true
	var mine, snaps, others int64
	for _, d := range usage.Devices {
		if d.ID == phone {
			mine += d.Data + d.Containers
			snaps += d.Snapshots
			continue
		}
		others += d.Bytes()
		b.OtherPhones++
	}
	for _, i := range usage.Images {
		b.Images = append(b.Images, Image{Role: string(i.Role), Bytes: i.Bytes})
	}
	parts := []Part{
		{ID: "phone", Bytes: mine},
		{ID: "snapshots", Bytes: snaps},
		{ID: "phones", Bytes: others},
		{ID: "images", Bytes: usage.ImageBytes()},
		{ID: "popcan", Bytes: max(popcan, 0)},
	}
	var known64 int64
	for _, p := range parts {
		known64 += p.Bytes
		if p.Bytes > 0 || p.ID == "phone" {
			b.Parts = append(b.Parts, p)
		}
	}
	b.Parts = append(b.Parts, Part{ID: "system", Bytes: max(b.Used-known64, 0)})
	return b
}
