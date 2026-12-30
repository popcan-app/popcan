package s3

import (
	"cmp"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/objects"
)

var _ objects.Client = (*Caller)(nil)

func New(o Options) objects.Client { return Open(o) }

// Kept are the headers a storage keeps with a file, besides its type.
var Kept = []string{"Cache-Control", "Content-Disposition", "Content-Encoding", "Content-Language", "Expires"}

const metaPrefix = "x-amz-meta-"

func Headers(o objects.Object) http.Header {
	h := http.Header{}
	h.Set("Content-Type", cmp.Or(o.Type, "binary/octet-stream"))
	for _, name := range Kept {
		if v := o.Headers[name]; v != "" {
			h.Set(name, v)
		}
	}
	for name, v := range o.Meta {
		h.Set(metaPrefix+name, v)
	}
	if len(o.Tags) > 0 {
		q := url.Values{}
		for k, v := range o.Tags {
			q.Set(k, v)
		}
		h.Set("X-Amz-Tagging", Query(q))
	}
	return h
}

func conditions(h http.Header, c objects.Condition) {
	if c.IfNone {
		h.Set("If-None-Match", "*")
	}
	if c.IfMatch != "" {
		h.Set("If-Match", `"`+c.IfMatch+`"`)
	}
}

// Describe reads what an answer says of a file.
func Describe(key string, h http.Header, size int64) objects.Object {
	o := objects.Object{Key: key, Size: size, ETag: Tag(h.Get("ETag")), Type: h.Get("Content-Type"), Class: h.Get("X-Amz-Storage-Class")}
	if at, err := http.ParseTime(h.Get("Last-Modified")); err == nil {
		o.Changed = at
	}
	if o.Class == "STANDARD" {
		o.Class = ""
	}
	o.Cold = cold(o.Class) && !strings.Contains(h.Get("X-Amz-Restore"), `ongoing-request="false"`)
	for _, name := range Kept {
		if v := h.Get(name); v != "" {
			if o.Headers == nil {
				o.Headers = map[string]string{}
			}
			o.Headers[name] = v
		}
	}
	for name, v := range h {
		if low := strings.ToLower(name); strings.HasPrefix(low, metaPrefix) {
			if o.Meta == nil {
				o.Meta = map[string]string{}
			}
			o.Meta[strings.TrimPrefix(low, metaPrefix)] = strings.Join(v, ",")
		}
	}
	return o
}

func (c *Caller) Head(ctx context.Context, bucket, key string) (objects.Object, error) {
	res, err := c.Do(ctx, Ask{Method: http.MethodHead, Bucket: bucket, Key: key})
	if err != nil {
		return objects.Object{}, err
	}
	defer res.Body.Close()
	return Describe(key, res.Header, res.ContentLength), nil
}

func (c *Caller) Get(ctx context.Context, bucket, key string, r objects.Range) (io.ReadCloser, objects.Object, error) {
	h := http.Header{}
	switch {
	case r.From < 0 || r.Length < 0:
		return nil, objects.Object{}, objects.ErrInvalid
	case r.Length > 0:
		h.Set("Range", "bytes="+strconv.FormatInt(r.From, 10)+"-"+strconv.FormatInt(r.From+r.Length-1, 10))
	case r.From > 0:
		h.Set("Range", "bytes="+strconv.FormatInt(r.From, 10)+"-")
	}
	res, err := c.Do(ctx, Ask{Method: http.MethodGet, Bucket: bucket, Key: key, Header: h})
	if err != nil {
		return nil, objects.Object{}, err
	}
	size := res.ContentLength
	if len(h) > 0 {
		begin, all, ok := contentRange(res.Header.Get("Content-Range"))
		if res.StatusCode != http.StatusPartialContent || !ok || begin != r.From {
			_ = res.Body.Close()
			return nil, objects.Object{}, objects.ErrStorage
		}
		size = all
	}
	return res.Body, Describe(key, res.Header, size), nil
}

func contentRange(text string) (from, all int64, ok bool) {
	rest, ok := strings.CutPrefix(text, "bytes ")
	span, total, two := strings.Cut(rest, "/")
	first, _, both := strings.Cut(span, "-")
	from, one := strconv.ParseInt(first, 10, 64)
	all, other := strconv.ParseInt(total, 10, 64)
	return from, all, ok && two && both && one == nil && other == nil
}

func (c *Caller) Put(ctx context.Context, bucket, key string, body io.Reader, size int64, o objects.Object, cond objects.Condition) (string, error) {
	h := Headers(o)
	conditions(h, cond)
	return c.send(ctx, Ask{Method: http.MethodPut, Bucket: bucket, Key: key, Header: h, Body: body, Size: size, Change: true})
}

func (c *Caller) send(ctx context.Context, a Ask) (string, error) {
	res, err := c.Do(ctx, a)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	tag := Tag(res.Header.Get("ETag"))
	if tag == "" {
		return "", objects.ErrUnclear
	}
	return tag, nil
}

type deletion struct {
	XMLName xml.Name `xml:"Delete"`
	Files   []named  `xml:"Object"`
}

type named struct {
	Key string `xml:"Key"`
}

// Delete also succeeds for a file that is not there. The names in failed were refused or never asked for.
func (c *Caller) Delete(ctx context.Context, bucket string, keys []string) ([]string, error) {
	var failed []string
	rest := keys
	for len(rest) > 0 {
		now := rest[:min(len(rest), MaxList)]
		rest = rest[len(now):]
		var ask deletion
		for _, k := range now {
			if !Name(k) {
				failed = append(failed, k)
				continue
			}
			ask.Files = append(ask.Files, named{k})
		}
		if len(ask.Files) == 0 {
			continue
		}
		text, err := xml.Marshal(ask)
		if err != nil {
			return keys, objects.ErrInvalid
		}
		sum := md5.Sum(text)
		var got struct {
			Errors []struct {
				Key  string `xml:"Key"`
				Code string `xml:"Code"`
			} `xml:"Error"`
		}
		err = c.read(ctx, Ask{
			Method: http.MethodPost, Bucket: bucket, Query: url.Values{"delete": {""}}, Text: text, Change: true,
			Header: http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}, "Content-Type": {"application/xml"}},
		}, &got)
		if err != nil {
			return append(append(failed, now...), rest...), err
		}
		for _, e := range got.Errors {
			if !errors.Is(codes[e.Code], objects.ErrNotFound) {
				failed = append(failed, e.Key)
			}
		}
	}
	return failed, nil
}

// Tagging are tags as Amazon writes them.
type Tagging struct {
	XMLName xml.Name `xml:"Tagging"`
	Set     []TagOf  `xml:"TagSet>Tag"`
}

type TagOf struct {
	Key   string `xml:"Key"`
	Value string `xml:"Value"`
}

func (c *Caller) Tags(ctx context.Context, bucket, key string) (map[string]string, error) {
	var got Tagging
	err := c.read(ctx, Ask{Method: http.MethodGet, Bucket: bucket, Key: key, Query: url.Values{"tagging": {""}}}, &got)
	if no, ok := errors.AsType[*Refusal](err); ok && no.Code == "NoSuchTagSet" {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, t := range got.Set {
		out[t.Key] = t.Value
	}
	return out, nil
}

// SetTags replaces the tags of a file. None deletes them.
func (c *Caller) SetTags(ctx context.Context, bucket, key string, tags map[string]string) error {
	a := Ask{Method: http.MethodDelete, Bucket: bucket, Key: key, Query: url.Values{"tagging": {""}}, Change: true}
	if len(tags) > 0 {
		t := Tagging{}
		for _, name := range slices.Sorted(maps.Keys(tags)) {
			t.Set = append(t.Set, TagOf{name, tags[name]})
		}
		text, err := xml.Marshal(t)
		if err != nil {
			return objects.ErrInvalid
		}
		sum := md5.Sum(text)
		a.Method, a.Text = http.MethodPut, text
		a.Header = http.Header{"Content-Md5": {base64.StdEncoding.EncodeToString(sum[:])}, "Content-Type": {"application/xml"}}
	}
	return c.nothing(ctx, a)
}

func (c *Caller) nothing(ctx context.Context, a Ask) error {
	res, err := c.Do(ctx, a)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

func (c *Caller) Upload(ctx context.Context, bucket, key string, o objects.Object) (objects.Upload, error) {
	var got struct {
		ID string `xml:"UploadId"`
	}
	err := c.read(ctx, Ask{Method: http.MethodPost, Bucket: bucket, Key: key, Query: url.Values{"uploads": {""}}, Header: Headers(o), Change: true}, &got)
	if err == nil && got.ID == "" {
		err = objects.ErrStorage
	}
	if err != nil {
		return objects.Upload{}, err
	}
	return objects.Upload{Bucket: bucket, Key: key, ID: got.ID, Began: c.o.Now()}, nil
}

func partOf(u objects.Upload, number int) (url.Values, error) {
	if number < 1 || number > MaxParts || u.ID == "" {
		return nil, objects.ErrInvalid
	}
	return url.Values{"partNumber": {strconv.Itoa(number)}, "uploadId": {u.ID}}, nil
}

func (c *Caller) PutPart(ctx context.Context, u objects.Upload, number int, body io.Reader, size int64) (objects.Part, error) {
	q, err := partOf(u, number)
	if err != nil {
		return objects.Part{}, err
	}
	tag, err := c.send(ctx, Ask{Method: http.MethodPut, Bucket: u.Bucket, Key: u.Key, Query: q, Body: body, Size: size, Change: true})
	if err != nil {
		return objects.Part{}, err
	}
	return objects.Part{Number: number, Size: size, ETag: tag}, nil
}

// Copied is what a storage says of a copy.
type Copied struct {
	XMLName xml.Name
	ETag    string `xml:"ETag"`
	Changed string `xml:"LastModified"`
	Code    string `xml:"Code"`
}

// Copy copies inside the storage. Header has what goes with it besides the source, q the part of an upload.
func (c *Caller) Copy(ctx context.Context, bucket, key, fromBucket, fromKey string, h http.Header, q url.Values) (Copied, error) {
	if fromBucket == "" || !Name(fromKey) {
		return Copied{}, objects.ErrInvalid
	}
	if h = h.Clone(); h == nil {
		h = http.Header{}
	}
	h.Set("X-Amz-Copy-Source", Encode(fromBucket+"/"+fromKey, true))
	return c.late(ctx, Ask{Method: http.MethodPut, Bucket: bucket, Key: key, Query: q, Header: h, Change: true})
}

// late reads an answer that may be an error in spite of its 200, as the storage began it before it knew.
func (c *Caller) late(ctx context.Context, a Ask) (Copied, error) {
	var got Copied
	if err := c.read(ctx, a, &got); err != nil {
		return Copied{}, err
	}
	if got.XMLName.Local == "Error" {
		return Copied{}, refusal(http.StatusInternalServerError, got.Code, true)
	}
	if got.ETag = Tag(got.ETag); got.ETag == "" {
		return Copied{}, objects.ErrUnclear
	}
	return got, nil
}

func (c *Caller) CopyPart(ctx context.Context, u objects.Upload, number int, bucket, key string, r objects.Range) (objects.Part, error) {
	q, err := partOf(u, number)
	if err != nil {
		return objects.Part{}, err
	}
	h, size := http.Header{}, r.Length
	switch {
	case r.From < 0 || r.Length < 0:
		return objects.Part{}, objects.ErrInvalid
	case r == objects.Range{}, r.Length == 0:
		o, err := c.Head(ctx, bucket, key)
		if err != nil {
			return objects.Part{}, err
		}
		if size = o.Size - r.From; size < 0 {
			return objects.Part{}, objects.ErrInvalid
		}
		h.Set("X-Amz-Copy-Source-If-Match", `"`+o.ETag+`"`)
	}
	if r.From > 0 || r.Length > 0 {
		h.Set("X-Amz-Copy-Source-Range", "bytes="+strconv.FormatInt(r.From, 10)+"-"+strconv.FormatInt(r.From+size-1, 10))
	}
	got, err := c.Copy(ctx, u.Bucket, u.Key, bucket, key, h, q)
	if err != nil {
		return objects.Part{}, err
	}
	return objects.Part{Number: number, Size: size, ETag: got.ETag}, nil
}

type completion struct {
	XMLName xml.Name        `xml:"CompleteMultipartUpload"`
	Parts   []completedPart `xml:"Part"`
}

type completedPart struct {
	Number int    `xml:"PartNumber"`
	ETag   string `xml:"ETag"`
}

func (c *Caller) Complete(ctx context.Context, u objects.Upload, parts []objects.Part, cond objects.Condition) (string, error) {
	if len(parts) == 0 || len(parts) > MaxParts || u.ID == "" {
		return "", objects.ErrInvalid
	}
	ask := completion{}
	for i, p := range parts {
		if p.Number < 1 || p.Number > MaxParts || p.ETag == "" || i > 0 && parts[i-1].Number >= p.Number {
			return "", objects.ErrInvalid
		}
		ask.Parts = append(ask.Parts, completedPart{p.Number, `"` + p.ETag + `"`})
	}
	text, err := xml.Marshal(ask)
	if err != nil {
		return "", objects.ErrInvalid
	}
	h := http.Header{"Content-Type": {"application/xml"}}
	conditions(h, cond)
	got, err := c.late(ctx, Ask{Method: http.MethodPost, Bucket: u.Bucket, Key: u.Key, Query: url.Values{"uploadId": {u.ID}}, Header: h, Text: text, Change: true})
	if err != nil {
		return "", err
	}
	o, err := c.Head(ctx, u.Bucket, u.Key)
	if err != nil || o.ETag != got.ETag {
		return "", objects.ErrUnclear
	}
	return got.ETag, nil
}

func (c *Caller) Abort(ctx context.Context, u objects.Upload) error {
	if u.ID == "" {
		return objects.ErrInvalid
	}
	return c.nothing(ctx, Ask{Method: http.MethodDelete, Bucket: u.Bucket, Key: u.Key, Query: url.Values{"uploadId": {u.ID}}, Change: true})
}

func (c *Caller) MakeBucket(ctx context.Context, bucket string) error {
	if !Bucket(bucket) {
		return objects.ErrInvalid
	}
	a := Ask{Method: http.MethodPut, Bucket: bucket, Change: true}
	if c.o.Region != objects.Region && c.o.Region != "auto" {
		text, err := xml.Marshal(struct {
			XMLName xml.Name `xml:"CreateBucketConfiguration"`
			Where   string   `xml:"LocationConstraint"`
		}{Where: c.o.Region})
		if err != nil {
			return objects.ErrInvalid
		}
		a.Text = text
	}
	return c.nothing(ctx, a)
}

func (c *Caller) RemoveBucket(ctx context.Context, bucket string) error {
	if bucket == "" {
		return objects.ErrInvalid
	}
	return c.nothing(ctx, Ask{Method: http.MethodDelete, Bucket: bucket, Change: true})
}

const maxOlder = 100

func (c *Caller) Keeps(ctx context.Context, bucket string) (objects.Keeps, error) {
	out := objects.Keeps{}
	var versions struct {
		Status string `xml:"Status"`
	}
	if err := c.read(ctx, Ask{Method: http.MethodGet, Bucket: bucket, Query: url.Values{"versioning": {""}}}, &versions); err != nil && !lacks(err) {
		return out, err
	}
	out.Versions = versions.Status == "Enabled" || versions.Status == "Suspended"
	var lock struct {
		On string `xml:"ObjectLockEnabled"`
	}
	if err := c.read(ctx, Ask{Method: http.MethodGet, Bucket: bucket, Query: url.Values{"object-lock": {""}}}, &lock); err != nil && !lacks(err) {
		return out, err
	}
	out.Locked = lock.On == "Enabled"
	if !out.Versions {
		return out, nil
	}
	out.Older = c.older(ctx, bucket)
	return out, nil
}

// older counts the versions that are not the newest, and gives -1 when it did not get to their end.
func (c *Caller) older(ctx context.Context, bucket string) int64 {
	n, q := int64(0), url.Values{"versions": {""}, "encoding-type": {"url"}}
	for range maxOlder {
		var got struct {
			Versions []struct {
				Latest bool `xml:"IsLatest"`
			} `xml:"Version"`
			More bool   `xml:"IsTruncated"`
			Key  string `xml:"NextKeyMarker"`
			ID   string `xml:"NextVersionIdMarker"`
			Form string `xml:"EncodingType"`
		}
		if c.read(ctx, Ask{Method: http.MethodGet, Bucket: bucket, Query: q}, &got) != nil {
			break
		}
		for _, v := range got.Versions {
			if !v.Latest {
				n++
			}
		}
		if !got.More {
			return n
		}
		key, _ := plain(got.Form)(got.Key)
		q.Set("key-marker", key)
		q.Set("version-id-marker", got.ID)
	}
	return -1
}

// lacks: the storage knows no versions or locks, or this bucket has none. A bucket that is gone is another matter.
func lacks(err error) bool {
	no, ok := errors.AsType[*Refusal](err)
	return ok && no.Code != "NoSuchBucket" && (no.Status == http.StatusNotFound || no.Status == http.StatusNotImplemented ||
		no.Status == http.StatusBadRequest || no.Status == http.StatusMethodNotAllowed || no.Status == http.StatusConflict)
}
