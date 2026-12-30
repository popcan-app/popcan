package devicesapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

const MaxPanelLogs = 2000

type LogsInput struct {
	Package string   `query:"package" maxLength:"255" pattern:"^[A-Za-z][A-Za-z0-9_]*(\\.[A-Za-z0-9_]+)+$" doc:"Only the processes of this app"`
	Level   string   `query:"level" enum:"V,D,I,W,E,F" doc:"The lowest level kept"`
	Tags    []string `query:"tags,explode" maxItems:"32" doc:"Only these exact tags"`
	Buffers []string `query:"buffers,explode" maxItems:"5" enum:"main,radio,system,crash,kernel" doc:"Log buffers; main, system and crash when empty"`
	Since   int64    `query:"since" minimum:"0" doc:"Only entries written at or after this time, ms since the epoch"`
	Max     int      `query:"max" minimum:"1" maximum:"2000" default:"500" doc:"The newest entries kept"`
}

func (in LogsInput) query() deviceapi.LogQuery {
	q := deviceapi.LogQuery{Package: in.Package, Level: in.Level, Tags: in.Tags, Buffers: in.Buffers, Since: in.Since, Max: in.Max}
	if q.Max <= 0 || q.Max > MaxPanelLogs {
		q.Max = deviceapi.DefaultLogLimit
	}
	return q
}

func (h *Handler) registerLogs(s *api.Server) {
	api.Register(s, op("devices-logs", http.MethodGet, "/api/v1/device/logs", "Read the newest entries of the device's Android log", scopeRead),
		func(ctx context.Context, in *LogsInput) (*struct{ Body deviceapi.Logs }, error) {
			q := in.query()
			if q.Validate() != nil {
				return nil, huma.Error422UnprocessableEntity("invalid log filter")
			}
			var out deviceapi.Logs
			err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
				if !c.Hello().Has(deviceapi.FeatureLogs) {
					return huma.Error501NotImplemented("this device cannot read its log")
				}
				var err error
				out, err = c.LogsRead(ctx, q)
				return err
			})
			if err != nil {
				return nil, err
			}
			if h.logRead != nil {
				h.logRead(ctx)
			}
			if out.Entries == nil {
				out.Entries = []deviceapi.LogEntry{}
			}
			return &struct{ Body deviceapi.Logs }{Body: out}, nil
		})
}
