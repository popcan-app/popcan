package serverapps

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	registryTime  = 30 * time.Second
	registryTries = 5
	// registryAgain is how often one is asked that has some trouble.
	registryAgain = 3
	maxToken      = 64 << 10
	// maxManifest is what registries themselves take at most.
	maxManifest = 4 << 20
	manifests   = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, " +
		"application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"
)

var (
	errRegistryAddress = errors.New("serverapps: a registry is on the internet")

	digestForm = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	challenge  = regexp.MustCompile(`([a-z_]+)="([^"]*)"`)
)

// Registry asks the registry of an image what its tag means now. It signs in as nobody.
type Registry struct {
	client *http.Client
	mu     sync.Mutex
	// volumes are those of images by digest, which never change.
	volumes map[string][]string
}

var (
	_ Digests = (*Registry)(nil)
	_ Tags    = (*Registry)(nil)
	_ Notes   = (*Registry)(nil)
	_ Volumes = (*Registry)(nil)
)

// NewRegistry reaches the internet alone: agents name the images.
func NewRegistry() *Registry {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: dialguard.Public.Control(errRegistryAddress)}
	return NewRegistryOver(&http.Transport{
		DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: time.Minute,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, MaxResponseHeaderBytes: 64 << 10, ForceAttemptHTTP2: true,
	})
}

func NewRegistryOver(rt http.RoundTripper) *Registry {
	return &Registry{volumes: map[string][]string{}, client: &http.Client{Timeout: registryTime, Transport: rt, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 5 {
			return errRegistryAddress
		}
		return nil
	}}}
}

func (g *Registry) Digest(ctx context.Context, i spec.Image) (string, error) {
	if i.Digest != "" {
		return i.Digest, nil
	}
	ask, err := g.of(i.Source)
	if err != nil {
		return "", err
	}
	at := "/manifests/" + i.Tag
	res, err := ask(ctx, http.MethodHead, at, 0)
	whole := err == nil && (res.code == http.StatusMethodNotAllowed || res.code == http.StatusOK && res.head.Get("Docker-Content-Digest") == "")
	if whole {
		res, err = ask(ctx, http.MethodGet, at, maxManifest+1)
	}
	if err != nil {
		return "", err
	}
	if err := res.refused(); err != nil {
		return "", err
	}
	if whole {
		if len(res.body) == 0 || len(res.body) > maxManifest {
			return "", run.ErrRegistry
		}
		sum := sha256.Sum256(res.body)
		return "sha256:" + hex.EncodeToString(sum[:]), nil
	}
	digest := res.head.Get("Docker-Content-Digest")
	if !digestForm.MatchString(digest) {
		return "", run.ErrRegistry
	}
	return digest, nil
}

type registryAnswer struct {
	code int
	head http.Header
	body []byte
}

func (r registryAnswer) refused() error {
	switch r.code {
	case http.StatusOK:
		return nil
	case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden:
		return ErrNotFound
	}
	return troubled(r.code)
}

func troubled(code int) error {
	if code == http.StatusTooManyRequests {
		return run.ErrRegistryLimit
	}
	return fmt.Errorf("%w: it answered %d", run.ErrRegistry, code)
}

type registryAsk func(ctx context.Context, method, at string, most int64) (registryAnswer, error)

// of asks about one image. What it is told to ask stands below the name of the image.
func (g *Registry) of(source string) (registryAsk, error) {
	host, path, ok := strings.Cut(source, "/")
	if !ok {
		return nil, ErrNotFound
	}
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	token := ""
	return func(ctx context.Context, method, at string, most int64) (registryAnswer, error) {
		at, query, _ := strings.Cut(at, "?")
		whole := (&url.URL{Scheme: "https", Host: host, Path: "/v2/" + path + at, RawQuery: query}).String()
		for tries := 1; ; tries++ {
			res, err := g.ask(ctx, method, whole, token, manifests, most)
			if err == nil && res.code == http.StatusUnauthorized && token == "" {
				if token, err = g.token(ctx, res.head.Get("WWW-Authenticate"), path); err == nil {
					res, err = g.ask(ctx, method, whole, token, manifests, most)
				}
			}
			most := registryAgain
			switch {
			case errors.Is(err, run.ErrRegistryLimit), err == nil && res.code == http.StatusTooManyRequests:
				// ghcr.io says so at any time and means a moment.
				most = registryTries
			case errors.Is(err, run.ErrRegistry) && !errors.Is(err, errRegistryAddress), err == nil && res.code >= http.StatusInternalServerError:
			default:
				return res, err
			}
			if tries >= most {
				return res, err
			}
			if err := pause(ctx, time.Second); err != nil {
				return registryAnswer{}, err
			}
		}
	}, nil
}

func (g *Registry) ask(ctx context.Context, method, at, token, accept string, most int64) (registryAnswer, error) {
	req, err := http.NewRequestWithContext(ctx, method, at, nil)
	if err != nil {
		return registryAnswer{}, ErrNotFound
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := g.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return registryAnswer{}, ctx.Err()
		}
		if at := (*url.Error)(nil); errors.As(err, &at) {
			err = at.Err
		}
		return registryAnswer{}, fmt.Errorf("%w: %w", run.ErrRegistry, err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, most))
	if err != nil {
		return registryAnswer{}, run.ErrRegistry
	}
	return registryAnswer{res.StatusCode, res.Header, b}, nil
}

func (g *Registry) token(ctx context.Context, said, path string) (string, error) {
	kind, rest, _ := strings.Cut(said, " ")
	if !strings.EqualFold(kind, "Bearer") {
		return "", ErrNotFound
	}
	p := map[string]string{}
	for _, m := range challenge.FindAllStringSubmatch(rest, 10) {
		p[m[1]] = m[2]
	}
	at, err := url.Parse(p["realm"])
	if err != nil || at.Scheme != "https" || at.Host == "" || at.User != nil {
		return "", fmt.Errorf("%w: %w", run.ErrRegistry, errRegistryAddress)
	}
	q := at.Query()
	q.Set("scope", "repository:"+path+":pull")
	if p["service"] != "" {
		q.Set("service", p["service"])
	}
	at.RawQuery = q.Encode()
	res, err := g.ask(ctx, http.MethodGet, at.String(), "", "", maxToken)
	if err != nil {
		return "", err
	}
	switch res.code {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return "", ErrNotFound
	default:
		return "", troubled(res.code)
	}
	var got struct {
		Token  string `json:"token"`
		Access string `json:"access_token"` //nolint:gosec // a name in the answer of a registry
	}
	if json.Unmarshal(res.body, &got) != nil {
		return "", run.ErrRegistry
	}
	if got.Token == "" {
		got.Token = got.Access
	}
	if got.Token == "" {
		return "", run.ErrRegistry
	}
	return got.Token, nil
}
