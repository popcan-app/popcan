package podman

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	backup "github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/engine"
)

func TestACopyWaitsForTheDiskAndSaysWhenMemoryRanOut(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		// killed is the look at the ended container that finds it killed for want of memory.
		code, killed int
		want         error
	}{
		"at once": {137, 1, backup.ErrMemory}, "late": {137, 4, backup.ErrMemory}, "never": {137, 0, backup.ErrInterrupted}, "well": {0, 0, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var made container
			looks := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				switch {
				case strings.HasSuffix(q.URL.Path, "/version"):
					_, _ = io.WriteString(w, `{"Components":[{"Name":"Podman Engine"}]}`)
				case strings.HasSuffix(q.URL.Path, "/containers/create"):
					_ = json.NewDecoder(q.Body).Decode(&made)
				case strings.HasSuffix(q.URL.Path, "/attach"):
					if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
						_, _ = io.WriteString(c, "HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
						_ = c.Close()
					}
				case strings.Contains(q.URL.Path, "/libpod/") && strings.HasSuffix(q.URL.Path, "/json"):
					_ = json.NewEncoder(w).Encode(map[string]any{"State": map[string]any{"ExitCode": c.code}})
				case strings.HasSuffix(q.URL.Path, "/json"):
					looks++
					_ = json.NewEncoder(w).Encode(map[string]any{"State": map[string]any{"ExitCode": c.code, "OOMKilled": c.killed > 0 && looks >= c.killed}})
				}
			}))
			t.Cleanup(s.Close)
			r := offline(t, t.TempDir())
			r.e = engine.New(s.URL)
			code, err := runner{r: r}.Run(t.Context(), backup.Command{Area: "notes", Args: []backup.Word{backup.Text("check")}})
			if code != 0 || !errors.Is(err, c.want) {
				t.Error(code, err)
			}
			if made.Limits.Memory.Limit != 1280<<20 || made.Limits.Unified["memory.high"] != "1073741824" {
				t.Errorf("%+v", made.Limits)
			}
		})
	}
}
