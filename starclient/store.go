package starclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"time"
)

var (
	ErrKeyNotFound   = errors.New("starclient: state key not found")
	ErrETagMismatch  = errors.New("starclient: state etag mismatch (optimistic lock conflict)")
	ErrMaxCASRetries = errors.New("starclient: state update exceeded maximum CAS retries")
)

// StateStore provides Key-Value state management decoupled from Dapr specifics.
type StateStore interface {
	// Get retrieves raw data and ETag for the given key.
	Get(ctx context.Context, key string) ([]byte, string, error)

	// Set saves data for the given key with optional TTL and ETag.
	Set(ctx context.Context, key string, data []byte, opts ...SetOption) error

	// Delete deletes the key with optional ETag match.
	Delete(ctx context.Context, key string, opts ...DeleteOption) error
}

// SetOptions holds state mutation options.
type SetOptions struct {
	TTL  time.Duration
	ETag string
}

type SetOption func(*SetOptions)

func WithTTL(d time.Duration) SetOption {
	return func(o *SetOptions) { o.TTL = d }
}

func WithETag(etag string) SetOption {
	return func(o *SetOptions) { o.ETag = etag }
}

// DeleteOptions holds state deletion options.
type DeleteOptions struct {
	ETag string
}

type DeleteOption func(*DeleteOptions)

func WithDeleteETag(etag string) DeleteOption {
	return func(o *DeleteOptions) { o.ETag = etag }
}

// TypedState provides a strongly typed generic wrapper around StateStore.
type TypedState[T any] struct {
	store StateStore
	key   string
}

// NewTypedState creates a strongly-typed generic state handle.
func NewTypedState[T any](client Client, storeName, key string) *TypedState[T] {
	return &TypedState[T]{
		store: client.Store(storeName),
		key:   key,
	}
}

// Get reads and unmarshals the state into T, returning the current ETag.
func (s *TypedState[T]) Get(ctx context.Context) (*T, string, error) {
	data, etag, err := s.store.Get(ctx, s.key)
	if err != nil {
		return nil, "", err
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, "", fmt.Errorf("star: unmarshal state for key %q: %w", s.key, err)
	}
	return &out, etag, nil
}

// Save marshals and writes the state with optional TTL / ETag options.
func (s *TypedState[T]) Save(ctx context.Context, val *T, opts ...SetOption) error {
	data, err := json.Marshal(val)
	if err != nil {
		return fmt.Errorf("star: marshal state for key %q: %w", s.key, err)
	}
	return s.store.Set(ctx, s.key, data, opts...)
}

// Update executes an atomic in-place mutation using Compare-And-Swap (CAS) with ETag retry.
// If the key does not exist yet, mutateFn is called with a zero-value *T.
func (s *TypedState[T]) Update(ctx context.Context, mutateFn func(val *T) error) error {
	const maxRetries = 5
	for attempt := 0; attempt < maxRetries; attempt++ {
		cur, etag, err := s.Get(ctx)
		if err != nil {
			if errors.Is(err, ErrKeyNotFound) {
				var zero T
				cur = &zero
				etag = ""
			} else {
				return err
			}
		}

		if err := mutateFn(cur); err != nil {
			return err
		}

		opts := []SetOption{}
		if etag != "" {
			opts = append(opts, WithETag(etag))
		}

		saveErr := s.Save(ctx, cur, opts...)
		if saveErr == nil {
			return nil
		}

		if errors.Is(saveErr, ErrETagMismatch) {
			// Exponential backoff with jitter
			backoff := time.Duration(10+rand.Intn(20)) * time.Millisecond * time.Duration(1<<attempt)
			select {
			case <-time.After(backoff):
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}

		return saveErr
	}

	return ErrMaxCASRetries
}
