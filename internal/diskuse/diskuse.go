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

type DataDir struct {
	Disk
	Bytes int64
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
	Data      func(ctx context.Context) (DataDir, error)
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

func (s *Service) cached() (Breakdown, bool) {
	now := s.o.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last, s.held && now.Before(s.until)
}

func (s *Service) Breakdown(ctx context.Context) Breakdown {
	if b, ok := s.cached(); ok {
		return b
	}
	ch := s.group.DoChan("breakdown", func() (any, error) {
		if b, ok := s.cached(); ok {
			return b, nil
		}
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

func sameDisk(a, b Disk) bool {
	if a.Total <= 0 || b.Total <= 0 {
		return false
	}
	return abs(a.Total-b.Total) <= max(a.Total, b.Total)/1000
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func (s *Service) read(ctx context.Context) Breakdown {
	var data DataDir
	dataOK := false
	if s.o.Data != nil {
		d, err := s.o.Data(ctx)
		data, dataOK = d, err == nil
	}
	source := "none"
	var disk Disk
	if s.o.PhoneDisk != nil {
		if d, ok := s.o.PhoneDisk(ctx); ok && d.Total > 0 {
			disk, source = d, "phone"
		}
	}
	if source == "none" && dataOK && data.Total > 0 {
		disk, source = data.Disk, "server"
	}
	var usage devices.DiskUsage
	ok := false
	if s.o.Provider != nil {
		u, err := s.o.Provider(ctx)
		ok = err == nil && u.Valid()
		usage = u
	}
	var popcan int64
	if dataOK && (source == "server" || sameDisk(disk, data.Disk)) {
		popcan = data.Bytes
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
	others += usage.MoreBytes
	b.OtherPhones += usage.MoreDevices
	for _, i := range usage.Images {
		b.Images = append(b.Images, Image{Role: string(i.Role), Bytes: i.Bytes})
	}
	parts := []Part{
		{ID: "phone", Bytes: mine},
		{ID: "snapshots", Bytes: snaps},
		{ID: "phones", Bytes: others},
		{ID: "images", Bytes: usage.ImageBytes()},
		{ID: "popcan", Bytes: max(popcan, 0) + usage.Agents + usage.Backups},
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
