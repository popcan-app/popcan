// Package storepics brings the pictures of app stores to the panel without telling the store who looks.
package storepics

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/dialguard"
)

const (
	Small = 192
	Large = 1440

	maxBytes     = 8 << 20
	maxPixels    = 16_000_000
	maxSide      = 8192
	maxRefs      = 20_000
	maxCache     = 128 << 20
	maxFiles     = 5000
	maxRedirects = 3
	fetchWait    = 20 * time.Second
	failFor      = time.Minute
	maxFailed    = 2000
	refLen       = 32
)

var (
	ErrNotFound    = errors.New("storepics: no such picture")
	ErrUnavailable = errors.New("storepics: the picture could not be fetched")
	ErrRefused     = errors.New("storepics: not a picture Popcan shows")
)

// errCrowded is a picture that never got its turn. The store was not asked, so it is asked at the next look.
var errCrowded = fmt.Errorf("%w: too many at once", ErrUnavailable)

type Picture struct {
	Data []byte
	Type string
}

type file struct {
	name string
	size int64
	used time.Time
}

type Service struct {
	dir    string
	now    func() time.Time
	client *http.Client
	// still follows no redirect.
	still *http.Client
	key   []byte
	allow func(netip.Addr) bool
	group singleflight.Group
	slots chan struct{}

	mu     sync.Mutex
	refs   map[string]string
	order  []string
	files  map[string]*file
	total  int64
	failed map[string]time.Time
}

func New(dir string, now func() time.Time) (*Service, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Service{
		dir: dir, now: now, key: make([]byte, 32), slots: make(chan struct{}, 3), refs: map[string]string{}, files: map[string]*file{}, failed: map[string]time.Time{},
		allow: dialguard.Public.Allows,
	}
	if _, err := rand.Read(s.key); err != nil {
		return nil, err
	}
	d := &net.Dialer{Timeout: 10 * time.Second, Control: dialguard.Control(func(a netip.Addr) bool { return s.allow(a) }, ErrRefused)}
	s.client = &http.Client{
		Timeout: fetchWait,
		Transport: &http.Transport{
			DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, MaxResponseHeaderBytes: 64 << 10, ForceAttemptHTTP2: true,
			IdleConnTimeout: 30 * time.Second, MaxIdleConns: 4, MaxConnsPerHost: 4,
		},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects || !https(r.URL) {
				return ErrRefused
			}
			r.Header.Del("Referer")
			return nil
		},
	}
	still := *s.client
	still.CheckRedirect = func(*http.Request, []*http.Request) error { return ErrRefused }
	s.still = &still
	left, _ := os.ReadDir(dir)
	for _, e := range left {
		in, err := e.Info()
		if err != nil || !in.Mode().IsRegular() || strings.HasSuffix(e.Name(), ".tmp") {
			_ = os.Remove(filepath.Join(dir, e.Name()))
			continue
		}
		s.files[e.Name()] = &file{name: e.Name(), size: in.Size(), used: in.ModTime()}
		s.total += in.Size()
	}
	s.mu.Lock()
	s.trim()
	s.mu.Unlock()
	return s, nil
}

func https(u *url.URL) bool {
	return u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Opaque == ""
}

// Ref gives out a reference for an address a catalogue named. Only such an address is ever fetched.
func (s *Service) Ref(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || !https(u) {
		return ""
	}
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(raw))
	ref := hex.EncodeToString(m.Sum(nil))[:refLen]
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.refs[ref]; ok {
		return ref
	}
	if len(s.order) >= maxRefs {
		for _, old := range s.order[:maxRefs/4] {
			delete(s.refs, old)
		}
		s.order = slices.Clone(s.order[maxRefs/4:])
	}
	s.refs[ref] = raw
	s.order = append(s.order, ref)
	return ref
}

// Get answers the picture, at most side pixels on its long side, re-encoded by Popcan.
func (s *Service) Get(ctx context.Context, ref string, side int) (Picture, error) {
	if side != Small && side != Large {
		return Picture{}, ErrNotFound
	}
	s.mu.Lock()
	raw, ok := s.refs[ref]
	s.mu.Unlock()
	if !ok {
		return Picture{}, ErrNotFound
	}
	sum := sha256.Sum256([]byte(raw))
	name := hex.EncodeToString(sum[:20])
	if side == Small {
		name += "-s"
	}
	return s.once(ctx, name, func(ctx context.Context) (Picture, error) {
		data, err := s.fetch(ctx, s.client, raw)
		if err != nil {
			return Picture{}, err
		}
		return Render(data, side)
	})
}

// Pinned answers the picture at an address of this product's own choice, at most Large on its long side. Nothing but the
// file with this SHA-256 is taken, and no redirect is followed.
func (s *Service) Pinned(ctx context.Context, address, sum string) (Picture, error) {
	at, err := url.Parse(address)
	if is, bad := hex.DecodeString(sum); err != nil || bad != nil || len(is) != sha256.Size || !https(at) {
		return Picture{}, ErrNotFound
	}
	return s.once(ctx, sum, func(ctx context.Context) (Picture, error) {
		data, err := s.fetch(ctx, s.still, address)
		if err != nil {
			return Picture{}, err
		}
		if is := sha256.Sum256(data); hex.EncodeToString(is[:]) != sum {
			return Picture{}, ErrRefused
		}
		return Render(data, Large)
	})
}

// once answers what is kept under a name, or gets it, one for all who ask at the same time.
func (s *Service) once(ctx context.Context, name string, get func(context.Context) (Picture, error)) (Picture, error) {
	if p, ok := s.cached(name); ok {
		return p, nil
	}
	s.mu.Lock()
	if until, ok := s.failed[name]; ok && s.now().Before(until) {
		s.mu.Unlock()
		return Picture{}, ErrUnavailable
	}
	s.mu.Unlock()
	ch := s.group.DoChan(name, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchWait+5*time.Second)
		defer cancel()
		p, err := get(ctx)
		if err != nil {
			if !errors.Is(err, errCrowded) {
				s.fail(name)
			}
			return Picture{}, err
		}
		s.keep(name, p.Data)
		return p, nil
	})
	select {
	case <-ctx.Done():
		return Picture{}, ctx.Err()
	case r := <-ch:
		p, _ := r.Val.(Picture)
		return p, r.Err
	}
}

func (s *Service) fail(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.failed) >= maxFailed {
		clear(s.failed)
	}
	s.failed[name] = s.now().Add(failFor)
}

func kind(data []byte) string {
	if bytes.HasPrefix(data, []byte("\x89PNG")) {
		return "image/png"
	}
	return "image/jpeg"
}

func (s *Service) cached(name string) (Picture, bool) {
	s.mu.Lock()
	f, ok := s.files[name]
	if ok {
		f.used = s.now()
	}
	s.mu.Unlock()
	if !ok {
		return Picture{}, false
	}
	p := filepath.Join(s.dir, name)
	data, err := os.ReadFile(p)
	if err != nil || len(data) == 0 {
		s.mu.Lock()
		s.drop(name)
		s.mu.Unlock()
		return Picture{}, false
	}
	_ = os.Chtimes(p, s.now(), s.now())
	return Picture{Data: data, Type: kind(data)}, true
}

func (s *Service) fetch(ctx context.Context, client *http.Client, raw string) ([]byte, error) {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return nil, errCrowded
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, ErrRefused
	}
	req.Header.Set("Accept", "image/png,image/jpeg,image/webp")
	req.Header.Set("User-Agent", "Popcan")
	res, err := client.Do(req)
	if errors.Is(err, ErrRefused) {
		return nil, ErrRefused
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, ErrUnavailable
	}
	if res.ContentLength > maxBytes {
		return nil, ErrRefused
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, ErrUnavailable
	}
	return data, nil
}

// Render decodes a picture of unknown origin within the caps and encodes it again, so that nothing but pixels is left.
func Render(data []byte, side int) (Picture, error) {
	if len(data) > maxBytes {
		return Picture{}, ErrRefused
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "png" && format != "jpeg" && format != "webp" || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxSide || cfg.Height > maxSide || cfg.Width*cfg.Height > maxPixels {
		return Picture{}, ErrRefused
	}
	img, _, err := images.Decode(data)
	if err != nil {
		return Picture{}, ErrRefused
	}
	if b := img.Bounds(); max(b.Dx(), b.Dy()) > side {
		if img, err = images.Thumb(img, side); err != nil {
			return Picture{}, ErrRefused
		}
	}
	out := "png"
	if o, ok := img.(interface{ Opaque() bool }); ok && o.Opaque() {
		out = "jpeg"
	}
	enc, err := images.Encode(img, out, 85)
	if err != nil {
		return Picture{}, ErrRefused
	}
	return Picture{Data: enc, Type: "image/" + out}, nil
}

func (s *Service) keep(name string, data []byte) {
	p := filepath.Join(s.dir, name)
	if os.WriteFile(p+".tmp", data, 0o600) != nil || os.Rename(p+".tmp", p) != nil {
		_ = os.Remove(p + ".tmp")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.files[name]; ok {
		s.total -= old.size
	}
	s.files[name] = &file{name: name, size: int64(len(data)), used: s.now()}
	s.total += int64(len(data))
	delete(s.failed, name)
	s.trim()
}

func (s *Service) drop(name string) {
	if f, ok := s.files[name]; ok {
		s.total -= f.size
		delete(s.files, name)
		_ = os.Remove(filepath.Join(s.dir, name))
	}
}

func (s *Service) trim() {
	if s.total <= maxCache && len(s.files) <= maxFiles {
		return
	}
	all := make([]*file, 0, len(s.files))
	for _, f := range s.files {
		all = append(all, f)
	}
	slices.SortFunc(all, func(a, b *file) int { return cmp.Or(a.used.Compare(b.used), strings.Compare(a.name, b.name)) })
	for _, f := range all {
		if s.total <= maxCache*9/10 && len(s.files) <= maxFiles*9/10 {
			return
		}
		s.drop(f.name)
	}
}
