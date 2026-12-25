// Package cost holds what hashing a password costs. Only internal/auth/authtest changes it.
package cost

type Params struct {
	Time, Memory uint32
	Threads      uint8
}

func Full() Params { return Params{Time: 3, Memory: 64 * 1024, Threads: 2} }

var now = Full()

func Now() Params { return now }

func Lower() { now = Params{Time: 1, Memory: 64, Threads: 1} }
