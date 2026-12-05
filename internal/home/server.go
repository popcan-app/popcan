package home

import "context"

const MaxCPUSamples = 12

type ServerStats struct {
	Available   bool      `json:"available"`
	CPU         []float64 `json:"cpu"`
	CPUNow      float64   `json:"cpuNow"`
	MemoryUsed  int64     `json:"memoryUsed"`
	MemoryTotal int64     `json:"memoryTotal"`
	DiskUsed    int64     `json:"diskUsed"`
	DiskTotal   int64     `json:"diskTotal"`
	UptimeSec   int64     `json:"uptimeSec"`
	TempC       float64   `json:"tempC,omitempty"`
}

type ServerReader interface {
	Server(ctx context.Context) ServerStats
}

func (s *Service) SetServer(r ServerReader) { s.server = r }

func (s *Service) Server(ctx context.Context) ServerStats {
	if s.server == nil {
		return ServerStats{CPU: []float64{}}
	}
	st := s.server.Server(ctx)
	if len(st.CPU) > MaxCPUSamples {
		st.CPU = st.CPU[len(st.CPU)-MaxCPUSamples:]
	}
	if st.CPU == nil {
		st.CPU = []float64{}
	}
	return st
}
