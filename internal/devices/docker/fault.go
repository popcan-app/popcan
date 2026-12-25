package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxFaultLog  = 64 << 10
	maxFaultLine = 300
)

// Fault reads how the phone's container ended and the last lines it wrote. What the container wrote is untrusted: it
// is capped, cleaned and only shown.
func (p *Provider) Fault(ctx context.Context, id string) (devices.Fault, error) {
	if !devices.ValidID(id) {
		return devices.Fault{}, devices.ErrNotFound
	}
	_, e := p.config(ctx)
	a, err := p.inspect(ctx, e, androidName(id))
	if err != nil {
		return devices.Fault{}, mapErr(err)
	}
	f := devices.Fault{Running: a.State.Running, Exit: a.State.ExitCode, Memory: a.State.OOMKilled, Refused: textcap.Line(a.State.Error, maxFaultLine)}
	q := url.Values{"stdout": {"1"}, "stderr": {"1"}, "tail": {strconv.Itoa(devices.MaxFaultLines)}}
	res, err := e.request(ctx, http.MethodGet, "/containers/"+url.PathEscape(androidName(id))+"/logs", q, nil, "")
	if err != nil {
		return f, nil
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, maxFaultLog))
	f.Lines = lastLines(b)
	return f, nil
}

func lastLines(b []byte) []string {
	lines := strings.Split(strings.ReplaceAll(string(unframe(b)), "\r", "\n"), "\n")
	out := textcap.List(lines, len(lines), maxFaultLine)
	return out[max(0, len(out)-devices.MaxFaultLines):]
}

// unframe joins both outputs of Docker's multiplexed stream; a container with a terminal has no frames.
func unframe(b []byte) []byte {
	var out bytes.Buffer
	for rest := b; len(rest) > 0; {
		if len(rest) < 8 || rest[0] > 2 || rest[1]|rest[2]|rest[3] != 0 {
			if out.Len() == 0 {
				return b
			}
			break
		}
		n := min(uint64(binary.BigEndian.Uint32(rest[4:8])), uint64(len(rest)-8))
		out.Write(rest[8 : 8+n])
		rest = rest[8+n:]
	}
	return out.Bytes()
}
