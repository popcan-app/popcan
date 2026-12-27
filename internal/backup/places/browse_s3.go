package places

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const maxListing = 1 << 20

type s3Listing struct {
	Prefixes []struct {
		Prefix string `xml:"Prefix"`
	} `xml:"CommonPrefixes"`
	More bool   `xml:"IsTruncated"`
	Next string `xml:"NextContinuationToken"`
}

func (b *Book) listS3(p Place) listing {
	client := b.clientS3()
	return func(ctx context.Context, folder string) ([]string, error) {
		prefix := ""
		if folder != "" {
			prefix = folder + "/"
		}
		var out []string
		next := ""
		for range 10 {
			page, err := p.askS3(ctx, client, prefix, next)
			if err != nil {
				return nil, err
			}
			for _, x := range page.Prefixes {
				if rest, ok := strings.CutPrefix(x.Prefix, prefix); ok {
					out = append(out, path.Clean(rest))
				}
			}
			if next = page.Next; !page.More || next == "" {
				break
			}
		}
		return out, nil
	}
}

func (b *Book) clientS3() *http.Client {
	return &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			h, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			n, err := strconv.Atoi(port)
			if err != nil {
				return nil, err
			}
			return b.dial(ctx, h, n)
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (p Place) askS3(ctx context.Context, c *http.Client, prefix, next string) (s3Listing, error) {
	u, err := url.Parse(p.Address)
	if err != nil {
		return s3Listing{}, engine.ErrInvalid
	}
	q := url.Values{"list-type": {"2"}, "delimiter": {"/"}, "prefix": {prefix}}
	if next != "" {
		q.Set("continuation-token", next)
	}
	u.Path = "/" + p.Bucket
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return s3Listing{}, engine.ErrInvalid
	}
	p.sign(r, nil, time.Now().UTC())
	res, err := c.Do(r)
	if err != nil {
		return s3Listing{}, engine.ErrPlaceGone
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return s3Listing{}, nil
	case res.StatusCode >= 500:
		return s3Listing{}, engine.ErrPlaceGone
	case res.StatusCode != http.StatusOK:
		return s3Listing{}, engine.ErrRefused
	}
	var out s3Listing
	if err := xml.NewDecoder(io.LimitReader(res.Body, maxListing)).Decode(&out); err != nil {
		return s3Listing{}, ErrProtocol
	}
	return out, nil
}

// sign is Amazon's signature of version 4.
func (p Place) sign(r *http.Request, raw []byte, now time.Time) {
	hash := sha256.Sum256(raw)
	content := hex.EncodeToString(hash[:])
	stamp, day := now.Format("20060102T150405Z"), now.Format("20060102")
	r.Header.Set("X-Amz-Date", stamp)
	r.Header.Set("X-Amz-Content-Sha256", content)
	signed := "host;x-amz-content-sha256;x-amz-date"
	asked := strings.Join([]string{
		r.Method, r.URL.EscapedPath(), r.URL.RawQuery,
		"host:" + r.URL.Host, "x-amz-content-sha256:" + content, "x-amz-date:" + stamp, "", signed, content,
	}, "\n")
	sum := sha256.Sum256([]byte(asked))
	scope := day + "/" + p.Region + "/s3/aws4_request"
	key := []byte("AWS4" + p.Secret.Open())
	for _, x := range []string{day, p.Region, "s3", "aws4_request", "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(sum[:])} {
		m := hmac.New(sha256.New, key)
		_, _ = m.Write([]byte(x))
		key = m.Sum(nil)
	}
	r.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+p.AccessKey+"/"+scope+", SignedHeaders="+signed+", Signature="+hex.EncodeToString(key))
}
