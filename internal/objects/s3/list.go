package s3

import (
	"cmp"
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

const (
	maxAnswer = 16 << 20
	// MaxList is how many entries one page has at most.
	MaxList = 1000
	// MaxUploads is how many uploads in parts are read of one bucket.
	MaxUploads = 10000
	// MaxParts is how many parts an upload has at most.
	MaxParts = 10000
	last     = "\U0010FFFF"
)

func (c *Caller) read(ctx context.Context, a Ask, into any) error {
	res, err := c.Do(ctx, a)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := xml.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(into); err != nil {
		if a.Change {
			return objects.ErrUnclear
		}
		return objects.ErrStorage
	}
	return nil
}

type listed struct {
	Entries []struct {
		Key     string `xml:"Key"`
		Size    int64  `xml:"Size"`
		ETag    string `xml:"ETag"`
		Changed string `xml:"LastModified"`
		Class   string `xml:"StorageClass"`
	} `xml:"Contents"`
	Folders []struct {
		Prefix string `xml:"Prefix"`
	} `xml:"CommonPrefixes"`
	More     bool   `xml:"IsTruncated"`
	Next     string `xml:"NextContinuationToken"`
	Encoding string `xml:"EncodingType"`
}

func when(text string) time.Time {
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}
	}
	return at
}

// Tag is a fingerprint without its quotes.
func Tag(text string) string { return strings.Trim(strings.TrimPrefix(text, "W/"), `"`) }

func cold(class string) bool { return class == "GLACIER" || class == "DEEP_ARCHIVE" }

func plain(encoding string) func(string) (string, error) {
	if encoding != "url" {
		return func(s string) (string, error) { return s, nil }
	}
	return url.QueryUnescape
}

func (c *Caller) page(ctx context.Context, bucket string, q url.Values) (objects.Page, error) {
	q.Set("list-type", "2")
	q.Set("encoding-type", "url")
	var got listed
	if err := c.read(ctx, Ask{Method: http.MethodGet, Bucket: bucket, Query: q}, &got); err != nil {
		return objects.Page{}, err
	}
	out, open := objects.Page{}, plain(got.Encoding)
	for _, e := range got.Entries {
		key, err := open(e.Key)
		if err != nil {
			return objects.Page{}, objects.ErrStorage
		}
		o := objects.Object{Key: key, Size: e.Size, ETag: Tag(e.ETag), Changed: when(e.Changed)}
		if e.Class != "" && e.Class != "STANDARD" {
			o.Class, o.Cold = e.Class, cold(e.Class)
		}
		out.Objects = append(out.Objects, o)
	}
	for _, f := range got.Folders {
		name, err := open(f.Prefix)
		if err != nil {
			return objects.Page{}, objects.ErrStorage
		}
		out.Folders = append(out.Folders, name)
	}
	if got.More {
		if got.Next == "" {
			return objects.Page{}, objects.ErrStorage
		}
		out.Next = got.Next
	}
	return out, nil
}

func (c *Caller) List(ctx context.Context, bucket, prefix, delimiter, next string, most int) (objects.Page, error) {
	q := asked(prefix, delimiter, most)
	if next != "" {
		q.Set("continuation-token", next)
	}
	return c.page(ctx, bucket, q)
}

func asked(prefix, delimiter string, most int) url.Values {
	q := url.Values{"max-keys": {strconv.Itoa(min(cmp.Or(max(most, 0), MaxList), MaxList))}}
	if prefix != "" {
		q.Set("prefix", prefix)
	}
	if delimiter != "" {
		q.Set("delimiter", delimiter)
	}
	return q
}

// ListAfter begins behind a name, or behind everything in it when it is a folder of this list.
func (c *Caller) ListAfter(ctx context.Context, bucket, prefix, delimiter, after string, most int) (objects.Page, error) {
	q := asked(prefix, delimiter, most)
	if after != "" {
		if Folder(after, prefix, delimiter) {
			q.Set("start-after", after+last)
		} else {
			q.Set("start-after", after)
		}
	}
	return c.page(ctx, bucket, q)
}

// Folder says whether name stands for a folder in a list with this prefix and delimiter.
func Folder(name, prefix, delimiter string) bool {
	rest, ok := strings.CutPrefix(name, prefix)
	return ok && delimiter != "" && strings.Index(rest, delimiter)+len(delimiter) == len(rest) && strings.HasSuffix(rest, delimiter)
}

func (c *Caller) Uploads(ctx context.Context, bucket string) ([]objects.Upload, error) {
	out, q := []objects.Upload{}, url.Values{"uploads": {""}, "encoding-type": {"url"}}
	for {
		var got struct {
			Uploads []struct {
				Key   string `xml:"Key"`
				ID    string `xml:"UploadId"`
				Began string `xml:"Initiated"`
			} `xml:"Upload"`
			More     bool   `xml:"IsTruncated"`
			Key      string `xml:"NextKeyMarker"`
			ID       string `xml:"NextUploadIdMarker"`
			Encoding string `xml:"EncodingType"`
		}
		if err := c.read(ctx, Ask{Method: http.MethodGet, Bucket: bucket, Query: q}, &got); err != nil {
			return nil, err
		}
		open := plain(got.Encoding)
		for _, u := range got.Uploads {
			key, err := open(u.Key)
			if err != nil {
				return nil, objects.ErrStorage
			}
			out = append(out, objects.Upload{Bucket: bucket, Key: key, ID: u.ID, Began: when(u.Began)})
		}
		key, err := open(got.Key)
		if err != nil {
			return nil, objects.ErrStorage
		}
		if !got.More || len(out) >= MaxUploads {
			return out[:min(len(out), MaxUploads)], nil
		}
		if key == "" || key == q.Get("key-marker") && got.ID == q.Get("upload-id-marker") {
			return nil, objects.ErrStorage
		}
		q.Set("key-marker", key)
		q.Set("upload-id-marker", got.ID)
	}
}

func (c *Caller) Parts(ctx context.Context, u objects.Upload) ([]objects.Part, error) {
	out, q := []objects.Part{}, url.Values{"uploadId": {u.ID}}
	for {
		var got struct {
			Parts []struct {
				Number int    `xml:"PartNumber"`
				Size   int64  `xml:"Size"`
				ETag   string `xml:"ETag"`
			} `xml:"Part"`
			More bool `xml:"IsTruncated"`
			Next int  `xml:"NextPartNumberMarker"`
		}
		if err := c.read(ctx, Ask{Method: http.MethodGet, Bucket: u.Bucket, Key: u.Key, Query: q}, &got); err != nil {
			return nil, err
		}
		for _, p := range got.Parts {
			out = append(out, objects.Part{Number: p.Number, Size: p.Size, ETag: Tag(p.ETag)})
		}
		if !got.More {
			return out, nil
		}
		if len(out) > MaxParts || len(got.Parts) == 0 || strconv.Itoa(got.Next) == q.Get("part-number-marker") {
			return nil, objects.ErrStorage
		}
		q.Set("part-number-marker", strconv.Itoa(got.Next))
	}
}

func (c *Caller) Buckets(ctx context.Context) ([]string, error) {
	var got struct {
		Names []string `xml:"Buckets>Bucket>Name"`
	}
	if err := c.read(ctx, Ask{Method: http.MethodGet}, &got); err != nil {
		return nil, err
	}
	return got.Names, nil
}
