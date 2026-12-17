package appupdates

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/textcap"
)

const maxGitHubReleasesBytes = 2 << 20

type githubAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type githubRelease struct {
	TagName    string        `json:"tag_name"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	Assets     []githubAsset `json:"assets"`
}

type githubMetadata struct {
	Version  string `json:"version"`
	Arch     string `json:"arch"`
	Packages []struct {
		Package     string `json:"package"`
		File        string `json:"file"`
		VersionCode int64  `json:"versionCode"`
		VersionName string `json:"versionName"`
		Size        int64  `json:"size"`
		SHA256      string `json:"sha256"`
	} `json:"packages"`
}

func (s *Service) githubArch() string {
	switch s.Arch {
	case "x86_64", "amd64":
		return "x86_64"
	case "arm64", "arm64-v8a":
		return "arm64"
	}
	if runtime.GOARCH == "arm64" {
		return "arm64"
	}
	return "x86_64"
}

func parseGitHubRepo(base string) (apiURL, host string, ok bool) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", "", false
	}
	var repoPath string
	switch {
	case u.Host == "github.com":
		repoPath = strings.Trim(u.Path, "/")
	case strings.HasPrefix(u.Path, "/github/"):
		repoPath = strings.Trim(strings.TrimPrefix(u.Path, "/github/"), "/")
	default:
		return "", "", false
	}
	parts := strings.Split(repoPath, "/")
	if len(parts) != 2 || !safeRepoSeg(parts[0]) || !safeRepoSeg(parts[1]) {
		return "", "", false
	}
	apiHost := u.Host
	if apiHost == "github.com" {
		apiHost = "api.github.com"
	}
	return "https://" + apiHost + "/repos/" + parts[0] + "/" + parts[1] + "/releases?per_page=10", u.Host, true
}

func safeRepoSeg(s string) bool {
	if s == "" || len(s) > 100 || s == "." || s == ".." {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func validDownloadURL(raw, expectedHost string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || len(raw) > 2048 {
		return false
	}
	if u.Host == expectedHost {
		return true
	}
	return expectedHost == "github.com" && (u.Host == "github.com" || strings.HasSuffix(u.Host, ".github.com") || strings.HasSuffix(u.Host, ".githubusercontent.com"))
}

func DecodeGitHubReleases(r io.Reader) ([]githubRelease, error) {
	dec := json.NewDecoder(io.LimitReader(r, maxGitHubReleasesBytes))
	var raw []githubRelease
	if err := dec.Decode(&raw); err != nil {
		return nil, ErrIndex
	}
	if len(raw) > 20 {
		raw = raw[:20]
	}
	out := make([]githubRelease, 0, len(raw))
	for _, rel := range raw {
		if rel.Draft || rel.Prerelease || rel.TagName == "" || len(rel.TagName) > 64 {
			continue
		}
		if len(rel.Assets) > 64 {
			rel.Assets = rel.Assets[:64]
		}
		out = append(out, rel)
	}
	return out, nil
}

func DecodeSHA256Sums(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(io.LimitReader(r, MaxEntryBytes))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 || !validHash(fields[0]) {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name != "" && len(name) <= 255 && !strings.Contains(name, "/") && !strings.Contains(name, "\\") {
			out[name] = strings.ToLower(fields[0])
		}
	}
	if err := sc.Err(); err != nil {
		return nil, ErrIndex
	}
	if len(out) == 0 {
		return nil, ErrIndex
	}
	return out, nil
}

func DecodeGitHubMetadata(r io.Reader) (githubMetadata, error) {
	var m githubMetadata
	if err := json.NewDecoder(io.LimitReader(r, MaxEntryBytes)).Decode(&m); err != nil {
		return githubMetadata{}, ErrIndex
	}
	return m, nil
}

func (s *Service) fetchGitHubIndex(ctx context.Context, apiURL, expectedHost string, wanted map[string]bool) (map[string][]Version, error) {
	body, _, err := s.getURL(ctx, apiURL, maxGitHubReleasesBytes)
	if err != nil {
		return nil, err
	}
	rels, err := DecodeGitHubReleases(body)
	_ = body.Close()
	if err != nil {
		return nil, err
	}
	arch := s.githubArch()
	out := map[string][]Version{}
	sumsName := "SHA256SUMS-" + arch + ".txt"
	metaName := "metadata-" + arch + ".json"

	for _, rel := range rels {
		ver := strings.TrimPrefix(rel.TagName, "v")
		assets := map[string]githubAsset{}
		for _, a := range rel.Assets {
			if a.Size > 0 && validDownloadURL(a.BrowserDownloadURL, expectedHost) {
				assets[a.Name] = a
			}
		}
		sumsAsset, ok := assets[sumsName]
		if !ok || sumsAsset.Size > MaxEntryBytes {
			continue
		}
		sb, _, err := s.getURL(ctx, sumsAsset.BrowserDownloadURL, sumsAsset.Size)
		if err != nil {
			continue
		}
		sums, err := DecodeSHA256Sums(sb)
		_ = sb.Close()
		if err != nil {
			continue
		}

		metaByPkg := map[string]struct {
			code int64
			name string
		}{}
		if ma, ok := assets[metaName]; ok && ma.Size <= MaxEntryBytes && sums[metaName] != "" {
			mb, _, err := s.getURL(ctx, ma.BrowserDownloadURL, ma.Size)
			if err == nil {
				rawMeta, rerr := io.ReadAll(io.LimitReader(mb, MaxEntryBytes))
				_ = mb.Close()
				if rerr == nil && sha256Hex(rawMeta) == sums[metaName] {
					if m, merr := DecodeGitHubMetadata(strings.NewReader(string(rawMeta))); merr == nil {
						for _, p := range m.Packages {
							if p.VersionCode > 0 && deviceapi.ValidPackage(p.Package) {
								metaByPkg[p.Package] = struct {
									code int64
									name string
								}{p.VersionCode, p.VersionName}
							}
						}
					}
				}
			}
		}

		specs := []struct {
			pkg  string
			file string
		}{
			{"com.google.android.gms", "gms-" + ver + "-" + arch + ".apk"},
			{"com.android.vending", "vending-" + ver + "-" + arch + ".apk"},
		}
		for _, sp := range specs {
			if len(wanted) > 0 && !wanted[sp.pkg] {
				continue
			}
			a, ok := assets[sp.file]
			sum := sums[sp.file]
			if !ok || sum == "" || a.Size <= 0 || a.Size > MaxAPKBytes {
				continue
			}
			vc := fallbackVersionCode(ver)
			vn := textcap.Line(ver, 64)
			if m, ok := metaByPkg[sp.pkg]; ok {
				vc = m.code
				if m.name != "" {
					vn = textcap.Line(m.name, 64)
				}
			}
			if vc <= 0 {
				continue
			}
			out[sp.pkg] = append(out[sp.pkg], Version{
				Package:     sp.pkg,
				VersionCode: vc,
				VersionName: vn,
				File:        a.BrowserDownloadURL,
				SHA256:      sum,
				Size:        a.Size,
				Signers:     []string{},
				Permissions: []string{},
			})
		}
	}

	for pkg, vs := range out {
		slices.SortStableFunc(vs, func(a, b Version) int {
			if a.VersionCode != b.VersionCode {
				return int(b.VersionCode - a.VersionCode)
			}
			return strings.Compare(a.SHA256, b.SHA256)
		})
		out[pkg] = vs
	}
	if len(out) == 0 {
		return nil, ErrIndex
	}
	return out, nil
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func fallbackVersionCode(ver string) int64 {
	parts := strings.Split(ver, ".")
	if len(parts) < 3 {
		return 0
	}
	var sum int64
	for _, p := range parts {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil || n < 0 {
			return 0
		}
		sum = sum*1000 + n
	}
	return sum
}

// IsGitHub says whether a source lists releases and has no store pages.
func IsGitHub(base string) bool {
	_, _, ok := parseGitHubRepo(base)
	return ok
}
