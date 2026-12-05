//go:build !linux

package volcopy

func Copy(string, string, bool) (Stats, error) { return Stats{}, ErrUnsupported }
