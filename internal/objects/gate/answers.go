package gate

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

const (
	space  = "http://s3.amazonaws.com/doc/2006-03-01/"
	maxXML = 4 << 20
	// slowTime is after how long an answer begins before its end is known.
	slowTime = 10 * time.Second
)

type failure struct {
	XMLName  xml.Name `xml:"Error"`
	Code     string   `xml:"Code"`
	Message  string   `xml:"Message"`
	Resource string   `xml:"Resource,omitempty"`
	ID       string   `xml:"RequestId"`
}

func (v *visit) failure(err error) (*fault, failure) {
	f := asFault(err)
	return f, failure{Code: f.code, Message: f.text, Resource: v.r.URL.EscapedPath(), ID: v.id}
}

func (v *visit) no(err error) {
	f, text := v.failure(err)
	if v.began {
		return
	}
	if v.r.Method == http.MethodHead {
		v.began = true
		v.w.WriteHeader(f.status)
		return
	}
	_ = v.xml(f.status, text)
}

func (v *visit) xml(status int, what any) error {
	raw, err := xml.Marshal(what)
	if err != nil {
		return objects.ErrInvalid
	}
	h := v.w.Header()
	h.Set("Content-Type", "application/xml")
	h.Set("Content-Length", strconv.Itoa(len(xml.Header)+len(raw)))
	v.began = true
	v.w.WriteHeader(status)
	_ = v.connected.SetWriteDeadline(time.Now().Add(stillTime))
	_, _ = io.WriteString(v.w, xml.Header)
	_, _ = v.w.Write(raw)
	return nil
}

func (v *visit) nothing(status int) error {
	v.began = true
	v.w.WriteHeader(status)
	return nil
}

// slow answers a write the storage may think about for long. After slowTime it begins with 200 and sends spaces, so nobody
// stops waiting; how it ended then stands in the body, as with Amazon.
func (v *visit) slow(do func(admitted func()) (any, error)) error {
	type end struct {
		what any
		err  error
	}
	over, admitted := make(chan end, 1), make(chan struct{})
	go func() {
		out := end{err: errInternal}
		defer func() {
			if broken := recover(); broken != nil {
				v.g.o.Log.Error("the gate broke at a request", "id", v.id)
			}
			over <- out
		}()
		out.what, out.err = do(func() { close(admitted) })
	}()
	answer := func(e end) error {
		if e.err != nil {
			return e.err
		}
		return v.xml(http.StatusOK, e.what)
	}
	select {
	case e := <-over:
		return answer(e)
	case <-admitted:
	}
	tick := time.NewTicker(slowTime)
	defer tick.Stop()
	select {
	case e := <-over:
		return answer(e)
	case <-tick.C:
	}
	v.began = true
	v.w.Header().Set("Content-Type", "application/xml")
	v.w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(v.w, xml.Header)
	for {
		_ = v.connected.SetWriteDeadline(time.Now().Add(stillTime))
		_ = v.connected.Flush()
		select {
		case <-tick.C:
			_, _ = io.WriteString(v.w, " ")
			continue
		case e := <-over:
			if e.err != nil {
				_, e.what = v.failure(e.err)
			}
			raw, err := xml.Marshal(e.what)
			if err != nil {
				return err
			}
			_, _ = v.w.Write(raw)
			return nil
		}
	}
}

// brought is the body of the request. Each piece of it has its own time.
type brought struct{ v *visit }

func (b brought) Read(p []byte) (int, error) {
	_ = b.v.connected.SetReadDeadline(time.Now().Add(stillTime))
	n, err := b.v.r.Body.Read(p)
	if err != nil {
		_ = b.v.connected.SetReadDeadline(time.Time{})
	}
	return n, err
}

func (v *visit) body(ofFile bool) (*body, error) {
	length := v.r.ContentLength
	return newBody(v.r.Header, brought{v}, length, v.claim, v.signer, ofFile)
}

// readXML reads a small body to its end, so that it was compared before anything is done with it.
func (v *visit) readXML(into any, ofFile bool) error {
	b, err := v.body(ofFile)
	if err != nil {
		return err
	}
	if b.size > maxXML {
		return errXML
	}
	in := &io.LimitedReader{R: b, N: maxXML + 1}
	bad := xml.NewDecoder(in).Decode(into)
	if _, err := io.Copy(io.Discard, in); err != nil {
		return err
	}
	if bad != nil || in.N <= 0 {
		return errXML
	}
	return nil
}

// write is a change by this request. It runs to its end also when the client is gone, since the storage goes on too.
func (v *visit) write(keys []string, grows, asked bool, do func(ctx context.Context, b objects.Bucket) error) error {
	err := v.g.change(v.r.Context(), v.bucket, keys, grows, asked, func(b objects.Bucket) error {
		end, err := v.g.turn(v.r.Context(), v.key.ID)
		if err != nil {
			return err
		}
		defer end()
		return do(context.WithoutCancel(v.r.Context()), b)
	})
	return there(err)
}

// there: a bucket the key opens and the table does not know is closed for an app, so nothing looks like a file that is lost.
func there(err error) error {
	if err == objects.ErrNotFound { //nolint:errorlint // reason: an answer of the storage wraps it and means a file
		return errClosed
	}
	return err
}

// read finds where a bucket lies. It never waits for a hold.
func (g *gate) read(bucket string) (objects.Bucket, error) {
	b, ok := g.o.Table.Bucket(bucket)
	switch {
	case !ok:
		return b, objects.ErrNotFound
	case b.Closed != "":
		return b, objects.ErrClosed
	}
	return b, nil
}

func (v *visit) reading(do func(ctx context.Context, b objects.Bucket) error) error {
	b, err := v.g.read(v.bucket)
	if err != nil {
		return there(err)
	}
	end, err := v.g.turn(v.r.Context(), v.key.ID)
	if err != nil {
		return err
	}
	defer end()
	return do(v.r.Context(), b)
}
