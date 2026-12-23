package views

func (s *Service) SetTickCap(n int) { s.tickCap = n }

// HoldPasses keeps the next pass from starting until the answer is called.
func (s *Service) HoldPasses() func() {
	s.work.Lock()
	return s.work.Unlock
}
