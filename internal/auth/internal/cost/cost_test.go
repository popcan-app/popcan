package cost

import "testing"

func TestTheCostIsFullUntilItIsLowered(t *testing.T) {
	if Now() != (Params{Time: 3, Memory: 65536, Threads: 2}) {
		t.Fatal(Now())
	}
	defer func() { now = Full() }()
	Lower()
	if Now().Memory >= Full().Memory {
		t.Fatal(Now())
	}
}
