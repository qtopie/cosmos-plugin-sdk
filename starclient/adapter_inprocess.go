package starclient

import (
	"context"
	"fmt"
)

// RawStore abstracts direct in-process key-value storage.
// Both db.Store and CosmosTransactionalStateStore can be seamlessly adapted.
type RawStore interface {
	GetRaw(ctx context.Context, key string) ([]byte, string, error)
	SetRaw(ctx context.Context, key string, data []byte, ttlSeconds int, etag string) error
	DeleteRaw(ctx context.Context, key string, etag string) error
}

type inProcessStore struct {
	store RawStore
}

// NewInProcessStore creates a StateStore directly backed by an in-memory RawStore.
func NewInProcessStore(raw RawStore) StateStore {
	return &inProcessStore{store: raw}
}

func (s *inProcessStore) Get(ctx context.Context, key string) ([]byte, string, error) {
	if s.store == nil {
		return nil, "", fmt.Errorf("starclient: in-process store not configured")
	}
	return s.store.GetRaw(ctx, key)
}

func (s *inProcessStore) Set(ctx context.Context, key string, data []byte, opts ...SetOption) error {
	if s.store == nil {
		return fmt.Errorf("starclient: in-process store not configured")
	}
	options := SetOptions{}
	for _, o := range opts {
		o(&options)
	}

	ttlSec := int(options.TTL.Seconds())
	return s.store.SetRaw(ctx, key, data, ttlSec, options.ETag)
}

func (s *inProcessStore) Delete(ctx context.Context, key string, opts ...DeleteOption) error {
	if s.store == nil {
		return fmt.Errorf("starclient: in-process store not configured")
	}
	options := DeleteOptions{}
	for _, o := range opts {
		o(&options)
	}
	return s.store.DeleteRaw(ctx, key, options.ETag)
}
