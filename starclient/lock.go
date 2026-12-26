package starclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// LockStore provides distributed mutual exclusion backed by Dapr Lock API (v1.0-alpha1).
type LockStore interface {
	// TryLock attempts to acquire or renew a lease lock on resourceID for lockOwner.
	TryLock(ctx context.Context, resourceID, lockOwner string, ttl time.Duration) (bool, error)

	// Unlock releases the lock on resourceID if held by lockOwner.
	Unlock(ctx context.Context, resourceID, lockOwner string) error
}

type daprWireLockStore struct {
	storeName string
	transport http.RoundTripper
}

type daprTryLockReq struct {
	ResourceID      string `json:"resourceId"`
	LockOwner       string `json:"lockOwner"`
	ExpiryInSeconds int32  `json:"expiryInSeconds"`
}

type daprTryLockResp struct {
	Success bool `json:"success"`
}

type daprUnlockReq struct {
	ResourceID string `json:"resourceId"`
	LockOwner  string `json:"lockOwner"`
}

type daprUnlockResp struct {
	Status int32 `json:"status"`
}

func (s *daprWireLockStore) TryLock(ctx context.Context, resourceID, lockOwner string, ttl time.Duration) (bool, error) {
	if resourceID == "" || lockOwner == "" {
		return false, fmt.Errorf("starclient: resourceID and lockOwner are required")
	}
	expirySec := int32(ttl.Seconds())
	if expirySec <= 0 {
		expirySec = 30
	}

	payload, err := json.Marshal(daprTryLockReq{
		ResourceID:      resourceID,
		LockOwner:       lockOwner,
		ExpiryInSeconds: expirySec,
	})
	if err != nil {
		return false, fmt.Errorf("starclient: marshal lock request: %w", err)
	}

	reqURL := fmt.Sprintf("http://%s/v1.0-alpha1/lock/%s", DaprVirtualHost, url.PathEscape(s.storeName))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(payload))
	if err != nil {
		return false, fmt.Errorf("starclient: create lock request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.transport.RoundTrip(req)
	if err != nil {
		return false, fmt.Errorf("starclient: execute lock request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, fmt.Errorf("starclient: read lock response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, fmt.Errorf("starclient: try lock failed with HTTP %d: %s", resp.StatusCode, string(body))
	}

	var out daprTryLockResp
	if err := json.Unmarshal(body, &out); err != nil {
		return false, fmt.Errorf("starclient: decode lock response: %w", err)
	}
	return out.Success, nil
}

func (s *daprWireLockStore) Unlock(ctx context.Context, resourceID, lockOwner string) error {
	if resourceID == "" || lockOwner == "" {
		return fmt.Errorf("starclient: resourceID and lockOwner are required")
	}

	payload, err := json.Marshal(daprUnlockReq{
		ResourceID: resourceID,
		LockOwner:  lockOwner,
	})
	if err != nil {
		return fmt.Errorf("starclient: marshal unlock request: %w", err)
	}

	reqURL := fmt.Sprintf("http://%s/v1.0-alpha1/unlock/%s", DaprVirtualHost, url.PathEscape(s.storeName))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("starclient: create unlock request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.transport.RoundTrip(req)
	if err != nil {
		return fmt.Errorf("starclient: execute unlock request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("starclient: read unlock response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("starclient: unlock failed with HTTP %d: %s", resp.StatusCode, string(body))
	}

	var out daprUnlockResp
	if err := json.Unmarshal(body, &out); err != nil {
		return fmt.Errorf("starclient: decode unlock response: %w", err)
	}
	// Dapr UnlockResponse status: 0=SUCCESS, 1=LOCK_DOES_NOT_EXIST, 2=LOCK_BELONGS_TO_OTHERS, 3=INTERNAL_ERROR.
	if out.Status == 3 {
		return fmt.Errorf("starclient: unlock internal error")
	}
	return nil
}
