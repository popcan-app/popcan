//go:build !unix

package sharedfiles

func diskSpace(string) (int64, int64, error) { return -1, -1, nil }
