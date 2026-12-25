package skills

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/declare"
)

// ErrNoKeyValue: the owner has not filled the slot a request takes its key from, or keeps it from skills.
var ErrNoKeyValue = errors.New("skills: the key is not in Stash")

// OpenedKey is the value of a slot for one request. Hide takes every secret out of a text.
type OpenedKey struct {
	Value string
	Hide  func(string) string
}

// Keys opens the value of an approved slot. The script never gets it.
type Keys func(ctx context.Context, slug string, slot declare.DeclaredSlot, profile int) (OpenedKey, error)

type keyAsk struct {
	Slot   string  `json:"slot"`
	Header string  `json:"header"`
	Prefix *string `json:"prefix"`
}

type putKey func(ctx context.Context, k keyAsk, req *fetch.Request) (OpenedKey, error)

var (
	keyHeader = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)
	keyPrefix = regexp.MustCompile(`^[ -~]{0,32}$`)
)

func readKey(raw json.RawMessage) (keyAsk, error) {
	var k keyAsk
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&k) != nil || k.Slot == "" {
		return k, askErr(`key is { slot: "<a slot of stash.ts>", header?, prefix? }; it names a key and never holds one`)
	}
	if k.Header == "" {
		k.Header = "Authorization"
		if k.Prefix == nil {
			k.Prefix = new("Bearer ")
		}
	}
	if k.Prefix == nil {
		k.Prefix = new("")
	}
	if !keyHeader.MatchString(k.Header) || !fetch.HeaderAllowed(k.Header) || !keyPrefix.MatchString(*k.Prefix) {
		return k, askErr("key.header is a header such as X-Api-Key, and key.prefix up to 32 plain characters before the key")
	}
	return k, nil
}

func (s *Service) keysOf(slug string, profile int, draft bool) putKey {
	var mu sync.Mutex
	opened := map[string]OpenedKey{}
	return func(ctx context.Context, k keyAsk, req *fetch.Request) (OpenedKey, error) {
		if draft {
			return OpenedKey{}, askErr("a draft gets no key from Stash, nor does a version nobody approved; test it on recorded answers in fixtures/http.json, the approved version gets the key")
		}
		sl, err := s.slotFor(ctx, slug, k.Slot)
		if err != nil {
			return OpenedKey{}, err
		}
		if sl.Kind != declare.KindSecret {
			return OpenedKey{}, askErr("the slot %s holds no key; declare one with stash.defineSecret", sl.Key)
		}
		u, err := url.Parse(req.URL)
		if err != nil || u.Scheme != "https" || !slices.ContainsFunc(sl.Sites, func(site string) bool { return strings.EqualFold(site, u.Hostname()) }) {
			return OpenedKey{}, askErr("the key %s goes only to https addresses of the sites its slot names: %s", sl.Key, strings.Join(sl.Sites, ", "))
		}
		if s.deps.Keys == nil {
			return OpenedKey{}, askErr("keys from Stash are not available here")
		}
		if !sl.PerProfile {
			profile = 0
		}
		// The owner's answer covers the run, so a run opens a key once.
		mu.Lock()
		defer mu.Unlock()
		if got, ok := opened[sl.Key]; ok {
			return got, nil
		}
		got, err := s.deps.Keys(ctx, slug, sl, profile)
		if errors.Is(err, ErrNoKeyValue) {
			return OpenedKey{}, withCause(askErr("the owner has not filled %q in Stash, or keeps it from skills", sl.Title), ErrNoKeyValue)
		}
		if err == nil {
			opened[sl.Key] = got
		}
		return got, err
	}
}

func testKeys(context.Context, keyAsk, *fetch.Request) (OpenedKey, error) { return OpenedKey{}, nil }

// withKey puts the key into req, asks, and takes the key out of what comes back.
func withKey(ctx context.Context, c httpDoer, put putKey, raw json.RawMessage, req fetch.Request) (fetch.Response, error) {
	k, err := readKey(raw)
	if err != nil {
		return fetch.Response{}, err
	}
	if put == nil {
		return fetch.Response{}, askErr("keys from Stash are not available here")
	}
	for h := range req.Headers {
		if strings.EqualFold(h, k.Header) {
			return fetch.Response{}, askErr("%s is set by key; leave it out of headers", k.Header)
		}
	}
	got, err := put(ctx, k, &req)
	if err != nil {
		return fetch.Response{}, err
	}
	if got.Value != "" {
		req.Secret = &fetch.SecretHeader{Name: k.Header, Value: *k.Prefix + got.Value}
	}
	res, err := c.Do(ctx, req)
	if err != nil || got.Value == "" {
		return res, toolErr(err)
	}
	return hidden(res, got)
}

func hidden(res fetch.Response, k OpenedKey) (fetch.Response, error) {
	hide := func(v string) string {
		v = strings.ReplaceAll(v, k.Value, "[hidden]")
		if k.Hide != nil {
			v = k.Hide(v)
		}
		return v
	}
	if res.Encoding == "base64" {
		if b, err := base64.StdEncoding.DecodeString(res.Body); err != nil || bytes.Contains(b, []byte(k.Value)) {
			return fetch.Response{}, askErr("the answer holds the key itself, so it is not shown")
		}
	} else {
		res.Body = hide(res.Body)
	}
	for h, v := range res.Headers {
		res.Headers[h] = hide(v)
	}
	res.URL = hide(res.URL)
	return res, nil
}
