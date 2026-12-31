package views

func (s *Service) SetTickCap(n int) { s.tickCap = n }

// HoldPasses keeps the next pass from starting until the answer is called.
func (s *Service) HoldPasses() func() {
	s.work.Lock()
	return s.work.Unlock
}

// Parked says whether a skill waits for the slow lane.
func (s *Service) Parked(slug string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.parked[slug]
	return ok
}
