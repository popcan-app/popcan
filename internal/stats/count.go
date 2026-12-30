package stats

// Counter is what the places of events call. No call fails, waits or takes a text that could be sent: what is not on the
// closed list of contracts/ingest is dropped, and the name of a model leaves only if popcan.app publishes it.
type Counter interface {
	Mark(f Flag)
	Add(c Count, n int64)
	Highest(g Gauge, n int64)
	// Tokens are those in and out without the ones read from a cache. agent is the provider as usage names it.
	Tokens(agent, model string, n int64)
	PhoneFault(code string)
	AgentFault(code string)
	Opened(section string, wide bool)
}

var _ Counter = (*Service)(nil)

func (s *Service) Mark(Flag)                    {}
func (s *Service) Add(Count, int64)             {}
func (s *Service) Highest(Gauge, int64)         {}
func (s *Service) Tokens(string, string, int64) {}
func (s *Service) PhoneFault(string)            {}
func (s *Service) AgentFault(string)            {}
func (s *Service) Opened(string, bool)          {}
