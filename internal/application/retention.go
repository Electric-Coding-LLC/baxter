package application

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"baxter/internal/backup"
	"baxter/internal/recovery"
)

func snapshotIDs(keys []string) ([]string, error) {
	var ids []string
	for _, key := range keys {
		if !strings.HasPrefix(key, backup.RemoteSnapshotManifestKeyPrefix()) {
			continue
		}
		id, ok := backup.RemoteSnapshotManifestIDFromObjectKey(key)
		expected, err := backup.RemoteSnapshotManifestObjectKey(id)
		if !ok || err != nil || expected != key {
			return nil, errors.New("invalid snapshot key")
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	return ids, nil
}

func (r *Repository) List() ([]string, error) {
	keys, err := r.Store.ListKeys()
	if err != nil {
		return nil, err
	}
	return snapshotIDs(keys)
}

type Plan struct{ Snapshots, Objects []string }

// Prune applies only to a dedicated single-writer application repository.
// Remove expired manifests before their last referenced objects. Interruptions
// can leave unreferenced ciphertext, never a retained point without its data.
func (r *Repository) Prune(retain int, apply bool) (Plan, error) {
	var plan Plan
	if retain < 2 {
		return plan, errors.New("set remote_snapshots to at least two to enable pruning")
	}
	keys, err := r.Store.ListKeys()
	if err != nil {
		return plan, err
	}
	ids, err := snapshotIDs(keys)
	if err != nil {
		return plan, err
	}
	if len(ids) == 0 || ids[0] != r.Latest {
		return plan, errors.New("latest pointer disagrees with snapshot inventory")
	}
	if len(ids) <= retain {
		return plan, nil
	}
	present := map[string]bool{}
	for _, key := range keys {
		present[key] = true
	}
	kept := map[string]bool{}
	expired := map[string]bool{}
	var owner string
	for i, id := range ids {
		m, err := r.manifest(id)
		if err != nil {
			return Plan{}, fmt.Errorf("refusing retention: %w", err)
		}
		if i == 0 {
			owner = m.ApplicationID
		}
		if m.ApplicationID != owner {
			return Plan{}, errors.New("mixed workspaces in repository")
		}
		if i >= retain {
			plan.Snapshots = append(plan.Snapshots, id)
		}
		for _, e := range m.Entries {
			if !present[e.ObjectKey] {
				return Plan{}, errors.New("snapshot references missing object")
			}
			if i < retain {
				kept[e.ObjectKey] = true
			} else {
				expired[e.ObjectKey] = true
			}
		}
	}
	for k := range expired {
		if !kept[k] {
			plan.Objects = append(plan.Objects, k)
		}
	}
	slices.Sort(plan.Objects)
	if !apply {
		return plan, nil
	}
	if err := r.Verify(r.Latest); err != nil {
		return Plan{}, err
	}
	current, err := r.Store.ListKeys()
	if err != nil {
		return Plan{}, err
	}
	slices.Sort(keys)
	slices.Sort(current)
	meta, err := recovery.ReadMetadata(r.Store)
	if err != nil || !r.matches(meta) || meta.LatestSnapshotID != r.Latest || !slices.Equal(keys, current) {
		return Plan{}, errors.New("repository changed during retention")
	}
	for _, id := range plan.Snapshots {
		key, err := backup.RemoteSnapshotManifestObjectKey(id)
		if err != nil {
			return Plan{}, err
		}
		if err := r.Store.DeleteObject(key); err != nil {
			return Plan{}, err
		}
	}
	for _, key := range plan.Objects {
		if err := r.Store.DeleteObject(key); err != nil {
			return Plan{}, err
		}
	}
	return plan, nil
}
