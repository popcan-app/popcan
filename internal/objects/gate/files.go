package gate

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

// asks are the headers of a read that go on to the storage, answers those that come back.
var (
	asks    = []string{"Range", "If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since"}
	answers = []string{
		"Accept-Ranges", "Cache-Control", "Content-Disposition", "Content-Encoding", "Content-Language", "Content-Range", "Content-Type",
		"ETag", "Expires", "Last-Modified", "X-Amz-Mp-Parts-Count", "X-Amz-Tagging-Count",
	}
	instead = map[string]string{
		"response-cache-control": "Cache-Control", "response-content-disposition": "Content-Disposition",
		"response-content-encoding": "Content-Encoding", "response-content-language": "Content-Language",
		"response-content-type": "Content-Type", "response-expires": "Expires",
	}
)

var pieces = sync.Pool{New: func() any { p := make([]byte, 64<<10); return &p }}

func (v *visit) mayRead() error {
	switch {
	case !may(v.key, v.bucket, v.name, false):
		return errDenied
	case hidden(v.name):
		return errNoKey
	}
	return nil
}

func (v *visit) mayWrite() error {
	if hidden(v.name) || !may(v.key, v.bucket, v.name, true) {
		return errDenied
	}
	return nil
}

func (v *visit) get() error {
	if err := v.mayRead(); err != nil {
		return err
	}
	a := s3.Ask{Method: v.r.Method, Key: v.name, Header: http.Header{}, Query: url.Values{}}
	for _, name := range asks {
		if x := v.r.Header.Get(name); x != "" {
			a.Header.Set(name, x)
		}
	}
	if v.q.Has("partNumber") {
		n, err := number(v.q.Get("partNumber"), 1, s3.MaxParts)
		if err != nil {
			return err
		}
		a.Query.Set("partNumber", strconv.Itoa(n))
	}
	for name := range v.q {
		if strings.HasPrefix(name, "response-") && instead[name] == "" {
			return errArgument
		}
	}
	return v.reading(func(ctx context.Context, b objects.Bucket) error {
		c, _, err := v.g.caller(b.At.Storage)
		if err != nil {
			return err
		}
		a.Bucket = b.At.Bucket
		res, err := c.Do(ctx, a)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		v.give(res)
		return nil
	})
}

func (v *visit) give(res *http.Response) {
	h := v.w.Header()
	for _, name := range answers {
		if x := res.Header.Get(name); x != "" {
			h.Set(name, x)
		}
	}
	for name, x := range res.Header {
		if strings.HasPrefix(strings.ToLower(name), "x-amz-meta-") {
			h[strings.ToLower(name)] = x
		}
	}
	for name, header := range instead {
		if x := v.q.Get(name); x != "" && res.StatusCode != http.StatusNotModified {
			h.Set(header, x)
		}
	}
	if res.ContentLength >= 0 && res.StatusCode != http.StatusNotModified {
		h.Set("Content-Length", strconv.FormatInt(res.ContentLength, 10))
	}
	v.began = true
	v.w.WriteHeader(res.StatusCode)
	if v.r.Method == http.MethodHead {
		return
	}
	p, ok := pieces.Get().(*[]byte)
	if !ok {
		return
	}
	defer pieces.Put(p)
	for {
		n, err := res.Body.Read(*p)
		if n > 0 {
			_ = v.connected.SetWriteDeadline(time.Now().Add(stillTime))
			if _, bad := v.w.Write((*p)[:n]); bad != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func number(text string, least, most int) (int, error) {
	n, err := strconv.Atoi(text)
	if err != nil || n < least || n > most {
		return 0, errArgument
	}
	return n, nil
}

// object is what the headers of a write say of the file.
func object(h http.Header) (objects.Object, error) {
	o := objects.Object{Type: h.Get("Content-Type"), Headers: map[string]string{}, Meta: map[string]string{}}
	for _, name := range s3.Kept {
		x := h.Get(name)
		if name == "Content-Encoding" {
			x = withoutChunks(h.Values(name))
		}
		if x != "" {
			o.Headers[name] = x
		}
	}
	for name, x := range h {
		if low, ok := strings.CutPrefix(strings.ToLower(name), "x-amz-meta-"); ok {
			o.Meta[low] = strings.Join(x, ",")
		}
	}
	if text := h.Get("X-Amz-Tagging"); text != "" {
		q, err := url.ParseQuery(text)
		if err != nil {
			return o, passed["InvalidTag"]
		}
		o.Tags = map[string]string{}
		for k, x := range q {
			if len(x) != 1 || k == "" {
				return o, passed["InvalidTag"]
			}
			o.Tags[k] = x[0]
		}
	}
	return o, nil
}

func withoutChunks(values []string) string {
	out := []string{}
	for x := range strings.SplitSeq(strings.Join(values, ","), ",") {
		if x = strings.TrimSpace(x); x != "" && !strings.EqualFold(x, "aws-chunked") {
			out = append(out, x)
		}
	}
	return strings.Join(out, ",")
}

// condition reads the condition of a write. Only one fingerprint, or none at all, can be asked for.
func condition(h http.Header) (objects.Condition, error) {
	c := objects.Condition{}
	if h.Get("If-Modified-Since") != "" || h.Get("If-Unmodified-Since") != "" {
		return c, errUnsupported
	}
	if x := h.Get("If-None-Match"); x != "" {
		if x != "*" {
			return c, errUnsupported
		}
		c.IfNone = true
	}
	if x := h.Get("If-Match"); x != "" {
		c.IfMatch = s3.Tag(x)
		if c.IfMatch == "" || strings.ContainsAny(c.IfMatch, `*,"`) || c.IfNone {
			return c, errUnsupported
		}
	}
	return c, nil
}

// able says whether the storage can do what is asked. A condition it ignores would be a false yes.
func able(can objects.Can, c objects.Condition, o objects.Object) error {
	if c.IfNone && can.IfNoneMatch != objects.Yes || c.IfMatch != "" && can.IfMatch != objects.Yes || len(o.Tags) > 0 && can.Tags != objects.Yes {
		return errUnsupported
	}
	return nil
}

// ofBody: a body that was wrong is told as what was wrong with it.
func ofBody(err error) error {
	if errors.Is(err, objects.ErrInvalid) {
		if _, refused := errors.AsType[*s3.Refusal](err); !refused {
			return errBody
		}
	}
	return err
}

func quoted(tag string) string { return `"` + tag + `"` }

func (v *visit) put() error {
	if err := v.mayWrite(); err != nil {
		return err
	}
	if v.r.Header.Get("X-Amz-Copy-Source") != "" {
		return v.copy()
	}
	for name := range v.r.Header {
		if low := strings.ToLower(name); strings.HasPrefix(low, "x-amz-copy-") || strings.HasSuffix(low, "-directive") {
			return errArgument
		}
	}
	o, err := object(v.r.Header)
	if err != nil {
		return err
	}
	cond, err := condition(v.r.Header)
	if err != nil {
		return err
	}
	in, err := v.body(false)
	if err != nil {
		return err
	}
	tag := ""
	err = v.write([]string{v.name}, true, cond != objects.Condition{}, func(ctx context.Context, b objects.Bucket) error {
		c, can, err := v.g.caller(b.At.Storage)
		if err != nil {
			return err
		}
		if err := able(can, cond, o); err != nil {
			return err
		}
		if tag, err = c.Put(ctx, b.At.Bucket, v.name, in, in.size, o, cond); err != nil {
			return err
		}
		v.g.o.Table.Wrote(v.bucket, in.size, false)
		return nil
	})
	if err != nil {
		return ofBody(err)
	}
	in.tell(v.w.Header())
	v.w.Header().Set("ETag", quoted(tag))
	return v.nothing(http.StatusOK)
}

func (v *visit) delete() error {
	if err := v.mayWrite(); err != nil {
		return err
	}
	if v.r.Header.Get("If-Match") != "" {
		return errUnsupported
	}
	err := v.write([]string{v.name}, false, false, func(ctx context.Context, b objects.Bucket) error {
		c, _, err := v.g.caller(b.At.Storage)
		if err != nil {
			return err
		}
		res, err := c.Do(ctx, s3.Ask{Method: http.MethodDelete, Bucket: b.At.Bucket, Key: v.name, Change: true})
		if err != nil {
			return err
		}
		return res.Body.Close()
	})
	if no, ok := errors.AsType[*s3.Refusal](err); err != nil && (!ok || no.Code == "NoSuchBucket" || !errors.Is(err, objects.ErrNotFound)) {
		return err
	}
	return v.nothing(http.StatusNoContent)
}

func (v *visit) deleteMany() error {
	if !has(v.key, v.bucket, true) {
		return errDenied
	}
	var ask struct {
		XMLName xml.Name `xml:"Delete"`
		Quiet   bool     `xml:"Quiet"`
		Files   []struct {
			Key     string  `xml:"Key"`
			Version *string `xml:"VersionId"`
			ETag    *string `xml:"ETag"`
			Changed *string `xml:"LastModifiedTime"`
			Size    *string `xml:"Size"`
			Other   []struct {
				XMLName xml.Name
			} `xml:",any"`
		} `xml:"Object"`
	}
	if err := v.readXML(&ask, false); err != nil {
		return err
	}
	if len(ask.Files) == 0 || len(ask.Files) > s3.MaxList {
		return errXML
	}
	type gone struct {
		Key string `xml:"Key"`
	}
	type bad struct {
		Key     string `xml:"Key"`
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
	}
	out := struct {
		XMLName xml.Name `xml:"DeleteResult"`
		Space   string   `xml:"xmlns,attr"`
		Gone    []gone   `xml:"Deleted"`
		Bad     []bad    `xml:"Error"`
	}{Space: space}
	keys := []string{}
	for _, f := range ask.Files {
		var no *fault
		switch {
		case !s3.Name(f.Key):
			no = errName
		case hidden(f.Key), !may(v.key, v.bucket, f.Key, true):
			no = errDenied
		case f.Version != nil, f.ETag != nil, f.Changed != nil, f.Size != nil, len(f.Other) > 0:
			no = errUnsupported
		}
		if no != nil {
			out.Bad = append(out.Bad, bad{f.Key, no.code, no.text})
			continue
		}
		keys = append(keys, f.Key)
	}
	failed := map[string]bool{}
	if len(keys) > 0 {
		err := v.write(keys, false, false, func(ctx context.Context, b objects.Bucket) error {
			c, _, err := v.g.caller(b.At.Storage)
			if err != nil {
				return err
			}
			left, err := c.Delete(ctx, b.At.Bucket, keys)
			for _, k := range left {
				failed[k] = true
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	for _, k := range keys {
		switch {
		case failed[k]:
			out.Bad = append(out.Bad, bad{k, errInternal.code, errInternal.text})
		case !ask.Quiet:
			out.Gone = append(out.Gone, gone{k})
		}
	}
	return v.xml(http.StatusOK, out)
}

func (v *visit) tags() error {
	if err := v.mayRead(); err != nil {
		return err
	}
	return v.reading(func(ctx context.Context, b objects.Bucket) error {
		c, can, err := v.g.caller(b.At.Storage)
		if err != nil {
			return err
		}
		if can.Tags != objects.Yes {
			return errUnsupported
		}
		tags, err := c.Tags(ctx, b.At.Bucket, v.name)
		if err != nil {
			return err
		}
		out := struct {
			XMLName xml.Name   `xml:"Tagging"`
			Space   string     `xml:"xmlns,attr"`
			Set     []s3.TagOf `xml:"TagSet>Tag"`
		}{Space: space}
		for _, name := range sorted(tags) {
			out.Set = append(out.Set, s3.TagOf{Key: name, Value: tags[name]})
		}
		if len(out.Set) == 0 {
			return v.xml(http.StatusOK, struct {
				XMLName xml.Name `xml:"Tagging"`
				Space   string   `xml:"xmlns,attr"`
				Set     string   `xml:"TagSet"`
			}{Space: space})
		}
		return v.xml(http.StatusOK, out)
	})
}

func (v *visit) setTags() error {
	if err := v.mayWrite(); err != nil {
		return err
	}
	tags, status := map[string]string{}, http.StatusNoContent
	if v.r.Method == http.MethodPut {
		var ask s3.Tagging
		if err := v.readXML(&ask, false); err != nil {
			return err
		}
		for _, t := range ask.Set {
			if _, twice := tags[t.Key]; twice || t.Key == "" || !s3.Text(t.Key) || !s3.Text(t.Value) {
				return passed["InvalidTag"]
			}
			tags[t.Key] = t.Value
		}
		status = http.StatusOK
	}
	err := v.write([]string{v.name}, false, false, func(ctx context.Context, b objects.Bucket) error {
		c, can, err := v.g.caller(b.At.Storage)
		if err != nil {
			return err
		}
		if can.Tags != objects.Yes {
			return errUnsupported
		}
		return c.SetTags(ctx, b.At.Bucket, v.name, tags)
	})
	if err != nil {
		return err
	}
	return v.nothing(status)
}

type copied struct {
	XMLName xml.Name
	Space   string `xml:"xmlns,attr"`
	Changed string `xml:"LastModified,omitempty"`
	ETag    string `xml:"ETag"`
}

// source reads what a copy is made of: the header is an address, so it is taken apart like one.
func (v *visit) source() (bucket, key string, err error) {
	text := v.r.Header.Get("X-Amz-Copy-Source")
	if len(v.r.Header.Values("X-Amz-Copy-Source")) != 1 || strings.Contains(text, "?") {
		return "", "", errUnsupported
	}
	text, err = url.PathUnescape(text)
	if err != nil {
		return "", "", errArgument
	}
	bucket, key, _ = strings.Cut(strings.TrimPrefix(text, "/"), "/")
	switch {
	case !s3.Name(key):
		return "", "", errName
	case !may(v.key, bucket, key, false):
		return "", "", errDenied
	case hidden(key):
		return "", "", errNoKey
	}
	return bucket, key, nil
}

func (v *visit) copyInto(kind string, keys []string, from, key string, h http.Header, q func(b objects.Bucket) (url.Values, error), o objects.Object) error {
	for name, x := range v.r.Header {
		if low := strings.ToLower(name); strings.HasPrefix(low, "x-amz-copy-source-") {
			h[name] = x
		}
	}
	return v.slow(func(admitted func()) (any, error) {
		var got s3.Copied
		err := v.write(keys, true, false, func(ctx context.Context, b objects.Bucket) error {
			admitted()
			at, err := v.g.read(from)
			if err != nil {
				return there(err)
			}
			if at.At.Storage != b.At.Storage {
				return errUnsupported
			}
			c, can, err := v.g.caller(b.At.Storage)
			if err != nil {
				return err
			}
			if len(o.Tags) > 0 && can.Tags != objects.Yes || len(keys) == 0 && can.CopyParts != objects.Yes {
				return errUnsupported
			}
			with, err := q(b)
			if err != nil {
				return err
			}
			got, err = c.Copy(ctx, b.At.Bucket, v.name, at.At.Bucket, key, h, with)
			return err
		})
		if err != nil {
			return nil, err
		}
		v.g.o.Table.Wrote(v.bucket, 0, false)
		return copied{XMLName: xml.Name{Local: kind}, Space: space, Changed: got.Changed, ETag: quoted(got.ETag)}, nil
	})
}

func (v *visit) copy() error {
	from, key, err := v.source()
	if err != nil {
		return err
	}
	if v.r.Header.Get("If-Match") != "" || v.r.Header.Get("If-None-Match") != "" {
		return errUnsupported
	}
	h, o := http.Header{}, objects.Object{}
	meta, tags := v.r.Header.Get("X-Amz-Metadata-Directive"), v.r.Header.Get("X-Amz-Tagging-Directive")
	for _, x := range []string{meta, tags} {
		if x != "" && x != "COPY" && x != "REPLACE" {
			return errArgument
		}
	}
	if meta == "REPLACE" || tags == "REPLACE" {
		if o, err = object(v.r.Header); err != nil {
			return err
		}
		if meta != "REPLACE" {
			o = objects.Object{Tags: o.Tags}
		}
		if tags != "REPLACE" {
			o.Tags = nil
		}
		h = s3.Headers(o)
		if meta != "REPLACE" {
			h.Del("Content-Type")
		}
	}
	if meta != "" {
		h.Set("X-Amz-Metadata-Directive", meta)
	}
	if tags != "" {
		h.Set("X-Amz-Tagging-Directive", tags)
	}
	return v.copyInto("CopyObjectResult", []string{v.name}, from, key, h, func(objects.Bucket) (url.Values, error) { return nil, nil }, o)
}
