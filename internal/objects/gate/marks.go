package gate

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

const maxMark = 16 << 10

// mark is where a list goes on: with the storage's own mark while the bucket is at the same side, else behind Last. A mark of the
// storage that this gate did not seal is not passed on.
type mark struct {
	Gen   int64  `json:"g"`
	Last  string `json:"l"`
	Token string `json:"t"`
	Seal  []byte `json:"s,omitempty"`
}

func (m mark) String() string {
	raw, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func (g *gate) seal(b objects.Bucket, m mark) []byte {
	sum := hmac.New(sha256.New, g.sealing)
	_ = json.NewEncoder(sum).Encode([]any{b.At.Storage, b.At.Bucket, m.Gen, m.Last, m.Token})
	return sum.Sum(nil)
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

func unseen(name string) bool { return hidden(name) || s3.Dots(name) }

type listsAfter interface {
	ListAfter(ctx context.Context, bucket, prefix, delimiter, after string, most int) (objects.Page, error)
}

const maxPages = 100000

// list gives the next page with entries. Behind a name it repeats nothing, whatever the storage makes of it.
func (g *gate) list(ctx context.Context, c objects.Client, b objects.Bucket, prefix, delimiter string, m mark, most int) (objects.Page, error) {
	if s3.Dots(prefix[:strings.LastIndexAny(prefix, `/\`)+1]) {
		return objects.Page{}, nil
	}
	after, token := m.Last, ""
	if m.Token != "" && m.Gen == b.At.Gen && hmac.Equal(m.Seal, g.seal(b, m)) {
		after, token = "", m.Token
	}
	from, quick := c.(listsAfter)
	quick = quick && !s3.Dots(after)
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
			if o.Key > after && !unseen(o.Key) {
				out.Objects = append(out.Objects, o)
			}
		}
		for _, f := range p.Folders {
			m.Last = max(m.Last, f)
			if f > after && !unseen(f) {
				out.Folders = append(out.Folders, f)
			}
		}
		if p.Next != "" {
			next := mark{Gen: b.At.Gen, Last: m.Last, Token: p.Next}
			next.Seal = g.seal(b, next)
			out.Next = next.String()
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
