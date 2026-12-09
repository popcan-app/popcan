package filesapi

import (
	"context"
	"io"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const SharedID = "shared"

type Shared interface {
	List(ctx context.Context, dir string, offset, limit int) (deviceapi.FileList, error)
	Stat(ctx context.Context, p string) (deviceapi.FileInfo, error)
	Mkdir(ctx context.Context, p string) (bool, error)
	Move(ctx context.Context, from, to string, overwrite bool) error
	Delete(ctx context.Context, p string, recursive bool) (int, error)
	Read(ctx context.Context, p string, offset, size int64) (deviceapi.FileReadInfo, io.ReadCloser, error)
	Write(ctx context.Context, p string, size int64, body io.Reader) (deviceapi.FileWriteResult, error)
	Usage(ctx context.Context) (used, total int64, err error)
}

type volume interface {
	list(ctx context.Context, dir string, offset, limit int) (deviceapi.FileList, error)
	stat(ctx context.Context, p string) (deviceapi.FileInfo, error)
	mkdir(ctx context.Context, p string) (bool, error)
	move(ctx context.Context, from, to string, overwrite bool) error
	remove(ctx context.Context, p string, recursive bool) (int, error)
	read(ctx context.Context, p string, size int64) (deviceapi.FileReadInfo, io.ReadCloser, error)
	write(ctx context.Context, p string, size int64, body io.Reader) (deviceapi.FileWriteResult, error)
	usage(ctx context.Context) (Usage, error)
}

func (h *Handler) vol(id string) (volume, error) {
	if id == SharedID {
		if h.o.Shared == nil {
			return nil, &deviceapi.Error{Code: "not_found"}
		}
		return sharedVolume{h.o.Shared}, nil
	}
	return deviceVolume{h: h, id: id}, nil
}

type deviceVolume struct {
	h  *Handler
	id string
}

func (v deviceVolume) list(ctx context.Context, dir string, offset, limit int) (deviceapi.FileList, error) {
	var l deviceapi.FileList
	err := v.h.do(ctx, v.id, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		l, err = c.Files(ctx, dir, offset, limit)
		return err
	})
	return l, err
}

func (v deviceVolume) stat(ctx context.Context, p string) (deviceapi.FileInfo, error) {
	var fi deviceapi.FileInfo
	err := v.h.do(ctx, v.id, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		fi, err = c.StatFile(ctx, p)
		return err
	})
	return fi, err
}

func (v deviceVolume) mkdir(ctx context.Context, p string) (bool, error) {
	var created bool
	err := v.h.do(ctx, v.id, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		created, err = c.Mkdir(ctx, p)
		return err
	})
	return created, err
}

func (v deviceVolume) move(ctx context.Context, from, to string, overwrite bool) error {
	return v.h.do(ctx, v.id, func(ctx context.Context, c *deviceapi.Client) error { return c.MoveFile(ctx, from, to, overwrite) })
}

func (v deviceVolume) remove(ctx context.Context, p string, recursive bool) (int, error) {
	var n int
	err := v.h.do(ctx, v.id, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		n, err = c.DeleteFile(ctx, p, recursive)
		return err
	})
	return n, err
}

type connReader struct {
	io.Reader
	io.Closer
}

func (v deviceVolume) read(ctx context.Context, p string, size int64) (deviceapi.FileReadInfo, io.ReadCloser, error) {
	conn, err := v.h.open(ctx, v.id)
	if err != nil {
		return deviceapi.FileReadInfo{}, nil, err
	}
	info, body, err := deviceapi.ReadFile(ctx, conn, deviceapi.FileRead{Path: p, Size: size})
	if err != nil {
		_ = conn.Close()
		return deviceapi.FileReadInfo{}, nil, err
	}
	return info, connReader{body, conn}, nil
}

func (v deviceVolume) write(ctx context.Context, p string, size int64, body io.Reader) (deviceapi.FileWriteResult, error) {
	conn, err := v.h.open(ctx, v.id)
	if err != nil {
		return deviceapi.FileWriteResult{}, err
	}
	defer conn.Close()
	return deviceapi.WriteFile(ctx, conn, deviceapi.FileWrite{Path: p, Size: size}, body)
}

func (v deviceVolume) usage(ctx context.Context) (Usage, error) {
	var u Usage
	err := v.h.do(ctx, v.id, func(ctx context.Context, c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureStorage) {
			return nil
		}
		st, err := c.DeviceStorage(ctx)
		if err != nil {
			return err
		}
		u = Usage{Known: true, Used: st.DataBytes, Total: st.DataTotal}
		return nil
	})
	return u, err
}

type sharedVolume struct{ s Shared }

func (v sharedVolume) list(ctx context.Context, dir string, offset, limit int) (deviceapi.FileList, error) {
	return v.s.List(ctx, dir, offset, limit)
}

func (v sharedVolume) stat(ctx context.Context, p string) (deviceapi.FileInfo, error) {
	return v.s.Stat(ctx, p)
}

func (v sharedVolume) mkdir(ctx context.Context, p string) (bool, error) { return v.s.Mkdir(ctx, p) }

func (v sharedVolume) move(ctx context.Context, from, to string, overwrite bool) error {
	return v.s.Move(ctx, from, to, overwrite)
}

func (v sharedVolume) remove(ctx context.Context, p string, recursive bool) (int, error) {
	return v.s.Delete(ctx, p, recursive)
}

func (v sharedVolume) read(ctx context.Context, p string, size int64) (deviceapi.FileReadInfo, io.ReadCloser, error) {
	return v.s.Read(ctx, p, 0, size)
}

func (v sharedVolume) write(ctx context.Context, p string, size int64, body io.Reader) (deviceapi.FileWriteResult, error) {
	return v.s.Write(ctx, p, size, body)
}

func (v sharedVolume) usage(ctx context.Context) (Usage, error) {
	used, total, err := v.s.Usage(ctx)
	if err != nil {
		return Usage{}, err
	}
	return Usage{Known: true, Used: used, Total: total}, nil
}
