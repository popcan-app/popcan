package files

import (
	"context"
	"io"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

type Options struct {
	Gate objects.Gate
	Now  func() time.Time
}

type service struct{}

func New(Options) objects.FileService { return service{} }

func (service) Files(context.Context, string, objects.BucketFilesAsk) (objects.BucketFiles, error) {
	return objects.BucketFiles{}, objects.ErrNotBuilt
}

func (service) Count(context.Context, string, objects.BucketNames) (objects.BucketCount, error) {
	return objects.BucketCount{}, objects.ErrNotBuilt
}

func (service) Open(context.Context, string, string, bool) (io.ReadCloser, objects.Object, error) {
	return nil, objects.Object{}, objects.ErrNotBuilt
}

func (service) Put(context.Context, string, objects.BucketUploadStart, []byte) (objects.BucketFile, error) {
	return objects.BucketFile{}, objects.ErrNotBuilt
}

func (service) Delete(context.Context, string, objects.BucketDelete) (objects.BucketDeleted, error) {
	return objects.BucketDeleted{}, objects.ErrNotBuilt
}

func (service) StartUpload(context.Context, string, objects.BucketUploadStart) (objects.BucketUpload, error) {
	return objects.BucketUpload{}, objects.ErrNotBuilt
}

func (service) Uploading(context.Context, string, string) (objects.BucketUpload, error) {
	return objects.BucketUpload{}, objects.ErrNotBuilt
}

func (service) PutPart(context.Context, string, string, int64, []byte) (objects.BucketUpload, error) {
	return objects.BucketUpload{}, objects.ErrNotBuilt
}

func (service) FinishUpload(context.Context, string, string) (objects.BucketFile, error) {
	return objects.BucketFile{}, objects.ErrNotBuilt
}
func (service) StopUpload(context.Context, string, string) error { return objects.ErrNotBuilt }
