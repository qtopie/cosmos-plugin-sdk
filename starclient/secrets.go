package starclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

const DefaultSecretStore = "cosmos-secrets"

// ErrSecretNotFound indicates the requested secret key does not exist.
var ErrSecretNotFound = errors.New("starclient: secret not found")

// SecretStore provides encrypted secret Load/Store operations decoupled from Dapr/Host specifics.
type SecretStore interface {
	Load(ctx context.Context, key string) (string, error)
	Store(ctx context.Context, key, val string) error
}

type daprWireSecretStore struct {
	storeName string
	transport http.RoundTripper
}

func (s *daprWireSecretStore) Load(ctx context.Context, key string) (string, error) {
	if key == "" {
		return "", fmt.Errorf("starclient: secret key cannot be empty")
	}
	reqURL := fmt.Sprintf("http://%s/v1.0/secrets/%s/%s", DaprVirtualHost, url.PathEscape(s.storeName), url.PathEscape(key))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := s.transport.RoundTrip(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNoContent {
		return "", ErrSecretNotFound
	}
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("starclient: secret load error (%d): %s", resp.StatusCode, string(b))
	}

	var payload map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", err
	}
	if v, ok := payload[key]; ok {
		return v, nil
	}
	if v, ok := payload["value"]; ok {
		return v, nil
	}
	return "", ErrSecretNotFound
}

func (s *daprWireSecretStore) Store(ctx context.Context, key, val string) error {
	if key == "" {
		return fmt.Errorf("starclient: secret key cannot be empty")
	}
	reqURL := fmt.Sprintf("http://%s/v1.0/secrets/%s/%s", DaprVirtualHost, url.PathEscape(s.storeName), url.PathEscape(key))
	body, err := json.Marshal(map[string]string{"value": val})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.transport.RoundTrip(req)
	if err != nil {
		return err
	}
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		return s.storeViaInvoke(ctx, key, val)
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("starclient: secret store error (%d): %s", resp.StatusCode, string(respBody))
	}
	return nil
}

func (s *daprWireSecretStore) storeViaInvoke(ctx context.Context, key, val string) error {
	invokeURL := fmt.Sprintf("http://%s/v1.0/invoke/cosmos-star/method/SetSecret", DaprVirtualHost)
	body, err := json.Marshal(map[string]any{
		"key":         key,
		"value":       val,
		"sensitivity": "S3",
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, invokeURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.transport.RoundTrip(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("starclient: secret invoke store error (%d): %s", resp.StatusCode, string(respBytes))
	}
	var respMap map[string]any
	if len(respBytes) > 0 && json.Unmarshal(respBytes, &respMap) == nil {
		if errStr, ok := respMap["error"].(string); ok && errStr != "" {
			return fmt.Errorf("starclient: secret invoke store error: %s", errStr)
		}
	}
	return nil
}
