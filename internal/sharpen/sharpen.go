package sharpen

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/imgmatch"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrUnsupported = errors.New("sharpen: the phone cannot list app images")
	ErrGone        = errors.New("sharpen: the cached file is gone or no longer a picture")
)

const (
	QueueSize     = 16
	ListMax       = 5000
	MaxRows       = 50000
	MaxPixels     = 16_000_000
	MaxFileBytes  = 6 << 20
	HashPerJob    = 150
	BytesPerJob   = 48 << 20
	JobTime       = 20 * time.Second
	Verified      = 8
	VerifyPerJob  = 16
	FullEvery     = 24 * time.Hour
	listSlack     = time.Minute
	minGain       = 1.2
	minCropSide   = 24
	wholeFraction = 0.02
)

type Entry struct {
	Path   string
	Size   int64
	Mtime  int64
	Probed bool
	Format string
	Width  int
	Height int
	Offset int64
}

type Listing struct {
	Entries   []Entry
	Truncated bool
}

type Device interface {
	TopApp(ctx context.Context, display int) (pkg string, user int, err error)
	Images(ctx context.Context, pkg string, user int, since int64, limit int) (Listing, error)
	Image(ctx context.Context, pkg string, user int, path string, offset int64) ([]byte, error)
}

type Assets interface {
	Read(ctx context.Context, id string) (assets.Asset, []byte, error)
	MarkPending(ctx context.Context, id string, matcher int) (assets.Asset, error)
	Upgrade(ctx context.Context, id string, data []byte) (assets.Asset, error)
	Settle(ctx context.Context, id string) error
	SettleAll(ctx context.Context) error
	Get(ctx context.Context, id string) (assets.Asset, error)
}

type Options struct {
	Device  Device
	Assets  Assets
	Q       *db.Queries
	Allowed func(ctx context.Context, pkg string, user int) bool
	Now     func() time.Time
	Pause   func(ctx context.Context, d time.Duration)
	Wait    time.Duration
	JobTime time.Duration
	MaxRows int64
	Log     *slog.Logger
}

type Job struct {
	Asset   string
	Owner   string
	Display int
	Width   int
	Height  int
}

type request struct {
	Job
	pkg  string
	user int
	done chan struct{}
}

type Service struct {
	o     Options
	queue chan request
	mu    sync.Mutex
	stats Stats
}

type Stats struct {
	Jobs     int
	Upgraded int
	Listed   int
	Hashed   int
	Read     int64
	Verified int
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Pause == nil {
		o.Pause = sleep
	}
	if o.Wait <= 0 {
		o.Wait = 2 * time.Second
	}
	if o.JobTime <= 0 {
		o.JobTime = JobTime
	}
	if o.MaxRows <= 0 {
		o.MaxRows = MaxRows
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{o: o, queue: make(chan request, QueueSize)}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (s *Service) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

func (s *Service) count(f func(*Stats)) {
	s.mu.Lock()
	f(&s.stats)
	s.mu.Unlock()
}

func (s *Service) Run(ctx context.Context) {
	_ = s.o.Assets.SettleAll(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-s.queue:
			s.handle(ctx, r)
		}
	}
}

func (s *Service) handle(ctx context.Context, r request) {
	defer close(r.done)
	defer func() {
		if p := recover(); p != nil {
			s.o.Log.Warn("asset upgrade failed", "asset", r.Asset)
		}
		_ = s.o.Assets.Settle(context.WithoutCancel(ctx), r.Asset)
	}()
	jctx, cancel := context.WithTimeout(ctx, s.o.JobTime)
	defer cancel()
	s.count(func(st *Stats) { st.Jobs++ })
	if err := s.process(jctx, r); err != nil {
		s.o.Log.Debug("asset upgrade skipped", "asset", r.Asset, "err", err)
	}
}

func (s *Service) Request(ctx context.Context, j Job, saved assets.Asset) assets.Asset {
	if min(j.Width, j.Height) < minCropSide || !retry(saved) || saved.Owner != j.Owner {
		return saved
	}
	tctx, cancel := context.WithTimeout(ctx, time.Second)
	pkg, user, err := s.o.Device.TopApp(tctx, j.Display)
	cancel()
	if err != nil || pkg == "" || !deviceapi.ValidProfileUser(user) || (s.o.Allowed != nil && !s.o.Allowed(ctx, pkg, user)) {
		return saved
	}
	r := request{Job: j, pkg: pkg, user: user, done: make(chan struct{})}
	pending, err := s.o.Assets.MarkPending(ctx, j.Asset, imgmatch.Version)
	if err != nil || pending.Upgrade != assets.UpgradePending {
		return saved
	}
	select {
	case s.queue <- r:
	default:
		_ = s.o.Assets.Settle(ctx, j.Asset)
		if a, err := s.o.Assets.Get(ctx, j.Asset); err == nil {
			return a
		}
		return saved
	}
	t := time.NewTimer(s.o.Wait)
	defer t.Stop()
	select {
	case <-r.done:
	case <-t.C:
	case <-ctx.Done():
	}
	if a, err := s.o.Assets.Get(context.WithoutCancel(ctx), j.Asset); err == nil {
		return a
	}
	return pending
}

func retry(a assets.Asset) bool {
	return a.Upgrade == "" || a.Upgrade == assets.UpgradeKept && a.Matcher < imgmatch.Version
}

type candidate struct {
	row    db.ListAppImagesRow
	hashes []imgmatch.Window
}

type best struct {
	path   string
	data   []byte
	region image.Rectangle
	whole  bool
	format string
	score  float64
}

func (b *best) consider(path, format string, data []byte, img image.Image, m imgmatch.Match) {
	px := m.Region.Dx() * m.Region.Dy()
	if b.data != nil {
		cur := b.region.Dx() * b.region.Dy()
		if px < cur || px == cur && m.Score <= b.score {
			return
		}
	}
	bb := img.Bounds()
	tolX, tolY := int(float64(bb.Dx())*wholeFraction)+1, int(float64(bb.Dy())*wholeFraction)+1
	whole := m.Region.Min.X-bb.Min.X <= tolX && m.Region.Min.Y-bb.Min.Y <= tolY && bb.Max.X-m.Region.Max.X <= tolX && bb.Max.Y-m.Region.Max.Y <= tolY
	*b = best{path: path, data: data, region: m.Region, whole: whole, format: format, score: m.Score}
}

func (s *Service) process(ctx context.Context, r request) error {
	a, raw, err := s.o.Assets.Read(ctx, r.Asset)
	if err != nil {
		return err
	}
	crop, _, err := images.Decode(raw)
	if err != nil {
		return err
	}
	q, ok := imgmatch.NewQuery(crop, r.Width, r.Height)
	if !ok {
		return errors.New("crop without contrast")
	}
	rows, err := s.sync(ctx, r.pkg, r.user)
	if err != nil {
		return err
	}
	var fresh, known []candidate
	for _, row := range rows {
		if !imgmatch.Plausible(int(row.Width), int(row.Height), r.Width, r.Height) || row.Width > assets.MaxSide || row.Height > assets.MaxSide ||
			row.Width*row.Height > MaxPixels || row.Size-row.Start > MaxFileBytes {
			continue
		}
		if row.Hashes == nil {
			fresh = append(fresh, candidate{row: row})
			continue
		}
		ws, err := imgmatch.DecodeHashes(row.Hashes)
		if err != nil {
			continue
		}
		known = append(known, candidate{row: row, hashes: ws})
	}
	var b best
	verified := 0
	dist := make([]int, len(known))
	px := make([]int, len(known))
	for i, c := range known {
		dist[i], px[i] = q.Distance(c.hashes), int(c.row.Width*c.row.Height)
	}
	for _, i := range imgmatch.Rank(dist, px, Verified) {
		if ctx.Err() != nil {
			break
		}
		c := known[i].row
		started := s.o.Now()
		data, img, err := s.load(ctx, r.pkg, r.user, c)
		if errors.Is(err, ErrGone) {
			_ = s.o.Q.DeleteAppImage(ctx, db.DeleteAppImageParams{Package: r.pkg, UserID: int64(r.user), Path: c.Path})
		}
		if err == nil {
			verified++
			s.count(func(st *Stats) { st.Verified++ })
			if m, ok := q.Verify(img); ok {
				b.consider(c.Path, c.Format, data, img, m)
			}
		}
		s.o.Pause(ctx, s.o.Now().Sub(started))
	}
	var spent int64
	for n, c := range fresh {
		if n >= HashPerJob || spent >= BytesPerJob || ctx.Err() != nil {
			break
		}
		started := s.o.Now()
		data, img, err := s.load(ctx, r.pkg, r.user, c.row)
		spent += c.row.Size - c.row.Start
		var hashes []byte
		switch {
		case errors.Is(err, ErrGone):
			_ = s.o.Q.DeleteAppImage(ctx, db.DeleteAppImageParams{Package: r.pkg, UserID: int64(r.user), Path: c.row.Path})
		case err == nil:
			ws := imgmatch.Hashes(imgmatch.Thumb(img, imgmatch.CandidateSide), img.Bounds().Dx(), img.Bounds().Dy())
			hashes = imgmatch.EncodeHashes(ws)
			s.count(func(st *Stats) { st.Hashed++ })
			if q.Distance(ws) <= imgmatch.MaxDistance && verified < VerifyPerJob {
				verified++
				s.count(func(st *Stats) { st.Verified++ })
				if m, ok := q.Verify(img); ok {
					b.consider(c.row.Path, c.row.Format, data, img, m)
				}
			}
		case ctx.Err() == nil:
			hashes = []byte{}
		}
		if hashes != nil {
			_ = s.o.Q.SetAppImageHashes(ctx, db.SetAppImageHashesParams{Hashes: hashes, Package: r.pkg, UserID: int64(r.user), Path: c.row.Path, Size: c.row.Size, Mtime: c.row.Mtime})
		}
		s.o.Pause(ctx, s.o.Now().Sub(started))
	}
	if b.data == nil {
		return errors.New("no match")
	}
	if float64(b.region.Dx()*b.region.Dy()) < minGain*float64(a.Width*a.Height) {
		return errors.New("no sharper copy")
	}
	out := b.data
	if !b.whole {
		img, _, err := images.Decode(b.data)
		if err != nil {
			return err
		}
		sub, err := images.Crop(img, b.region.Min.X, b.region.Min.Y, b.region.Dx(), b.region.Dy())
		if err != nil {
			return err
		}
		format, quality := "png", 0
		if b.format == "jpeg" {
			format, quality = "jpeg", 92
		}
		if out, err = images.Encode(sub, format, quality); err != nil {
			return err
		}
		if len(out) > assets.MaxBytes && format == "png" {
			if out, err = images.Encode(sub, "jpeg", 92); err != nil {
				return err
			}
		}
	}
	if _, err := s.o.Assets.Upgrade(ctx, r.Asset, out); err != nil {
		return err
	}
	s.count(func(st *Stats) { st.Upgraded++ })
	s.o.Log.Info("asset upgraded from an app cache", "asset", r.Asset, "fromWidth", a.Width, "fromHeight", a.Height, "width", b.region.Dx(), "height", b.region.Dy())
	return nil
}

func (s *Service) load(ctx context.Context, pkg string, user int, row db.ListAppImagesRow) ([]byte, image.Image, error) {
	data, err := s.o.Device.Image(ctx, pkg, user, row.Path, row.Start)
	if err != nil {
		return nil, nil, err
	}
	s.count(func(st *Stats) { st.Read += int64(len(data)) })
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width*cfg.Height > MaxPixels || cfg.Width > assets.MaxSide || cfg.Height > assets.MaxSide {
		return nil, nil, ErrGone
	}
	img, _, err := images.Decode(data)
	if err != nil {
		return nil, nil, ErrGone
	}
	return data, img, nil
}

func (s *Service) sync(ctx context.Context, pkg string, user int) ([]db.ListAppImagesRow, error) {
	now := s.o.Now()
	uid := int64(user)
	rows, err := s.o.Q.ListAppImages(ctx, db.ListAppImagesParams{Package: pkg, UserID: uid})
	if err != nil {
		return nil, err
	}
	since := int64(0)
	full := true
	scan, err := s.o.Q.GetAppImageScan(ctx, db.GetAppImageScanParams{Package: pkg, UserID: uid})
	switch {
	case err == nil && now.Sub(time.UnixMilli(scan.FullAt)) < FullEvery && len(rows) > 0:
		since, full = rows[0].Mtime-listSlack.Milliseconds(), false
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}
	list, err := s.o.Device.Images(ctx, pkg, user, max(since, 0), ListMax)
	if err != nil {
		return nil, err
	}
	s.count(func(st *Stats) { st.Listed += len(list.Entries) })
	stored := make(map[string]db.ListAppImagesRow, len(rows))
	for _, r := range rows {
		stored[r.Path] = r
	}
	seen := make(map[string]bool, len(list.Entries))
	for _, e := range list.Entries {
		seen[e.Path] = true
		old, ok := stored[e.Path]
		switch {
		case e.Probed && (!ok || old.Size != e.Size || old.Mtime != e.Mtime || old.Start != e.Offset):
			err = s.o.Q.UpsertAppImage(ctx, db.UpsertAppImageParams{Package: pkg, UserID: uid, Path: e.Path, Size: e.Size, Mtime: e.Mtime, Format: e.Format, Width: int64(e.Width), Height: int64(e.Height), Start: e.Offset})
		case !e.Probed && ok && (old.Size != e.Size || old.Mtime != e.Mtime):
			err = s.o.Q.DeleteAppImage(ctx, db.DeleteAppImageParams{Package: pkg, UserID: uid, Path: e.Path})
		}
		if err != nil {
			return nil, err
		}
	}
	covered := int64(-1)
	if list.Truncated {
		covered = math.MaxInt64
		for _, e := range list.Entries {
			covered = min(covered, e.Mtime)
		}
	}
	for _, r := range rows {
		if !seen[r.Path] && r.Mtime > covered {
			if err := s.o.Q.DeleteAppImage(ctx, db.DeleteAppImageParams{Package: pkg, UserID: uid, Path: r.Path}); err != nil {
				return nil, err
			}
		}
	}
	fullAt := now.UnixMilli()
	if !full {
		fullAt = scan.FullAt
	}
	if err := s.o.Q.SetAppImageScan(ctx, db.SetAppImageScanParams{Package: pkg, UserID: uid, ListedAt: now.UnixMilli(), FullAt: fullAt}); err != nil {
		return nil, err
	}
	if err := s.trim(ctx, pkg, user); err != nil {
		return nil, err
	}
	return s.o.Q.ListAppImages(ctx, db.ListAppImagesParams{Package: pkg, UserID: uid})
}

func (s *Service) trim(ctx context.Context, pkg string, user int) error {
	uid := int64(user)
	for range 64 {
		n, err := s.o.Q.CountAppImages(ctx)
		if err != nil || n <= s.o.MaxRows {
			return err
		}
		old, err := s.o.Q.OldestAppImageScan(ctx)
		if err != nil {
			return err
		}
		if old.Package == pkg && old.UserID == uid {
			return s.o.Q.TrimAppImages(ctx, db.TrimAppImagesParams{Package: pkg, UserID: uid, N: n - s.o.MaxRows})
		}
		if err := s.Forget(ctx, old.Package, int(old.UserID)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Forget(ctx context.Context, pkg string, user int) error {
	uid := int64(user)
	return errors.Join(
		s.o.Q.ForgetAppImages(ctx, db.ForgetAppImagesParams{Package: pkg, UserID: uid}),
		s.o.Q.ForgetAppImageScan(ctx, db.ForgetAppImageScanParams{Package: pkg, UserID: uid}),
	)
}

func (s *Service) Clear(ctx context.Context) error {
	return errors.Join(s.o.Q.ClearAppImages(ctx), s.o.Q.ClearAppImageScans(ctx))
}
