package starclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestWireLockStore_TryLockAndUnlock(t *testing.T) {
	var seenPaths []string
	var seenTryReq daprTryLockReq

	rt := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		seenPaths = append(seenPaths, req.URL.Path)
		body, _ := io.ReadAll(req.Body)
		if strings.HasPrefix(req.URL.Path, "/v1.0-alpha1/lock/") {
			if err := json.Unmarshal(body, &seenTryReq); err != nil {
				t.Fatalf("unmarshal try lock req: %v", err)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"success":true}`)),
				Header:     make(http.Header),
			}, nil
		}
		if strings.HasPrefix(req.URL.Path, "/v1.0-alpha1/unlock/") {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"status":0}`)),
				Header:     make(http.Header),
			}, nil
		}
		t.Fatalf("unexpected path: %s", req.URL.Path)
		return nil, nil
	})

	client := NewClient(WithTransport(rt))
	locks := client.Locks()

	ok, err := locks.TryLock(context.Background(), "wxbot:acc1", "node-a", 45*time.Second)
	if err != nil || !ok {
		t.Fatalf("TryLock() = (%v, %v), want (true, nil)", ok, err)
	}
	if seenTryReq.ResourceID != "wxbot:acc1" || seenTryReq.LockOwner != "node-a" || seenTryReq.ExpiryInSeconds != 45 {
		t.Fatalf("unexpected wire request: %+v", seenTryReq)
	}

	if err := locks.Unlock(context.Background(), "wxbot:acc1", "node-a"); err != nil {
		t.Fatalf("Unlock() error = %v", err)
	}

	if len(seenPaths) != 2 || seenPaths[0] != "/v1.0-alpha1/lock/cosmos-lock" || seenPaths[1] != "/v1.0-alpha1/unlock/cosmos-lock" {
		t.Fatalf("unexpected paths: %v", seenPaths)
	}
}

func TestMockLockStore_ContentionRenewalAndUnlock(t *testing.T) {
	m := NewMockClient()
	locks := m.Locks()
	ctx := context.Background()

	ok, err := locks.TryLock(ctx, "wxbot:acc1", "node-a", 2*time.Second)
	if err != nil || !ok {
		t.Fatalf("node-a initial TryLock = (%v, %v)", ok, err)
	}

	// Competing owner fails while lock is active.
	ok2, err := locks.TryLock(ctx, "wxbot:acc1", "node-b", 2*time.Second)
	if err != nil || ok2 {
		t.Fatalf("node-b competing TryLock = (%v, %v), want (false, nil)", ok2, err)
	}

	// Same owner can renew.
	okRenew, err := locks.TryLock(ctx, "wxbot:acc1", "node-a", 2*time.Second)
	if err != nil || !okRenew {
		t.Fatalf("node-a renew TryLock = (%v, %v), want (true, nil)", okRenew, err)
	}

	// Unlock by wrong owner does not release lock.
	if err := locks.Unlock(ctx, "wxbot:acc1", "node-b"); err != nil {
		t.Fatalf("wrong owner Unlock error = %v", err)
	}
	ok3, err := locks.TryLock(ctx, "wxbot:acc1", "node-b", 2*time.Second)
	if err != nil || ok3 {
		t.Fatalf("node-b after wrong Unlock = (%v, %v), want (false, nil)", ok3, err)
	}

	// Unlock by owner allows node-b to acquire.
	if err := locks.Unlock(ctx, "wxbot:acc1", "node-a"); err != nil {
		t.Fatalf("owner Unlock error = %v", err)
	}
	ok4, err := locks.TryLock(ctx, "wxbot:acc1", "node-b", 2*time.Second)
	if err != nil || !ok4 {
		t.Fatalf("node-b after owner Unlock = (%v, %v), want (true, nil)", ok4, err)
	}
}
