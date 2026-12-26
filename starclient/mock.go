package starclient

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type mockLockEntry struct {
	owner     string
	expiresAt time.Time
}

// MockClient provides an in-memory, zero-dependency mock for tests.
type MockClient struct {
	mu            sync.RWMutex
	data          map[string]map[string]mockItem        // storeName -> key -> mockItem
	secrets       map[string]map[string]string          // storeName -> key -> secret
	locks         map[string]map[string]mockLockEntry   // storeName -> resourceID -> mockLockEntry
	events        map[string]map[string][]any           // pubsubName -> topic -> payloads
	subscribers   map[string]map[string][]*mockSubEntry // pubsubName -> topic -> subscribers
	nextSubID     int64
	localHandlers map[string]LocalHandler
	roundTripFunc func(req *http.Request) (*http.Response, error)
}

type mockSubEntry struct {
	id      int64
	handler EventHandler
}

type mockSubscription struct {
	client     *MockClient
	pubsubName string
	topic      string
	id         int64
}

func (s *mockSubscription) Unsubscribe() error {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	if topics, ok := s.client.subscribers[s.pubsubName]; ok {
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

type mockItem struct {
	value []byte
	etag  string
}

func NewMockClient() *MockClient {
	return &MockClient{
		data:          make(map[string]map[string]mockItem),
		secrets:       make(map[string]map[string]string),
		locks:         make(map[string]map[string]mockLockEntry),
		events:        make(map[string]map[string][]any),
		subscribers:   make(map[string]map[string][]*mockSubEntry),
		localHandlers: make(map[string]LocalHandler),
	}
}

func (m *MockClient) Store(storeName ...string) StateStore {
	name := DefaultStateStore
	if len(storeName) > 0 && storeName[0] != "" {
		name = storeName[0]
	}
	return &mockStore{
		client:    m,
		storeName: name,
	}
}

func (m *MockClient) Events(pubsubName ...string) EventBus {
	name := DefaultPubSub
	if len(pubsubName) > 0 && pubsubName[0] != "" {
		name = pubsubName[0]
	}
	return &mockEvents{
		client:     m,
		pubsubName: name,
	}
}

// GetPublishedEvents returns all published events for a given pubsub and topic.
func (m *MockClient) GetPublishedEvents(pubsubName, topic string) []any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	pMap, ok := m.events[pubsubName]
	if !ok {
		return nil
	}
	events := pMap[topic]
	res := make([]any, len(events))
	copy(res, events)
	return res
}

func (m *MockClient) Invoke(ctx context.Context, appID, method string, data any) ([]byte, error) {
	m.mu.RLock()
	handler, exists := m.localHandlers[appID]
	m.mu.RUnlock()

	var payload []byte
	if data != nil {
		switch v := data.(type) {
		case []byte:
			payload = v
		case string:
			payload = []byte(v)
		default:
			payload, _ = json.Marshal(data)
		}
	}

	if exists && handler != nil {
		return handler(ctx, method, payload)
	}

	return nil, fmt.Errorf("starclient: mock app %q not found", appID)
}

func (m *MockClient) RoundTrip(req *http.Request) (*http.Response, error) {
	m.mu.RLock()
	fn := m.roundTripFunc
	m.mu.RUnlock()
	if fn != nil {
		return fn(req)
	}
	return nil, fmt.Errorf("starclient: mock roundtrip not configured")
}

func (m *MockClient) RegisterHandler(appID string, handler LocalHandler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.localHandlers[appID] = handler
}

func (m *MockClient) SetRoundTripFunc(fn func(req *http.Request) (*http.Response, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.roundTripFunc = fn
}

func (m *MockClient) CapturedEvents(pubsub, topic string) []any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if pMap, ok := m.events[pubsub]; ok {
		return append([]any(nil), pMap[topic]...)
	}
	return nil
}

type mockStore struct {
	client    *MockClient
	storeName string
}

func (s *mockStore) Get(ctx context.Context, key string) ([]byte, string, error) {
	s.client.mu.RLock()
	defer s.client.mu.RUnlock()

	pMap, ok := s.client.data[s.storeName]
	if !ok {
		return nil, "", ErrKeyNotFound
	}
	item, ok := pMap[key]
	if !ok {
		return nil, "", ErrKeyNotFound
	}
	return item.value, item.etag, nil
}

func (s *mockStore) Set(ctx context.Context, key string, data []byte, opts ...SetOption) error {
	options := SetOptions{}
	for _, o := range opts {
		o(&options)
	}

	s.client.mu.Lock()
	defer s.client.mu.Unlock()

	pMap, ok := s.client.data[s.storeName]
	if !ok {
		pMap = make(map[string]mockItem)
		s.client.data[s.storeName] = pMap
	}

	cur, exists := pMap[key]
	if options.ETag != "" {
		if !exists || cur.etag != options.ETag {
			return ErrETagMismatch
		}
	}

	// Generate random ETag
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	newETag := hex.EncodeToString(b)

	pMap[key] = mockItem{
		value: data,
		etag:  newETag,
	}
	return nil
}

func (s *mockStore) Delete(ctx context.Context, key string, opts ...DeleteOption) error {
	options := DeleteOptions{}
	for _, o := range opts {
		o(&options)
	}

	s.client.mu.Lock()
	defer s.client.mu.Unlock()

	pMap, ok := s.client.data[s.storeName]
	if !ok {
		return nil
	}
	cur, exists := pMap[key]
	if !exists {
		return nil
	}
	if options.ETag != "" && cur.etag != options.ETag {
		return ErrETagMismatch
	}
	delete(pMap, key)
	return nil
}

type mockEvents struct {
	client     *MockClient
	pubsubName string
}

func (e *mockEvents) Subscribe(ctx context.Context, topic string, handler EventHandler) (Subscription, error) {
	e.client.mu.Lock()
	defer e.client.mu.Unlock()

	e.client.nextSubID++
	sub := &mockSubscription{
		client:     e.client,
		pubsubName: e.pubsubName,
		topic:      topic,
		id:         e.client.nextSubID,
	}

	topics, ok := e.client.subscribers[e.pubsubName]
	if !ok {
		topics = make(map[string][]*mockSubEntry)
		e.client.subscribers[e.pubsubName] = topics
	}
	topics[topic] = append(topics[topic], &mockSubEntry{
		id:      sub.id,
		handler: handler,
	})
	return sub, nil
}

func (e *mockEvents) Publish(ctx context.Context, topic string, payload any) error {
	e.client.mu.Lock()
	pMap, ok := e.client.events[e.pubsubName]
	if !ok {
		pMap = make(map[string][]any)
		e.client.events[e.pubsubName] = pMap
	}
	pMap[topic] = append(pMap[topic], payload)

	var targets []EventHandler
	if topics, ok := e.client.subscribers[e.pubsubName]; ok {
		for _, s := range topics[topic] {
			targets = append(targets, s.handler)
		}
		if topic != "*" {
			for _, s := range topics["*"] {
				targets = append(targets, s.handler)
			}
		}
	}
	e.client.mu.Unlock()

	var body []byte
	switch v := payload.(type) {
	case []byte:
		body = v
	case string:
		body = []byte(v)
	default:
		b, _ := json.Marshal(payload)
		body = b
	}

	for _, h := range targets {
		fn := h
		go func() {
			_ = fn(context.Background(), topic, body)
		}()
	}

	return nil
}

func (m *MockClient) Secrets(storeName ...string) SecretStore {
	name := DefaultSecretStore
	if len(storeName) > 0 && storeName[0] != "" {
		name = storeName[0]
	}
	return &mockSecretStore{client: m, storeName: name}
}

type mockSecretStore struct {
	client    *MockClient
	storeName string
}

func (s *mockSecretStore) Load(_ context.Context, key string) (string, error) {
	s.client.mu.RLock()
	defer s.client.mu.RUnlock()
	if s.client.secrets == nil {
		return "", ErrSecretNotFound
	}
	if store, ok := s.client.secrets[s.storeName]; ok {
		if val, found := store[key]; found {
			return val, nil
		}
	}
	return "", ErrSecretNotFound
}

func (s *mockSecretStore) Store(_ context.Context, key, val string) error {
	if key == "" {
		return fmt.Errorf("starclient: secret key cannot be empty")
	}
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	if s.client.secrets == nil {
		s.client.secrets = make(map[string]map[string]string)
	}
	if s.client.secrets[s.storeName] == nil {
		s.client.secrets[s.storeName] = make(map[string]string)
	}
	s.client.secrets[s.storeName][key] = val
	return nil
}

func (m *MockClient) Locks(storeName ...string) LockStore {
	name := DefaultLockStore
	if len(storeName) > 0 && storeName[0] != "" {
		name = storeName[0]
	}
	return &mockLockStore{client: m, storeName: name}
}

type mockLockStore struct {
	client    *MockClient
	storeName string
}

func (s *mockLockStore) TryLock(_ context.Context, resourceID, lockOwner string, ttl time.Duration) (bool, error) {
	if resourceID == "" || lockOwner == "" {
		return false, fmt.Errorf("starclient: resourceID and lockOwner are required")
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	now := time.Now()

	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	if s.client.locks == nil {
		s.client.locks = make(map[string]map[string]mockLockEntry)
	}
	if s.client.locks[s.storeName] == nil {
		s.client.locks[s.storeName] = make(map[string]mockLockEntry)
	}
	if entry, ok := s.client.locks[s.storeName][resourceID]; ok {
		if entry.owner != lockOwner && now.Before(entry.expiresAt) {
			return false, nil
		}
	}
	s.client.locks[s.storeName][resourceID] = mockLockEntry{
		owner:     lockOwner,
		expiresAt: now.Add(ttl),
	}
	return true, nil
}

func (s *mockLockStore) Unlock(_ context.Context, resourceID, lockOwner string) error {
	if resourceID == "" || lockOwner == "" {
		return fmt.Errorf("starclient: resourceID and lockOwner are required")
	}
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	if s.client.locks == nil {
		return nil
	}
	if store, ok := s.client.locks[s.storeName]; ok {
		if entry, exists := store[resourceID]; exists && entry.owner == lockOwner {
			delete(store, resourceID)
		}
	}
	return nil
}
