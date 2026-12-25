//go:build linux || darwin

package volcopy

import (
	"errors"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

// copySparse copies what in holds and leaves its holes as holes. It answers the bytes it copied.
func copySparse(out, in *os.File) (int64, error) {
	fi, err := in.Stat()
	if err != nil {
		return 0, err
	}
	size := fi.Size()
	var copied int64
	for at := int64(0); at < size; {
		data, end, err := extent(in, at, size)
		if err != nil {
			return copied, err
		}
		if data == size {
			break
		}
		if _, err := in.Seek(data, io.SeekStart); err != nil {
			return copied, err
		}
		if _, err := out.Seek(data, io.SeekStart); err != nil {
			return copied, err
		}
		n, err := io.Copy(out, io.LimitReader(in, end-data))
		copied += n
		if err != nil {
			return copied, err
		}
		at = end
	}
	return copied, out.Truncate(size)
}

// extent finds the next data at or after at. A file system that knows no holes has data everywhere.
func extent(f *os.File, at, size int64) (data, end int64, err error) {
	data, err = f.Seek(at, unix.SEEK_DATA)
	switch {
	case errors.Is(err, unix.ENXIO):
		return size, size, nil
	case errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOTSUP):
		return at, size, nil
	case err != nil:
		return 0, 0, err
	}
	end, err = f.Seek(data, unix.SEEK_HOLE)
	return min(data, size), min(end, size), err
}
