package appinstall

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	// FileTTL is shorter than the half hour the phone keeps a finished upload.
	FileTTL  = 25 * time.Minute
	maxFiles = 4
)

type InstalledVersion struct {
	VersionCode int64    `json:"versionCode"`
	VersionName string   `json:"versionName,omitempty"`
	Signers     []string `json:"signers"`
	Users       []int    `json:"users,omitempty" doc:"The Android profiles that have it, 0 for the main one"`
}

// AppFile is an uploaded file as the phone's package manager read it.
type AppFile struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Size        int64             `json:"size"`
	SHA256      string            `json:"sha256"`
	Expected    string            `json:"expected,omitempty" doc:"The app it was chosen for"`
	Verdict     Verdict           `json:"verdict" enum:"new,update,same,older,other-signer,other-app,incompatible,unreadable"`
	Installable bool              `json:"installable"`
	Package     string            `json:"package,omitempty"`
	Label       string            `json:"label,omitempty"`
	Format      string            `json:"format,omitempty" doc:"apk, or a bundle such as xapk"`
	VersionCode int64             `json:"versionCode,omitempty"`
	VersionName string            `json:"versionName,omitempty"`
	MinSDK      int               `json:"minSdk,omitempty"`
	TargetSDK   int               `json:"targetSdk,omitempty"`
	ABIs        []string          `json:"abis"`
	Permissions []string          `json:"permissions"`
	Signers     []string          `json:"signers" doc:"SHA-256 of the signing certificates"`
	Installed   *InstalledVersion `json:"installed,omitempty" doc:"The version on the phone now"`
	Problems    []string          `json:"problems" doc:"What the phone says would stop the install, as codes"`
	ExpiresAt   int64             `json:"expiresAt"`

	upload string
}

// Inspect brings a file to the phone, lets its package manager read it and compares it with the installed app.
// Nothing is installed. The answer's id is the only way to install these bytes.
func (s *Service) Inspect(ctx context.Context, name string, size int64, expected string, body io.Reader) (AppFile, error) {
	if size < 1 || size > deviceapi.MaxUploadSize || expected != "" && !deviceapi.ValidPackage(expected) {
		return AppFile{}, ErrInvalid
	}
	if !s.o.Phone.Running() {
		return AppFile{}, ErrPhoneOff
	}
	select {
	case s.inspect <- struct{}{}:
		defer func() { <-s.inspect }()
	default:
		return AppFile{}, ErrBusy
	}
	s.expire(ctx, maxFiles-1)
	id := ids.New("file_")
	f := AppFile{
		ID: id, Name: fileName(name), Expected: expected, Verdict: Unreadable, ABIs: []string{}, Permissions: []string{}, Signers: []string{}, Problems: []string{}, upload: deviceapi.OwnUpload(id),
	}
	h := sha256.New()
	res, err := s.o.Phone.Upload(ctx, deviceapi.UploadHeader{ID: f.upload, Name: f.Name, Size: size}, io.TeeReader(body, h))
	if err != nil {
		return AppFile{}, err
	}
	f.Size, f.SHA256 = res.Size, hex.EncodeToString(h.Sum(nil))
	if res.SHA256 != f.SHA256 {
		s.discard(ctx, f.upload)
		return AppFile{}, ErrChecksum
	}
	info, installed, err := s.read(ctx, f.upload)
	if code := deviceapi.Code(err); code != "" && code != "busy" && code != "not_ready" && code != "internal" {
		s.discard(ctx, f.upload)
		f.Problems = []string{code}
		return f, nil
	}
	if errors.Is(err, deviceapi.ErrProtocol) {
		s.discard(ctx, f.upload)
		return f, nil
	}
	if err != nil {
		s.discard(ctx, f.upload)
		return AppFile{}, err
	}
	f.Verdict = Compare(info, installed, expected, s.o.Arch)
	f.Installable = f.Verdict.Installs()
	f.Package, f.Label, f.Format, f.VersionCode, f.VersionName, f.MinSDK, f.TargetSDK = info.Package, info.Label, info.Format, info.VersionCode, info.VersionName, info.MinSDK, info.TargetSDK
	f.ABIs, f.Permissions, f.Signers = list(info.ABIs), list(info.Permissions), list(info.Signers)
	for _, p := range info.Problems {
		f.Problems = append(f.Problems, p.Code)
	}
	if installed != nil {
		f.Installed = &InstalledVersion{VersionCode: installed.VersionCode, VersionName: textcap.Line(installed.VersionName, 64), Signers: list(installed.Signers), Users: installed.Users}
	}
	if !f.Installable {
		s.discard(ctx, f.upload)
	}
	f.ExpiresAt = s.o.Now().Add(FileTTL).Unix()
	s.mu.Lock()
	s.files[id] = f
	s.mu.Unlock()
	return f, nil
}

func list(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func fileName(name string) string {
	name = textcap.Line(strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' {
			return '_'
		}
		return r
	}, name), 100)
	for len(name) > 200 {
		name = string([]rune(name)[:50])
	}
	return cmp.Or(name, "app.apk")
}

func (s *Service) read(ctx context.Context, upload string) (deviceapi.PackageInfo, *deviceapi.Package, error) {
	var info deviceapi.PackageInfo
	var installed *deviceapi.Package
	err := s.o.Phone.Do(ctx, func(c *deviceapi.Client) error {
		var err error
		if info, err = c.PackageInfo(ctx, upload); err != nil {
			return err
		}
		ps, err := c.AllPackages(ctx, false)
		if i := slices.IndexFunc(ps, func(p deviceapi.Package) bool { return p.Package == info.Package }); i >= 0 {
			installed = &ps[i]
		}
		return err
	})
	return info, installed, err
}

func (s *Service) discard(ctx context.Context, upload string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_ = s.o.Phone.Do(ctx, func(c *deviceapi.Client) error { return c.Discard(ctx, upload) })
}

func (s *Service) File(id string) (AppFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.files[id]
	if !ok || f.ExpiresAt <= s.o.Now().Unix() {
		return AppFile{}, ErrNotFound
	}
	return f, nil
}

func (s *Service) DropFile(ctx context.Context, id string) error {
	s.mu.Lock()
	f, ok := s.files[id]
	delete(s.files, id)
	s.mu.Unlock()
	if !ok {
		return ErrNotFound
	}
	s.discard(ctx, f.upload)
	return nil
}

// expire drops files whose time is over, and the oldest ones until at most keep are left.
func (s *Service) expire(ctx context.Context, keep int) {
	now := s.o.Now().Unix()
	s.mu.Lock()
	all := make([]AppFile, 0, len(s.files))
	for _, f := range s.files {
		all = append(all, f)
	}
	slices.SortFunc(all, func(a, b AppFile) int {
		return cmp.Or(cmp.Compare(a.ExpiresAt, b.ExpiresAt), strings.Compare(a.ID, b.ID))
	})
	var gone []AppFile
	for i, f := range all {
		if f.ExpiresAt <= now || len(all)-i > keep {
			gone = append(gone, f)
			delete(s.files, f.ID)
		}
	}
	s.mu.Unlock()
	for _, f := range gone {
		if f.Installable {
			s.discard(ctx, f.upload)
		}
	}
}
