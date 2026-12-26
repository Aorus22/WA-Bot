package storage

import (
	"context"
	"io"
	"net/http"
)

// StorageRepository is how WA-Bot reads and writes media. Paths are object keys
// ("history/chat/a.jpg"), not filesystem locations.
type StorageRepository interface {
	Save(ctx context.Context, path string, reader io.Reader) (string, error)
	Get(ctx context.Context, path string) (io.ReadCloser, error)
	Delete(ctx context.Context, path string) error
	Exists(path string) bool
	ServeMedia(w http.ResponseWriter, r *http.Request, path string)

	WorkFile(ctx context.Context, path string) (string, error)
	WorkDir(ctx context.Context, path string) (string, error)
	WorkRoot() string
	WorkSync(ctx context.Context, path string) error
	WorkFlush(ctx context.Context) error
	WorkTemp(prefix string) (dir string, cleanup func(), err error)
}

// MediaSizer is a media storage that can report its allocated SQLite size.
type MediaSizer interface {
	MediaSize(ctx context.Context) (size int64, ok bool, err error)
}
