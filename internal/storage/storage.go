package storage

type ObjectStore interface {
	PutObject(key string, data []byte) error
	GetObject(key string) ([]byte, error)
	DeleteObject(key string) error
	ListKeys() ([]string, error)
}

type PrefixKeyLister interface {
	ListKeysWithPrefix(prefix string) ([]string, error)
}

// ObjectCreator publishes an object only if the destination does not exist.
type ObjectCreator interface {
	CreateObject(key string, data []byte) error
}
