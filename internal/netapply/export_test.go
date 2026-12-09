package netapply

func HoldListSlots(a *Applier, n int) func() {
	for range n {
		a.lists <- struct{}{}
	}
	return func() {
		for range n {
			<-a.lists
		}
	}
}
