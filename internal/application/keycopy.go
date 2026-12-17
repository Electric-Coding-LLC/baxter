package application

import (
	"errors"
	"os"
	"path/filepath"

	"baxter/internal/recovery"
	"baxter/internal/storage"
)

// WithKeyCopy supplies an independently saved, wrapped master key for disaster
// recovery. A stale latest pointer may require an explicit retained snapshot.
func WithKeyCopy(store storage.ObjectStore, path string) (storage.ObjectStore, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return recoveryStore{store, data}, nil
}

type recoveryStore struct {
	storage.ObjectStore
	metadata []byte
}

func (s recoveryStore) GetObject(key string) ([]byte, error) {
	if key == recovery.MetadataObjectKey() {
		return s.metadata, nil
	}
	return s.ObjectStore.GetObject(key)
}
func (s recoveryStore) PutObject(string, []byte) error {
	return errors.New("offline recovery is read only")
}
func (s recoveryStore) DeleteObject(string) error { return errors.New("offline recovery is read only") }

func (r *Repository) SaveKeyCopy(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("absolute key copy path required")
	}
	if _, err := r.manifest(r.Latest); err != nil {
		return err
	}
	payload, err := r.Store.GetObject(recovery.MetadataObjectKey())
	if err != nil {
		return err
	}
	m, err := recovery.ReadMetadata(recoveryStore{r.Store, payload})
	if err != nil || !r.matches(m) || m.LatestSnapshotID != r.Latest {
		return errors.New("recovery metadata changed")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(payload); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
