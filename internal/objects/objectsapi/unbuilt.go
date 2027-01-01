package objectsapi

import (
	"context"
	"io"

	"github.com/popcan-app/popcan/internal/objects"
)

type unbuilt struct{}

func (unbuilt) Page(context.Context) (objects.StoragesPage, error) {
	return objects.StoragesPage{}, objects.ErrNotBuilt
}

func (unbuilt) Card(context.Context, string) (objects.StorageCard, error) {
	return objects.StorageCard{}, objects.ErrNotBuilt
}

func (unbuilt) Try(context.Context, objects.StorageAsk) (objects.StorageTry, error) {
	return objects.StorageTry{}, objects.ErrNotBuilt
}

func (unbuilt) Tried(context.Context, string) (objects.StorageTry, error) {
	return objects.StorageTry{}, objects.ErrNotBuilt
}

func (unbuilt) StopTry(context.Context, string) (objects.StorageTry, error) {
	return objects.StorageTry{}, objects.ErrNotBuilt
}

func (unbuilt) Add(context.Context, objects.StorageAdd) (objects.StorageCard, error) {
	return objects.StorageCard{}, objects.ErrNotBuilt
}

func (unbuilt) Change(context.Context, string, objects.StorageChange) (objects.StorageCard, error) {
	return objects.StorageCard{}, objects.ErrNotBuilt
}
func (unbuilt) RemoveStorage(context.Context, string) error { return objects.ErrNotBuilt }
func (unbuilt) MoveStorage(context.Context, string, objects.StorageTo) (objects.StorageCard, error) {
	return objects.StorageCard{}, objects.ErrNotBuilt
}

func (unbuilt) Cards(context.Context) ([]objects.BucketCard, error) { return nil, objects.ErrNotBuilt }

func (unbuilt) Detail(context.Context, string) (objects.BucketDetail, error) {
	return objects.BucketDetail{}, objects.ErrNotBuilt
}

func (unbuilt) ChangeBucket(context.Context, string, objects.BucketChange) (objects.BucketDetail, error) {
	return objects.BucketDetail{}, objects.ErrNotBuilt
}
func (unbuilt) RemoveBucket(context.Context, string) error { return objects.ErrNotBuilt }
func (unbuilt) Files(context.Context, string, objects.BucketFilesAsk) (objects.BucketFiles, error) {
	return objects.BucketFiles{}, objects.ErrNotBuilt
}

func (unbuilt) Count(context.Context, string, objects.BucketNames) (objects.BucketCount, error) {
	return objects.BucketCount{}, objects.ErrNotBuilt
}

func (unbuilt) Open(context.Context, string, string, bool) (io.ReadCloser, objects.Object, error) {
	return nil, objects.Object{}, objects.ErrNotBuilt
}

func (unbuilt) Put(context.Context, string, objects.BucketUploadStart, []byte) (objects.BucketFile, error) {
	return objects.BucketFile{}, objects.ErrNotBuilt
}

func (unbuilt) Delete(context.Context, string, objects.BucketDelete) (objects.BucketDeleted, error) {
	return objects.BucketDeleted{}, objects.ErrNotBuilt
}

func (unbuilt) StartUpload(context.Context, string, objects.BucketUploadStart) (objects.BucketUpload, error) {
	return objects.BucketUpload{}, objects.ErrNotBuilt
}

func (unbuilt) Uploading(context.Context, string, string) (objects.BucketUpload, error) {
	return objects.BucketUpload{}, objects.ErrNotBuilt
}

func (unbuilt) PutPart(context.Context, string, string, int64, []byte) (objects.BucketUpload, error) {
	return objects.BucketUpload{}, objects.ErrNotBuilt
}

func (unbuilt) FinishUpload(context.Context, string, string) (objects.BucketFile, error) {
	return objects.BucketFile{}, objects.ErrNotBuilt
}
func (unbuilt) StopUpload(context.Context, string, string) error { return objects.ErrNotBuilt }
func (unbuilt) Look(context.Context, string, string) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (unbuilt) Start(context.Context, string, string) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (unbuilt) Get(context.Context, string) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (unbuilt) Pause(context.Context, string, bool) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (unbuilt) Now(context.Context, string) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (unbuilt) Stop(context.Context, string) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (unbuilt) LookBack(context.Context, string) (objects.BucketMoveBack, error) {
	return objects.BucketMoveBack{}, objects.ErrNotBuilt
}
func (unbuilt) Lost(context.Context, string, io.Writer) error { return objects.ErrNotBuilt }
func (unbuilt) Back(context.Context, string, bool) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}

func (unbuilt) Clean(context.Context, string, string, bool) (objects.BucketMove, error) {
	return objects.BucketMove{}, objects.ErrNotBuilt
}
