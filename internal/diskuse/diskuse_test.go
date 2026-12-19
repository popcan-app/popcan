package diskuse_test

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/diskuse"
)

var usage = devices.DiskUsage{
	Devices: []devices.DeviceDisk{{ID: "other", Data: 50, Snapshots: 5}, {ID: "phone", Data: 100, Snapshots: 30, Containers: 20}},
	Images:  []devices.ImageDisk{{Role: devices.ImageDevice, Bytes: 2800}, {Role: devices.ImageServer, Bytes: 140}},
}

func TestCompose(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		disk   diskuse.Disk
		usage  devices.DiskUsage
		known  bool
		popcan int64
		want   diskuse.Breakdown
	}{
		{
			name: "everything known", source: "phone", disk: diskuse.Disk{Total: 10000, Free: 3600}, usage: usage, known: true, popcan: 22,
			want: diskuse.Breakdown{
				Available: true, Source: "phone", Total: 10000, Free: 3600, Used: 6400, OtherPhones: 1,
				Parts:  []diskuse.Part{{ID: "phone", Bytes: 120}, {ID: "snapshots", Bytes: 30}, {ID: "phones", Bytes: 55}, {ID: "images", Bytes: 2940}, {ID: "popcan", Bytes: 22}, {ID: "system", Bytes: 3233}},
				Images: []diskuse.Image{{Role: "device", Bytes: 2800}, {Role: "server", Bytes: 140}},
			},
		},
		{
			name: "parts past used leave no negative system", source: "server", disk: diskuse.Disk{Total: 1000, Free: 900}, usage: usage, known: true,
			want: diskuse.Breakdown{
				Available: true, Source: "server", Total: 1000, Free: 900, Used: 100, OtherPhones: 1,
				Parts:  []diskuse.Part{{ID: "phone", Bytes: 120}, {ID: "snapshots", Bytes: 30}, {ID: "phones", Bytes: 55}, {ID: "images", Bytes: 2940}, {ID: "system", Bytes: 0}},
				Images: []diskuse.Image{{Role: "device", Bytes: 2800}, {Role: "server", Bytes: 140}},
			},
		},
		{
			name: "agents count as popcan and devices past the cap as other phones", source: "phone", disk: diskuse.Disk{Total: 10000, Free: 3600},
			usage: devices.DiskUsage{Devices: usage.Devices, MoreDevices: 2, MoreBytes: 45, Images: usage.Images, Agents: 8}, known: true, popcan: 22,
			want: diskuse.Breakdown{
				Available: true, Source: "phone", Total: 10000, Free: 3600, Used: 6400, OtherPhones: 3,
				Parts:  []diskuse.Part{{ID: "phone", Bytes: 120}, {ID: "snapshots", Bytes: 30}, {ID: "phones", Bytes: 100}, {ID: "images", Bytes: 2940}, {ID: "popcan", Bytes: 30}, {ID: "system", Bytes: 3180}},
				Images: []diskuse.Image{{Role: "device", Bytes: 2800}, {Role: "server", Bytes: 140}},
			},
		},
		{
			name: "provider cannot tell", source: "phone", disk: diskuse.Disk{Total: 1000, Free: 400}, known: false, popcan: 5,
			want: diskuse.Breakdown{Source: "phone", Total: 1000, Free: 400, Used: 600, Parts: []diskuse.Part{}, Images: []diskuse.Image{}},
		},
		{
			name: "no disk", source: "none", usage: usage, known: true,
			want: diskuse.Breakdown{Source: "none", Parts: []diskuse.Part{}, Images: []diskuse.Image{}},
		},
		{
			name: "free past total and negative clamp", source: "phone", disk: diskuse.Disk{Total: 100, Free: 500}, known: true, popcan: -3,
			want: diskuse.Breakdown{Available: true, Source: "phone", Total: 100, Free: 100, Parts: []diskuse.Part{{ID: "phone"}, {ID: "system"}}, Images: []diskuse.Image{}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := diskuse.Compose("phone", tc.source, tc.disk, tc.usage, tc.known, tc.popcan)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestComposeProperties(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		disk := diskuse.Disk{Total: r.Int64N(1 << 40), Free: r.Int64N(1<<40) - 1<<20}
		u := devices.DiskUsage{Devices: []devices.DeviceDisk{{ID: "phone", Data: r.Int64N(1 << 36)}}, Images: []devices.ImageDisk{{Role: devices.ImageDevice, Bytes: r.Int64N(1 << 34)}}}
		b := diskuse.Compose("phone", "phone", disk, u, true, r.Int64N(1<<30))
		if b.Free < 0 || b.Used < 0 || b.Free+b.Used != b.Total {
			t.Fatalf("%+v", b)
		}
		var sum int64
		for _, p := range b.Parts {
			if p.Bytes < 0 {
				t.Fatalf("negative %+v", b)
			}
			sum += p.Bytes
		}
		if b.Available && sum < b.Used {
			t.Fatalf("parts %d below used %d", sum, b.Used)
		}
		if b.Parts[len(b.Parts)-1].ID != "system" {
			t.Fatalf("order %+v", b.Parts)
		}
	}
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func service(c *clock, calls *atomic.Int32, gate chan struct{}, fail *atomic.Bool) (*diskuse.Service, chan struct{}) {
	return serviceAt(c.now, calls, gate, fail)
}

func serviceAt(now func() time.Time, calls *atomic.Int32, gate chan struct{}, fail *atomic.Bool) (*diskuse.Service, chan struct{}) {
	started := make(chan struct{}, 1)
	return diskuse.New(diskuse.Options{
		Phone:     "phone",
		PhoneDisk: func(context.Context) (diskuse.Disk, bool) { return diskuse.Disk{}, false },
		Data: func(context.Context) (diskuse.DataDir, error) {
			return diskuse.DataDir{Total: 10000, Free: 4000, Bytes: 10}, nil
		},
		Provider: func(context.Context) (devices.DiskUsage, error) {
			calls.Add(1)
			if gate != nil {
				select {
				case started <- struct{}{}:
				default:
				}
				<-gate
			}
			if fail != nil && fail.Load() {
				return devices.DiskUsage{}, devices.ErrUnavailable
			}
			return usage, nil
		},
		Now: now,
		TTL: 30 * time.Second,
	}), started
}

func TestCacheAndSingleFlight(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	var calls atomic.Int32
	gate := make(chan struct{})
	s, started := service(c, &calls, gate, nil)
	var wg sync.WaitGroup
	results := make([]diskuse.Breakdown, 8)
	for i := range results {
		wg.Go(func() { results[i] = s.Breakdown(t.Context()) })
	}
	<-started
	close(gate)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("calls %d", calls.Load())
	}
	for _, r := range results {
		if !r.Available || r.Source != "server" || r.Used != 6000 {
			t.Fatalf("%+v", r)
		}
	}
	s.Breakdown(t.Context())
	c.add(29 * time.Second)
	s.Breakdown(t.Context())
	if calls.Load() != 1 {
		t.Fatalf("cached calls %d", calls.Load())
	}
	c.add(2 * time.Second)
	s.Breakdown(t.Context())
	if calls.Load() != 2 {
		t.Fatalf("expired calls %d", calls.Load())
	}
}

func TestPopcanDataOnlyCountsOnTheSameDisk(t *testing.T) {
	for _, tc := range []struct {
		name   string
		phone  diskuse.Disk
		data   diskuse.DataDir
		err    error
		source string
		total  int64
		popcan int64
		reads  int32
	}{
		{"same disk", diskuse.Disk{Total: 10000, Free: 4000}, diskuse.DataDir{Total: 10000, Free: 3990, Bytes: 10}, nil, "phone", 10000, 10, 1},
		{"same disk, rounded", diskuse.Disk{Total: 1_000_000, Free: 4000}, diskuse.DataDir{Total: 1_000_500, Free: 3990, Bytes: 10}, nil, "phone", 1_000_000, 10, 1},
		{"another disk", diskuse.Disk{Total: 10000, Free: 4000}, diskuse.DataDir{Total: 50000, Free: 3990, Bytes: 10}, nil, "phone", 10000, 0, 1},
		{"data dir disk unknown", diskuse.Disk{Total: 10000, Free: 4000}, diskuse.DataDir{Bytes: 10}, nil, "phone", 10000, 0, 1},
		{"phone off", diskuse.Disk{}, diskuse.DataDir{Total: 50000, Free: 3990, Bytes: 10}, nil, "server", 50000, 10, 1},
		{"data dir unreadable", diskuse.Disk{Total: 10000, Free: 4000}, diskuse.DataDir{Total: 10000, Bytes: 10}, errors.New("boom"), "phone", 10000, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads atomic.Int32
			s := diskuse.New(diskuse.Options{
				Phone:     "phone",
				PhoneDisk: func(context.Context) (diskuse.Disk, bool) { return tc.phone, tc.phone.Total > 0 },
				Data: func(context.Context) (diskuse.DataDir, error) {
					reads.Add(1)
					return tc.data, tc.err
				},
				Provider: func(context.Context) (devices.DiskUsage, error) { return devices.DiskUsage{}, nil },
			})
			b := s.Breakdown(t.Context())
			var popcan int64
			for _, p := range b.Parts {
				if p.ID == "popcan" {
					popcan = p.Bytes
				}
			}
			if b.Source != tc.source || b.Total != tc.total || popcan != tc.popcan || reads.Load() != tc.reads {
				t.Fatalf("%+v reads %d", b, reads.Load())
			}
		})
	}
}

func TestCallersAroundTheEndOfAReadShareIt(t *testing.T) {
	for range 20 {
		c := &clock{t: time.Unix(1_800_000_000, 0)}
		var calls atomic.Int32
		gate := make(chan struct{})
		s, started := service(c, &calls, gate, nil)
		var wg sync.WaitGroup
		wg.Go(func() { s.Breakdown(t.Context()) })
		<-started
		for i := range 400 {
			if i == 200 {
				close(gate)
			}
			wg.Go(func() { s.Breakdown(t.Context()) })
		}
		wg.Wait()
		if calls.Load() != 1 {
			t.Fatalf("calls %d", calls.Load())
		}
	}
}

func TestUnavailableIsRetriedSooner(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	var calls atomic.Int32
	var fail atomic.Bool
	fail.Store(true)
	s, _ := service(c, &calls, nil, &fail)
	if b := s.Breakdown(t.Context()); b.Available || b.Total != 10000 {
		t.Fatalf("%+v", b)
	}
	fail.Store(false)
	c.add(6 * time.Second)
	if b := s.Breakdown(t.Context()); !b.Available {
		t.Fatalf("%+v", b)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls %d", calls.Load())
	}
}

func TestCancelledCallerGetsNothingAndLeavesTheReadRunning(t *testing.T) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	var calls atomic.Int32
	gate := make(chan struct{})
	s, started := service(c, &calls, gate, nil)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan diskuse.Breakdown)
	go func() { done <- s.Breakdown(ctx) }()
	<-started
	cancel()
	if b := <-done; b.Available || b.Source != "none" {
		t.Fatalf("%+v", b)
	}
	close(gate)
	if b := s.Breakdown(t.Context()); !b.Available || calls.Load() != 1 {
		t.Fatalf("%+v calls %d", b, calls.Load())
	}
}

func TestAPI(t *testing.T) {
	e := apitest.New(t)
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	var calls atomic.Int32
	s, _ := service(c, &calls, nil, nil)
	diskuse.Register(e.API, s)
	e.Start()
	if code, _ := e.Do(http.MethodGet, "/api/v1/storage/disk", ""); code != http.StatusUnauthorized {
		t.Fatalf("anonymous %d", code)
	}
	_, other, err := e.Auth.CreateAPIToken(t.Context(), "other", []string{"devices.read"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = other
	if code, _ := e.Do(http.MethodGet, "/api/v1/storage/disk", ""); code != http.StatusForbidden {
		t.Fatalf("without settings.read %d", code)
	}
	_, ro, err := e.Auth.CreateAPIToken(t.Context(), "ro", []string{"settings.read"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = ro
	code, body := e.Do(http.MethodGet, "/api/v1/storage/disk", "")
	var b diskuse.Breakdown
	if code != http.StatusOK || json.Unmarshal([]byte(body), &b) != nil || !b.Available || len(b.Parts) == 0 {
		t.Fatalf("%d %s", code, body)
	}
}
