package npmget

import (
	"context"
	"crypto/sha512"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	// DefaultRegistry is where packages come from unless the owner names a mirror.
	DefaultRegistry = "https://registry.npmjs.org"
	requestTimeout  = 60 * time.Second
)

// CheckRegistry says whether s may be the registry: an https address without user, query or fragment.
func CheckRegistry(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(s) > 256 {
		return errors.New("the registry must be an https address such as " + DefaultRegistry)
	}
	return nil
}

// RegistryHost is the host of a registry address CheckRegistry takes, in lower case, with its port unless that is 443.
func RegistryHost(s string) (string, error) {
	if err := CheckRegistry(s); err != nil {
		return "", err
	}
	u, _ := url.Parse(s)
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if p := u.Port(); p != "" && p != "443" {
		return net.JoinHostPort(host, p), nil
	}
	return host, nil
}

type registry struct {
	base   *url.URL
	client *http.Client
}

func newRegistry(raw string, client *http.Client) (registry, error) {
	if raw == "" {
		raw = DefaultRegistry
	}
	if err := CheckRegistry(raw); err != nil {
		return registry{}, fmt.Errorf("%w: %w", ErrRefused, err)
	}
	u, _ := url.Parse(strings.TrimSuffix(raw, "/"))
	if client == nil {
		client = publicClient()
	}
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return registry{base: u, client: &c}, nil
}

var errPrivate = errors.New("the registry resolves to a private, loopback, link-local or reserved address, which is never reached")

// publicClient reaches public addresses only, like agents' fetch: a registry the owner sets cannot point the server
// at its own network.
func publicClient() *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: func(network, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || network != "tcp4" && network != "tcp6" || fetch.PrivateAddr(ap.Addr()) {
			return errPrivate
		}
		return nil
	}}
	return &http.Client{Timeout: requestTimeout, Transport: &http.Transport{
		DialContext: d.DialContext, Proxy: nil, TLSHandshakeTimeout: 10 * time.Second,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, MaxResponseHeaderBytes: 64 << 10, ForceAttemptHTTP2: true,
	}}
}

func (g registry) open(ctx context.Context, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrRefused, clipText(u))
	}
	req.Header.Set("Accept", "application/json")
	resp, err := g.client.Do(req)
	switch {
	case errors.Is(err, errPrivate):
		return nil, fmt.Errorf("%w: %w", ErrRefused, errPrivate)
	case err != nil:
		return nil, fmt.Errorf("%w: the registry does not answer", scripthost.ErrUnavailable)
	}
	return resp, nil
}

func (g registry) get(ctx context.Context, u string, most int64) ([]byte, int, error) {
	resp, err := g.open(ctx, u)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, nil
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	if err != nil {
		return nil, 0, fmt.Errorf("%w: the registry's answer broke off", scripthost.ErrUnavailable)
	}
	if int64(len(b)) > most {
		return nil, 0, fmt.Errorf("%w: the registry answered more than %d MiB", ErrTooLarge, most>>20)
	}
	return b, resp.StatusCode, nil
}

func status(code int, what string) error {
	switch {
	case code == http.StatusNotFound:
		return fmt.Errorf("%w: %s is not in the registry", ErrNotFound, what)
	case code >= 500 || code == http.StatusTooManyRequests || code == http.StatusRequestTimeout:
		return fmt.Errorf("%w: the registry answered %d", scripthost.ErrUnavailable, code)
	}
	return fmt.Errorf("%w: the registry answered %d for %s", ErrRefused, code, what)
}

func (g registry) packument(ctx context.Context, name string) (*Packument, error) {
	resp, err := g.open(ctx, g.base.String()+"/"+strings.Replace(name, "/", "%2f", 1))
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, status(resp.StatusCode, name)
	}
	body := &watched{r: resp.Body}
	p, err := DecodePackument(body)
	if ctx.Err() != nil || body.failed {
		return nil, fmt.Errorf("%w: the registry is too slow", scripthost.ErrUnavailable)
	}
	if err != nil {
		return nil, err
	}
	if p.Name != name {
		return nil, fmt.Errorf("%w: the registry answered for %q when asked for %s", ErrRefused, clipText(p.Name), name)
	}
	return p, nil
}

// tarballURL is where a locked package is downloaded: the registry's own address for it, or the standard one under
// the current registry when the lock came from another.
func (g registry) tarballURL(e Entry) string {
	if u, err := url.Parse(e.Resolved); err == nil && u.Scheme == g.base.Scheme && u.Host == g.base.Host && u.User == nil && strings.HasPrefix(u.Path, g.base.Path+"/") {
		return e.Resolved
	}
	base := e.Name[strings.LastIndexByte(e.Name, '/')+1:]
	return g.base.String() + "/" + e.Name + "/-/" + base + "-" + e.Version + ".tgz"
}

func (g registry) tarball(ctx context.Context, e Entry) ([]byte, error) {
	b, code, err := g.get(ctx, g.tarballURL(e), MaxTarball)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, status(code, e.Name+"@"+e.Version)
	}
	if !integrityOK(e.Integrity, b) {
		return nil, fmt.Errorf("%w: %s@%s does not match its integrity", ErrIntegrity, e.Name, e.Version)
	}
	return b, nil
}

// sha512Of picks the SHA-512 hashes of a subresource integrity string; packages without one are refused.
func sha512Of(sri string) []string {
	var out []string
	for f := range strings.FieldsSeq(sri) {
		alg, v, ok := strings.Cut(f, "-")
		if !ok || alg != "sha512" {
			continue
		}
		v, _, _ = strings.Cut(v, "?")
		if b, err := base64.StdEncoding.DecodeString(v); err == nil && len(b) == sha512.Size {
			out = append(out, v)
		}
	}
	return out
}

func integrityOK(sri string, b []byte) bool {
	sum := sha512.Sum512(b)
	got := base64.StdEncoding.EncodeToString(sum[:])
	return slices.Contains(sha512Of(sri), got)
}

// watched tells a broken connection from a document that cannot be read.
type watched struct {
	r      io.Reader
	failed bool
}

func (w *watched) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		w.failed = true
	}
	return n, err
}
