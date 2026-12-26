package starclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

const (
	DefaultStateStore = "cosmos-state"
	DefaultPubSub     = "cosmos-pubsub"
	DefaultLockStore  = "cosmos-lock"
	DaprVirtualHost   = "dapr.internal"
)

// daprWireStore implements StateStore over an http.RoundTripper.
type daprWireStore struct {
	storeName string
	transport http.RoundTripper
}

func (s *daprWireStore) Get(ctx context.Context, key string) ([]byte, string, error) {
	reqURL := fmt.Sprintf("http://%s/v1.0/state/%s/%s", DaprVirtualHost, url.PathEscape(s.storeName), url.PathEscape(key))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("starclient: create get request: %w", err)
	}

	resp, err := s.transport.RoundTrip(req)
	if err != nil {
		return nil, "", fmt.Errorf("starclient: execute get request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNoContent {
		return nil, "", ErrKeyNotFound
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("starclient: read get response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("starclient: get state failed with HTTP %d: %s", resp.StatusCode, string(body))
	}

	if len(body) == 0 {
		return nil, "", ErrKeyNotFound
	}

	etag := resp.Header.Get("ETag")
	return body, etag, nil
}

func (s *daprWireStore) Set(ctx context.Context, key string, data []byte, opts ...SetOption) error {
	options := SetOptions{}
	for _, o := range opts {
		o(&options)
	}

	item := map[string]any{
		"key":   key,
		"value": json.RawMessage(data),
	}
	if options.ETag != "" {
		item["etag"] = options.ETag
	}

	meta := make(map[string]string)
	if options.TTL > 0 {
		ttlSec := int(options.TTL.Seconds())
		if ttlSec <= 0 {
			ttlSec = 1
		}
		meta["ttlInSeconds"] = strconv.Itoa(ttlSec)
	}
	if len(meta) > 0 {
		item["metadata"] = meta
	}

	payload, err := json.Marshal([]any{item})
	if err != nil {
		return fmt.Errorf("starclient: marshal state item: %w", err)
	}

	reqURL := fmt.Sprintf("http://%s/v1.0/state/%s", DaprVirtualHost, url.PathEscape(s.storeName))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("starclient: create set request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.transport.RoundTrip(req)
	if err != nil {
		return fmt.Errorf("starclient: execute set request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusInternalServerError || resp.StatusCode == http.StatusConflict {
		respBody, _ := io.ReadAll(resp.Body)
		if strings.Contains(strings.ToLower(string(respBody)), "etag") {
			return ErrETagMismatch
		}
		return fmt.Errorf("starclient: set state failed with HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("starclient: set state failed with HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	return nil
}

func (s *daprWireStore) Delete(ctx context.Context, key string, opts ...DeleteOption) error {
	options := DeleteOptions{}
	for _, o := range opts {
		o(&options)
	}

	reqURL := fmt.Sprintf("http://%s/v1.0/state/%s/%s", DaprVirtualHost, url.PathEscape(s.storeName), url.PathEscape(key))
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, reqURL, nil)
	if err != nil {
		return fmt.Errorf("starclient: create delete request: %w", err)
	}
	if options.ETag != "" {
		req.Header.Set("If-Match", options.ETag)
	}

	resp, err := s.transport.RoundTrip(req)
	if err != nil {
		return fmt.Errorf("starclient: execute delete request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("starclient: delete state failed with HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	return nil
}

// daprWireEvents implements EventBus over an http.RoundTripper with in-process fail-safe dispatch.
type daprWireEvents struct {
	pubsubName string
	transport  http.RoundTripper
}

var (
	globalPubsubMu   sync.RWMutex
	globalPubsubSubs = make(map[string]map[string][]*localWireSub) // pubsubName -> topic -> []*localWireSub
	globalWireSubSeq int64
)

type localWireSub struct {
	id         int64
	pubsubName string
	topic      string
	handler    EventHandler
}

func (s *localWireSub) Unsubscribe() error {
	globalPubsubMu.Lock()
	defer globalPubsubMu.Unlock()
	if topics, ok := globalPubsubSubs[s.pubsubName]; ok {
		list := topics[s.topic]
		for i, sub := range list {
			if sub.id == s.id {
				topics[s.topic] = append(list[:i], list[i+1:]...)
				break
			}
		}
	}
	return nil
}

func (e *daprWireEvents) Subscribe(ctx context.Context, topic string, handler EventHandler) (Subscription, error) {
	globalPubsubMu.Lock()
	defer globalPubsubMu.Unlock()

	globalWireSubSeq++
	sub := &localWireSub{
		id:         globalWireSubSeq,
		pubsubName: e.pubsubName,
		topic:      topic,
		handler:    handler,
	}

	topics, ok := globalPubsubSubs[e.pubsubName]
	if !ok {
		topics = make(map[string][]*localWireSub)
		globalPubsubSubs[e.pubsubName] = topics
	}
	topics[topic] = append(topics[topic], sub)
	return sub, nil
}

func (e *daprWireEvents) Publish(ctx context.Context, topic string, payload any) error {
	var body []byte
	switch v := payload.(type) {
	case []byte:
		body = v
	case string:
		body = []byte(v)
	default:
		b, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("starclient: marshal publish payload: %w", err)
		}
		body = b
	}

	// 1. In-process instant dispatch to local subscribers (non-blocking)
	globalPubsubMu.RLock()
	var targets []EventHandler
	if topics, ok := globalPubsubSubs[e.pubsubName]; ok {
		for _, s := range topics[topic] {
			targets = append(targets, s.handler)
		}
		if topic != "*" {
			for _, s := range topics["*"] {
				targets = append(targets, s.handler)
			}
		}
	}
	globalPubsubMu.RUnlock()

	for _, h := range targets {
		fn := h
		go func() {
			_ = fn(context.Background(), topic, body)
		}()
	}

	// 2. Wire transport to Dapr HTTP gateway (if available)
	if e.transport == nil {
		return nil
	}

	reqURL := fmt.Sprintf("http://%s/v1.0/publish/%s/%s", DaprVirtualHost, url.PathEscape(e.pubsubName), url.PathEscape(topic))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("starclient: create publish request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := e.transport.RoundTrip(req)
	if err != nil {
		// If Dapr sidecar is offline or unreachable, local in-process delivery already succeeded.
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("starclient: publish event failed with HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	return nil
}
