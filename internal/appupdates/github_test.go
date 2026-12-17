package appupdates

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGitHubReleasesIndexAndFetch(t *testing.T) {
	gms := []byte("PK\x03\x04gms")
	vending := []byte("PK\x03\x04vending")
	gh := sha256.Sum256(gms)
	vh := sha256.Sum256(vending)
	metaJSON, _ := json.Marshal(map[string]any{
		"version": "0.3.18.252432",
		"arch":    "arm64",
		"packages": []map[string]any{
			{"package": "com.google.android.gms", "file": "gms-0.3.18.252432-arm64.apk", "versionCode": 252432036, "versionName": "0.3.18.252432", "size": len(gms), "sha256": hex.EncodeToString(gh[:])},
			{"package": "com.android.vending", "file": "vending-0.3.18.252432-arm64.apk", "versionCode": 84022636, "versionName": "0.3.18.40226", "size": len(vending), "sha256": hex.EncodeToString(vh[:])},
		},
	})
	mh := sha256.Sum256(metaJSON)
	sums := hex.EncodeToString(gh[:]) + "  gms-0.3.18.252432-arm64.apk\n" +
		hex.EncodeToString(vh[:]) + "  vending-0.3.18.252432-arm64.apk\n" +
		hex.EncodeToString(mh[:]) + "  metadata-arm64.json\n"

	var srvURL string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/popcan-app/services/releases":
			_ = json.NewEncoder(w).Encode([]githubRelease{{
				TagName: "0.3.18.252432",
				Assets: []githubAsset{
					{Name: "SHA256SUMS-arm64.txt", Size: int64(len(sums)), BrowserDownloadURL: srvURL + "/dl/SHA256SUMS-arm64.txt"},
					{Name: "metadata-arm64.json", Size: int64(len(metaJSON)), BrowserDownloadURL: srvURL + "/dl/metadata-arm64.json"},
					{Name: "gms-0.3.18.252432-arm64.apk", Size: int64(len(gms)), BrowserDownloadURL: srvURL + "/dl/gms.apk"},
					{Name: "vending-0.3.18.252432-arm64.apk", Size: int64(len(vending)), BrowserDownloadURL: srvURL + "/dl/vending.apk"},
				},
			}})
		case "/dl/SHA256SUMS-arm64.txt":
			_, _ = w.Write([]byte(sums))
		case "/dl/metadata-arm64.json":
			_, _ = w.Write(metaJSON)
		case "/dl/gms.apk":
			_, _ = w.Write(gms)
		case "/dl/vending.apk":
			_, _ = w.Write(vending)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	s := newService(t, srv)
	s.Arch = "arm64"
	idx, err := s.fetchIndex(t.Context(), srv.URL+"/github/popcan-app/services", map[string]bool{"com.google.android.gms": true, "com.android.vending": true})
	if err != nil {
		t.Fatal(err)
	}
	if len(idx["com.google.android.gms"]) != 1 || idx["com.google.android.gms"][0].VersionCode != 252432036 {
		t.Fatalf("gms = %+v", idx["com.google.android.gms"])
	}
	if len(idx["com.android.vending"]) != 1 || idx["com.android.vending"][0].VersionCode != 84022636 {
		t.Fatalf("vending = %+v", idx["com.android.vending"])
	}
	rc, err := s.Fetch(t.Context(), srv.URL+"/github/popcan-app/services", idx["com.google.android.gms"][0])
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != string(gms) {
		t.Fatalf("got %q", got)
	}

	s.mu.Lock()
	s.updates["com.android.vending"] = Update{Package: "com.android.vending", Source: "gh", Version: idx["com.android.vending"][0]}
	s.bases["gh"] = srv.URL + "/github/popcan-app/services"
	s.mu.Unlock()
	_, rc, err = s.Open(t.Context(), "com.android.vending")
	if err != nil {
		t.Fatal("an update found in GitHub releases cannot be opened", err)
	}
	defer func() { _ = rc.Close() }()
	if got, _ = io.ReadAll(rc); string(got) != string(vending) {
		t.Fatalf("got %q", got)
	}
}

func FuzzDecodeGitHubReleases(f *testing.F) {
	f.Add([]byte(`[{"tag_name":"0.3.18.252432","assets":[{"name":"gms.apk","size":10,"browser_download_url":"https://github.com/popcan-app/services/releases/download/0.3.18.252432/gms.apk"}]}]`))
	f.Add([]byte(`invalid`))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = DecodeGitHubReleases(strings.NewReader(string(b)))
	})
}

func FuzzDecodeSHA256Sums(f *testing.F) {
	f.Add([]byte("4871ef537b081d9d6eae6aec353d7eac91df3a75c8485b3a3b6ffa49ce06c334  gms-0.3.18.252432-arm64.apk\n"))
	f.Add([]byte("../bad\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = DecodeSHA256Sums(strings.NewReader(string(b)))
	})
}
