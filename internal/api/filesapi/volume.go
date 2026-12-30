package filesapi

import (
	"context"
	"io"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

type connReader struct {
	io.Reader
	io.Closer
}

func (h *Handler) listFiles(ctx context.Context, dir string, offset, limit int) (deviceapi.FileList, error) {
	var l deviceapi.FileList
	err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		l, err = c.Files(ctx, dir, offset, limit)
		return err
	})
	return l, err
}

func (h *Handler) statFile(ctx context.Context, p string) (deviceapi.FileInfo, error) {
	var fi deviceapi.FileInfo
	err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		fi, err = c.StatFile(ctx, p)
		return err
	})
	return fi, err
}

func (h *Handler) mkdir(ctx context.Context, p string) (bool, error) {
	var created bool
	err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		created, err = c.Mkdir(ctx, p)
		return err
	})
	return created, err
}

func (h *Handler) moveFile(ctx context.Context, from, to string, overwrite bool) error {
	if h.o.Saved != nil {
		h.o.Saved.Ours(profileOf(ctx), to, -1)
	}
	err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error { return c.MoveFile(ctx, from, to, overwrite) })
	if err == nil && h.o.Saved != nil {
		if err := h.o.Saved.Moved(context.WithoutCancel(ctx), profileOf(ctx), from, to); err != nil {
			h.o.Log.Warn("a moved file lost the app that saved it", "err", err)
		}
	}
	return err
}

func (h *Handler) removeFile(ctx context.Context, p string, recursive bool) (int, error) {
	var n int
	err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
		var err error
		n, err = c.DeleteFile(ctx, p, recursive)
		return err
	})
	switch {
	case err == nil && n > 0:
		h.forget(ctx, p)
	case err == nil || deviceapi.Code(err) == "not_found":
		h.gone(ctx, p)
	}
	return n, err
}

func (h *Handler) readFile(ctx context.Context, p string, size int64) (deviceapi.FileReadInfo, io.ReadCloser, error) {
	return h.readPart(ctx, p, 0, size)
}

func (h *Handler) readPart(ctx context.Context, p string, offset, size int64) (deviceapi.FileReadInfo, io.ReadCloser, error) {
	conn, err := h.open(ctx)
	if err != nil {
		return deviceapi.FileReadInfo{}, nil, err
	}
	info, body, err := deviceapi.ReadFile(ctx, conn, deviceapi.FileRead{User: profileOf(ctx), Path: p, Offset: offset, Size: size})
	if err != nil {
		_ = conn.Close()
		return deviceapi.FileReadInfo{}, nil, err
	}
	return info, connReader{body, conn}, nil
}

func (h *Handler) writeFile(ctx context.Context, p string, size int64, was *deviceapi.FileExpect, body io.Reader) (deviceapi.FileWriteResult, error) {
	conn, err := h.open(ctx)
	if err != nil {
		return deviceapi.FileWriteResult{}, err
	}
	defer conn.Close()
	if h.o.Saved != nil {
		h.o.Saved.Ours(profileOf(ctx), p, size)
	}
	res, err := deviceapi.WriteFile(ctx, conn, deviceapi.FileWrite{Path: p, Size: size, Expect: was}, body)
	if err == nil && was == nil {
		h.forget(ctx, p)
	}
	return res, err
}

func (h *Handler) usage(ctx context.Context) (Usage, error) {
	var u Usage
	err := h.do(ctx, func(ctx context.Context, c *deviceapi.Client) error {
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
