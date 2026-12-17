package recovery

import (
	"errors"
	"fmt"
	"strings"

	"baxter/internal/storage"
)

type ResolveKeySetOptions struct {
	Store               storage.ObjectStore
	BackupSetID         string
	Passphrase          string
	ReadOrCreateKDFSalt func() ([]byte, error)
	AllowLegacyFallback bool
	// Only backup may create keys. The caller must verify either a new
	// destination or readable legacy data before any salt or key is created.
	ValidateKeyCreation func(*Metadata) error
}

func ResolveKeySet(opts ResolveKeySetOptions) (KeySet, error) {
	if strings.TrimSpace(opts.Passphrase) == "" {
		return KeySet{}, errors.New("passphrase is required")
	}

	metadata, err := ReadMetadata(opts.Store)
	switch {
	case err == nil:
		expected := strings.TrimSpace(opts.BackupSetID)
		if expected != "" && strings.TrimSpace(metadata.BackupSetID) != expected {
			return KeySet{}, fmt.Errorf("recovery metadata backup set mismatch: got %q want %q", metadata.BackupSetID, expected)
		}
		if metadata.HasWrappedMasterKey() || opts.ValidateKeyCreation == nil {
			return KeySetFromMetadata(metadata, opts.Passphrase)
		}
		if err := opts.ValidateKeyCreation(&metadata); err != nil {
			return KeySet{}, err
		}
		salt, err := metadata.KDFSalt()
		if err != nil {
			return KeySet{}, err
		}
		return NewWrappedKeySet(opts.Passphrase, salt)
	case !errors.Is(err, ErrMetadataNotFound):
		return KeySet{}, fmt.Errorf("read recovery metadata: %w", err)
	}

	if opts.ValidateKeyCreation != nil {
		if err := opts.ValidateKeyCreation(nil); err != nil {
			return KeySet{}, err
		}
	} else if !opts.AllowLegacyFallback {
		return KeySet{}, fmt.Errorf("%w for existing backup set", ErrMetadataNotFound)
	}
	if opts.ReadOrCreateKDFSalt == nil {
		return KeySet{}, errors.New("kdf salt resolver is required")
	}
	salt, err := opts.ReadOrCreateKDFSalt()
	if err != nil {
		return KeySet{}, err
	}
	if opts.ValidateKeyCreation != nil {
		return NewWrappedKeySet(opts.Passphrase, salt)
	}
	return LegacyKeySet(opts.Passphrase, salt)
}
