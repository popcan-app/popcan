package gate

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

func (v *visit) begin() error {
	if err := v.mayWrite(); err != nil {
		return err
	}
	o, err := object(v.r.Header)
	if err != nil {
		return err
	}
	if err := v.empty(); err != nil {
		return err
	}
	id := ""
	err = v.write(nil, true, false, func(ctx context.Context, b objects.Bucket) error {
		c, can, err := v.g.caller(b.At.Storage)
		if err != nil {
			return err
		}
		if can.Parts != objects.Yes {
			return errUnsupported
		}
		if err := able(can, objects.Condition{}, o); err != nil {
			return err
		}
		u, err := c.Upload(ctx, b.At.Bucket, v.name, o)
		if err != nil {
			return err
		}
		id = uploadID(b.At.Gen, u.ID)
		v.g.alive(v.bucket, id, true)
		return nil
	})
	if err != nil {
		return err
	}
	return v.xml(http.StatusOK, struct {
		XMLName xml.Name `xml:"InitiateMultipartUploadResult"`
		Space   string   `xml:"xmlns,attr"`
		Bucket  string   `xml:"Bucket"`
		Key     string   `xml:"Key"`
		ID      string   `xml:"UploadId"`
	}{Space: space, Bucket: v.bucket, Key: v.name, ID: id})
}

// empty reads a body nobody asked for, so that its hash is compared too.
func (v *visit) empty() error {
	b, err := v.body(true)
	if err != nil {
		return err
	}
	if b.size > maxXML {
		return errBody
	}
	p := make([]byte, 512)
	for {
		if _, err := b.Read(p); err != nil {
			if b.over {
				return nil
			}
			return err
		}
	}
}

var spanOf = regexp.MustCompile(`^bytes=[0-9]{1,18}-[0-9]{1,18}$`)

func (v *visit) putPart() error {
	if err := v.mayWrite(); err != nil {
		return err
	}
	n, err := number(v.q.Get("partNumber"), 1, s3.MaxParts)
	if err != nil {
		return err
	}
	id := v.q.Get("uploadId")
	if v.r.Header.Get("X-Amz-Copy-Source") != "" {
		from, key, err := v.source()
		if err != nil {
			return err
		}
		if x := v.r.Header.Get("X-Amz-Copy-Source-Range"); x != "" && !spanOf.MatchString(x) {
			return errArgument
		}
		return v.copyInto("CopyPartResult", nil, from, key, http.Header{}, func(b objects.Bucket) (url.Values, error) {
			at, err := realUpload(b, id)
			v.g.alive(v.bucket, id, err == nil)
			return url.Values{"partNumber": {strconv.Itoa(n)}, "uploadId": {at}}, err
		}, objects.Object{})
	}
	in, err := v.body(false)
	if err != nil {
		return err
	}
	var part objects.Part
	err = v.write(nil, true, false, func(ctx context.Context, b objects.Bucket) error {
		at, err := realUpload(b, id)
		if err != nil {
			return err
		}
		c, _, err := v.g.caller(b.At.Storage)
		if err != nil {
			return err
		}
		v.g.alive(v.bucket, id, true)
		part, err = c.PutPart(ctx, objects.Upload{Bucket: b.At.Bucket, Key: v.name, ID: at}, n, in, in.size)
		if err != nil {
			return err
		}
		v.g.alive(v.bucket, id, true)
		v.g.o.Table.Wrote(v.bucket, in.size, false)
		return nil
	})
	if err != nil {
		return ofBody(err)
	}
	in.tell(v.w.Header())
	v.w.Header().Set("ETag", quoted(part.ETag))
	return v.nothing(http.StatusOK)
}

func (v *visit) parts() error {
	if err := v.mayRead(); err != nil {
		return err
	}
	most, after := s3.MaxList, 0
	var err error
	if v.q.Has("max-parts") {
		if most, err = number(v.q.Get("max-parts"), 0, 1<<30); err != nil {
			return err
		}
		most = min(most, s3.MaxList)
	}
	if v.q.Get("part-number-marker") != "" {
		if after, err = number(v.q.Get("part-number-marker"), 0, 1<<30); err != nil {
			return err
		}
	}
	return v.reading(func(ctx context.Context, b objects.Bucket) error {
		at, err := realUpload(b, v.q.Get("uploadId"))
		if err != nil {
			return err
		}
		c, _, err := v.g.caller(b.At.Storage)
		if err != nil {
			return err
		}
		all, err := c.Parts(ctx, objects.Upload{Bucket: b.At.Bucket, Key: v.name, ID: at})
		if err != nil {
			return err
		}
		type part struct {
			Number int    `xml:"PartNumber"`
			ETag   string `xml:"ETag"`
			Size   int64  `xml:"Size"`
		}
		out := struct {
			XMLName xml.Name `xml:"ListPartsResult"`
			Space   string   `xml:"xmlns,attr"`
			Bucket  string   `xml:"Bucket"`
			Key     string   `xml:"Key"`
			ID      string   `xml:"UploadId"`
			After   int      `xml:"PartNumberMarker"`
			Next    int      `xml:"NextPartNumberMarker"`
			Most    int      `xml:"MaxParts"`
			More    bool     `xml:"IsTruncated"`
			Class   string   `xml:"StorageClass"`
			Parts   []part   `xml:"Part"`
		}{Space: space, Bucket: v.bucket, Key: v.name, ID: v.q.Get("uploadId"), After: after, Most: most, Class: "STANDARD"}
		for _, p := range all {
			if p.Number <= after {
				continue
			}
			if len(out.Parts) == most {
				out.More = most > 0
				break
			}
			out.Parts, out.Next = append(out.Parts, part{p.Number, quoted(p.ETag), p.Size}), p.Number
		}
		return v.xml(http.StatusOK, out)
	})
}

func (v *visit) complete() error {
	if err := v.mayWrite(); err != nil {
		return err
	}
	cond, err := condition(v.r.Header)
	if err != nil {
		return err
	}
	size := int64(-1)
	if x := v.r.Header.Get("X-Amz-Mp-Object-Size"); x != "" {
		if size, err = strconv.ParseInt(x, 10, 64); err != nil || size < 0 {
			return errArgument
		}
	}
	var ask struct {
		XMLName xml.Name `xml:"CompleteMultipartUpload"`
		Parts   []struct {
			Number int    `xml:"PartNumber"`
			ETag   string `xml:"ETag"`
		} `xml:"Part"`
	}
	if err := v.readXML(&ask, true); err != nil {
		return err
	}
	if len(ask.Parts) == 0 || len(ask.Parts) > s3.MaxParts {
		return errXML
	}
	parts := make([]objects.Part, 0, len(ask.Parts))
	for i, p := range ask.Parts {
		if i > 0 && ask.Parts[i-1].Number >= p.Number {
			return passed["InvalidPartOrder"]
		}
		if p.Number < 1 || p.Number > s3.MaxParts || s3.Tag(p.ETag) == "" || !s3.Text(p.ETag) {
			return passed["InvalidPart"]
		}
		parts = append(parts, objects.Part{Number: p.Number, ETag: s3.Tag(p.ETag)})
	}
	id := v.q.Get("uploadId")
	return v.slow(func(admitted func()) (any, error) {
		tag := ""
		err := v.write([]string{v.name}, true, cond != objects.Condition{}, func(ctx context.Context, b objects.Bucket) error {
			admitted()
			at, err := realUpload(b, id)
			if err != nil {
				return err
			}
			c, can, err := v.g.caller(b.At.Storage)
			if err != nil {
				return err
			}
			if err := able(can, cond, objects.Object{}); err != nil {
				return err
			}
			u := objects.Upload{Bucket: b.At.Bucket, Key: v.name, ID: at}
			if size >= 0 {
				if err := sized(ctx, c, u, parts, size); err != nil {
					return err
				}
			}
			if tag, err = c.Complete(ctx, u, parts, cond); err != nil {
				return err
			}
			v.g.alive(v.bucket, id, false)
			return nil
		})
		if err != nil {
			return nil, err
		}
		return struct {
			XMLName  xml.Name `xml:"CompleteMultipartUploadResult"`
			Space    string   `xml:"xmlns,attr"`
			Location string   `xml:"Location"`
			Bucket   string   `xml:"Bucket"`
			Key      string   `xml:"Key"`
			ETag     string   `xml:"ETag"`
		}{Space: space, Location: "http://" + v.r.Host + "/" + v.bucket + "/" + s3.Encode(v.name, true), Bucket: v.bucket, Key: v.name, ETag: quoted(tag)}, nil
	})
}

func sized(ctx context.Context, c *s3.Caller, u objects.Upload, parts []objects.Part, size int64) error {
	there, err := c.Parts(ctx, u)
	if err != nil {
		return err
	}
	sizes := map[int]int64{}
	for _, p := range there {
		sizes[p.Number] = p.Size
	}
	for _, p := range parts {
		size -= sizes[p.Number]
	}
	if size != 0 {
		return passed["InvalidRequest"]
	}
	return nil
}

func (v *visit) abort() error {
	if err := v.mayWrite(); err != nil {
		return err
	}
	id := v.q.Get("uploadId")
	err := v.write(nil, false, false, func(ctx context.Context, b objects.Bucket) error {
		at, err := realUpload(b, id)
		if err != nil {
			return err
		}
		c, _, err := v.g.caller(b.At.Storage)
		if err != nil {
			return err
		}
		err = c.Abort(ctx, objects.Upload{Bucket: b.At.Bucket, Key: v.name, ID: at})
		if err == nil || errors.Is(err, objects.ErrNotFound) {
			v.g.alive(v.bucket, id, false)
		}
		return err
	})
	if err != nil {
		return err
	}
	return v.nothing(http.StatusNoContent)
}
