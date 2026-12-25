package deviceapitest

import (
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

var logRank = map[string]int{"V": 0, "D": 1, "I": 2, "W": 3, "E": 4, "F": 5}

func (s *Server) logHandlers() {
	s.handlers["logs.read"] = func(c *Call) (any, error) {
		var q deviceapi.LogQuery
		if err := decode(c, &q); err != nil {
			return nil, bad()
		}
		if q.Max == 0 {
			q.Max = deviceapi.DefaultLogLimit
		}
		if q.Validate() != nil {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if !slices.Contains(s.st.Features, deviceapi.FeatureLogs) {
			return nil, &deviceapi.Error{Code: "unknown_method"}
		}
		uid := -1
		if q.Package != "" {
			for _, u := range s.st.NetUIDs {
				if u.UID < perUser && slices.Contains(u.Packages, q.Package) {
					uid = u.UID
				}
			}
			if uid < 0 {
				return nil, notFound()
			}
		} else if q.UID != nil {
			uid = *q.UID
		}
		buffers := q.Buffers
		if len(buffers) == 0 {
			buffers = []string{"main", "system", "crash"}
		}
		out := []deviceapi.LogEntry{}
		for _, e := range s.st.Logs {
			switch {
			case uid >= 0 && e.UID != uid,
				q.Since > 0 && e.Time < q.Since,
				q.Level != "" && logRank[e.Level] < logRank[q.Level],
				len(q.Tags) > 0 && !slices.Contains(q.Tags, e.Tag),
				!slices.Contains(buffers, e.Buffer):
				continue
			}
			out = append(out, e)
		}
		truncated := len(out) > q.Max
		if truncated {
			out = out[len(out)-q.Max:]
		}
		return map[string]any{"entries": out, "truncated": truncated}, nil
	}
}
