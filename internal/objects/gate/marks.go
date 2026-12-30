package gate

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

const maxMark = 16 << 10

// mark is where a list goes on: with the storage's own mark while the bucket is at the same side, else behind Last.
type mark struct {
	Gen   int64  `json:"g"`
	Last  string `json:"l"`
	Token string `json:"t"`
}

func (m mark) String() string {
	raw, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func readMark(text string) (mark, error) {
	var m mark
	if text == "" {
		return m, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(text)
	if len(text) > maxMark || err != nil || json.Unmarshal(raw, &m) != nil || m.Last == "" && m.Token == "" {
		return mark{}, errArgument
	}
	return m, nil
}

// hidden are names of Popcan in a bucket.
func hidden(key string) bool { return strings.HasPrefix(key, objects.Mark) }

type listsAfter interface {
	ListAfter(ctx context.Context, bucket, prefix, delimiter, after string, most int) (objects.Page, error)
}

const maxPages = 100000

// list gives the next page with entries. Behind a name it repeats nothing, whatever the storage makes of it.
func list(ctx context.Context, c objects.Client, b objects.Bucket, prefix, delimiter string, m mark, most int) (objects.Page, error) {
	after, token := m.Last, ""
	if m.Token != "" && m.Gen == b.At.Gen {
		after, token = "", m.Token
	}
	from, quick := c.(listsAfter)
	for range maxPages {
		var p objects.Page
		var err error
		if after != "" && token == "" && quick {
			p, err = from.ListAfter(ctx, b.At.Bucket, prefix, delimiter, after, most)
		} else {
			p, err = c.List(ctx, b.At.Bucket, prefix, delimiter, token, most)
		}
		if err != nil {
			return objects.Page{}, err
		}
		out := objects.Page{}
		for _, o := range p.Objects {
			m.Last = max(m.Last, o.Key)
			if o.Key > after && !hidden(o.Key) {
				out.Objects = append(out.Objects, o)
			}
		}
		for _, f := range p.Folders {
			m.Last = max(m.Last, f)
			if f > after && !hidden(f) {
				out.Folders = append(out.Folders, f)
			}
		}
		if p.Next != "" {
			out.Next = mark{Gen: b.At.Gen, Last: m.Last, Token: p.Next}.String()
		}
		if len(out.Objects)+len(out.Folders) > 0 || p.Next == "" {
			return out, nil
		}
		token = p.Next
	}
	return objects.Page{}, objects.ErrStorage
}

func uploadID(gen int64, id string) string { return strconv.FormatInt(gen, 36) + "." + id }

// realUpload is the storage's own number of an upload. One that began at another side is gone.
func realUpload(b objects.Bucket, id string) (string, error) {
	gen, rest, ok := strings.Cut(id, ".")
	n, err := strconv.ParseInt(gen, 36, 64)
	if !ok || err != nil || rest == "" || len(rest) > 2048 || n != b.At.Gen || !s3.Text(rest) {
		return "", errNoUpload
	}
	return rest, nil
}
