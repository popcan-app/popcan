package gate

import (
	"cmp"
	"context"
	"encoding/xml"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

const (
	isoTime = "2006-01-02T15:04:05.000Z"
	// madeAt is what is said of the age of every bucket. Nobody keeps it.
	madeAt = "2026-01-01T00:00:00.000Z"
)

func sorted(m map[string]string) []string { return slices.Sorted(maps.Keys(m)) }

type owner struct {
	ID   string `xml:"ID"`
	Name string `xml:"DisplayName"`
}

var popcan = owner{"popcan", "popcan"}

func (v *visit) buckets() error {
	type bucket struct {
		Name string `xml:"Name"`
		Made string `xml:"CreationDate"`
	}
	out := struct {
		XMLName xml.Name `xml:"ListAllMyBucketsResult"`
		Space   string   `xml:"xmlns,attr"`
		Owner   owner    `xml:"Owner"`
		Buckets []bucket `xml:"Buckets>Bucket"`
	}{Space: space, Owner: popcan}
	names := []string{}
	for _, r := range v.key.Rights {
		if strings.HasPrefix(r.Bucket, v.q.Get("prefix")) {
			names = append(names, r.Bucket)
		}
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		out.Buckets = append(out.Buckets, bucket{name, madeAt})
	}
	return v.xml(http.StatusOK, out)
}

func (v *visit) known() error {
	if !has(v.key, v.bucket, false) {
		return errDenied
	}
	_, err := v.g.read(v.bucket)
	return there(err)
}

func (v *visit) headBucket() error {
	if err := v.known(); err != nil {
		return err
	}
	v.w.Header().Set("X-Amz-Bucket-Region", objects.Region)
	return v.nothing(http.StatusOK)
}

// makeBucket says yes for a bucket the key has. Popcan makes the others.
func (v *visit) makeBucket() error {
	if !has(v.key, v.bucket, true) {
		return errDenied
	}
	if err := v.empty(); err != nil {
		return err
	}
	v.w.Header().Set("Location", "/"+v.bucket)
	return v.nothing(http.StatusOK)
}

func (*visit) refuse() error { return errDenied }

func (v *visit) location() error {
	if err := v.known(); err != nil {
		return err
	}
	return v.xml(http.StatusOK, struct {
		XMLName xml.Name `xml:"LocationConstraint"`
		Space   string   `xml:"xmlns,attr"`
	}{Space: space})
}

func (v *visit) versioning() error {
	if err := v.known(); err != nil {
		return err
	}
	return v.xml(http.StatusOK, struct {
		XMLName xml.Name `xml:"VersioningConfiguration"`
		Space   string   `xml:"xmlns,attr"`
	}{Space: space})
}

type entry struct {
	Key     string `xml:"Key"`
	Changed string `xml:"LastModified"`
	ETag    string `xml:"ETag"`
	Size    int64  `xml:"Size"`
	Class   string `xml:"StorageClass"`
	Owner   *owner `xml:"Owner,omitempty"`
}

type folder struct {
	Prefix string `xml:"Prefix"`
}

type listing struct {
	XMLName   xml.Name `xml:"ListBucketResult"`
	Space     string   `xml:"xmlns,attr"`
	Name      string   `xml:"Name"`
	Prefix    string   `xml:"Prefix"`
	Marker    *string  `xml:"Marker,omitempty"`
	NextName  string   `xml:"NextMarker,omitempty"`
	After     string   `xml:"StartAfter,omitempty"`
	Token     string   `xml:"ContinuationToken,omitempty"`
	NextToken string   `xml:"NextContinuationToken,omitempty"`
	Count     *int     `xml:"KeyCount,omitempty"`
	Most      int      `xml:"MaxKeys"`
	Delimiter string   `xml:"Delimiter,omitempty"`
	More      bool     `xml:"IsTruncated"`
	Encoding  string   `xml:"EncodingType,omitempty"`
	Files     []entry  `xml:"Contents"`
	Folders   []folder `xml:"CommonPrefixes"`
}

func (v *visit) encoding() (func(string) string, error) {
	switch v.q.Get("encoding-type") {
	case "":
		return func(s string) string { return s }, nil
	case "url":
		return func(s string) string { return s3.Encode(s, true) }, nil
	}
	return nil, errArgument
}

func (v *visit) listTwo() error {
	if v.q.Get("list-type") != "2" {
		return errArgument
	}
	m, err := readMark(v.q.Get("continuation-token"))
	if err != nil {
		return err
	}
	after := v.q.Get("start-after")
	if m.Last == "" && m.Token == "" {
		m.Last = after
	}
	return v.list(m, func(out *listing, p objects.Page, plain func(string) string) {
		n := len(p.Objects) + len(p.Folders)
		out.Count, out.NextToken, out.Token, out.After = &n, p.Next, v.q.Get("continuation-token"), plain(after)
	}, v.q.Get("fetch-owner") == "true")
}

func (v *visit) listOne() error {
	marker := v.q.Get("marker")
	return v.list(mark{Last: marker}, func(out *listing, p objects.Page, plain func(string) string) {
		shown := plain(marker)
		out.Marker = &shown
		if m, err := readMark(p.Next); err == nil && p.Next != "" {
			out.NextName = plain(m.Last)
		}
	}, true)
}

func (v *visit) list(m mark, finish func(out *listing, p objects.Page, plain func(string) string), owned bool) error {
	prefix, delimiter := v.q.Get("prefix"), v.q.Get("delimiter")
	if !may(v.key, v.bucket, prefix, false) {
		return errDenied
	}
	plain, err := v.encoding()
	if err != nil {
		return err
	}
	most := s3.MaxList
	if x := v.q.Get("max-keys"); x != "" {
		if most, err = number(x, 0, 1<<31-1); err != nil {
			return err
		}
		most = min(most, s3.MaxList)
	}
	if !s3.Text(prefix) || !s3.Text(delimiter) || !s3.Text(m.Last) || len(prefix)+len(delimiter) > 2*s3.MaxKey {
		return errArgument
	}
	return v.reading(func(ctx context.Context, b objects.Bucket) error {
		var p objects.Page
		if most > 0 {
			c, _, err := v.g.caller(b.At.Storage)
			if err != nil {
				return err
			}
			if p, err = v.g.list(ctx, c, b, prefix, delimiter, m, most); err != nil {
				return err
			}
		}
		out := listing{
			Space: space, Name: v.bucket, Prefix: plain(prefix), Delimiter: plain(delimiter), Most: most, More: p.Next != "",
			Encoding: v.q.Get("encoding-type"),
		}
		for _, o := range p.Objects {
			e := entry{Key: plain(o.Key), Changed: o.Changed.UTC().Format(isoTime), ETag: quoted(o.ETag), Size: o.Size, Class: cmp.Or(o.Class, "STANDARD")}
			if owned {
				e.Owner = &popcan
			}
			out.Files = append(out.Files, e)
		}
		for _, f := range p.Folders {
			out.Folders = append(out.Folders, folder{plain(f)})
		}
		finish(&out, p, plain)
		return v.xml(http.StatusOK, out)
	})
}

func (v *visit) uploads() error {
	prefix, delimiter := v.q.Get("prefix"), v.q.Get("delimiter")
	if !may(v.key, v.bucket, prefix, false) {
		return errDenied
	}
	plain, err := v.encoding()
	if err != nil {
		return err
	}
	most := s3.MaxList
	if x := v.q.Get("max-uploads"); x != "" {
		if most, err = number(x, 1, 1<<30); err != nil {
			return err
		}
		most = min(most, s3.MaxList)
	}
	afterKey, afterID := v.q.Get("key-marker"), v.q.Get("upload-id-marker")
	return v.reading(func(ctx context.Context, b objects.Bucket) error {
		c, _, err := v.g.caller(b.At.Storage)
		if err != nil {
			return err
		}
		all, err := c.Uploads(ctx, b.At.Bucket)
		if err != nil {
			return err
		}
		slices.SortFunc(all, func(x, y objects.Upload) int { return cmp.Or(cmp.Compare(x.Key, y.Key), cmp.Compare(x.ID, y.ID)) })
		type upload struct {
			Key   string `xml:"Key"`
			ID    string `xml:"UploadId"`
			Owner owner  `xml:"Owner"`
			Class string `xml:"StorageClass"`
			Began string `xml:"Initiated"`
		}
		out := struct {
			XMLName  xml.Name `xml:"ListMultipartUploadsResult"`
			Space    string   `xml:"xmlns,attr"`
			Bucket   string   `xml:"Bucket"`
			Key      string   `xml:"KeyMarker"`
			ID       string   `xml:"UploadIdMarker"`
			NextKey  string   `xml:"NextKeyMarker"`
			NextID   string   `xml:"NextUploadIdMarker"`
			Prefix   string   `xml:"Prefix"`
			Encoding string   `xml:"EncodingType,omitempty"`
			Most     int      `xml:"MaxUploads"`
			More     bool     `xml:"IsTruncated"`
			Uploads  []upload `xml:"Upload"`
			Folders  []folder `xml:"CommonPrefixes"`
		}{Space: space, Bucket: v.bucket, Key: plain(afterKey), ID: afterID, Prefix: plain(prefix), Encoding: v.q.Get("encoding-type"), Most: most}
		last := ""
		for _, u := range all {
			id := uploadID(b.At.Gen, u.ID)
			if !strings.HasPrefix(u.Key, prefix) || u.Key < afterKey || u.Key == afterKey && (afterID == "" || id <= afterID) {
				continue
			}
			inside := ""
			if at := strings.Index(u.Key[len(prefix):], delimiter); delimiter != "" && at >= 0 {
				if inside = u.Key[:len(prefix)+at+len(delimiter)]; inside == last {
					out.NextKey, out.NextID = plain(u.Key), id
					continue
				}
			}
			if len(out.Uploads)+len(out.Folders) == most {
				out.More = true
				break
			}
			out.NextKey, out.NextID = plain(u.Key), id
			if inside != "" {
				last = inside
				out.Folders = append(out.Folders, folder{plain(inside)})
				continue
			}
			out.Uploads = append(out.Uploads, upload{plain(u.Key), id, popcan, "STANDARD", began(u.Began)})
		}
		if !out.More {
			out.NextKey, out.NextID = "", ""
		}
		return v.xml(http.StatusOK, out)
	})
}

func began(at time.Time) string { return at.UTC().Format(isoTime) }
