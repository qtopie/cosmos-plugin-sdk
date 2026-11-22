package starclient_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qtopie/cosmos-plugin-sdk/starclient"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSPEC_STARCLIENT_001_ZeroDependencyAndMock verifies:
// SPEC-STARCLIENT-001: 零外部重型依赖，使用轻量标准库，可独立运行并完美支持 Mock 测试。
func TestSPEC_STARCLIENT_001_ZeroDependencyAndMock(t *testing.T) {
	ctx := context.Background()
	mock := starclient.NewMockClient()

	// 1. 状态存取测试
	store := mock.Store("test-store")
	err := store.Set(ctx, "k1", []byte("v1"))
	require.NoError(t, err)

	val, etag, err := store.Get(ctx, "k1")
	require.NoError(t, err)
	assert.Equal(t, []byte("v1"), val)
	assert.NotEmpty(t, etag)

	// 2. 事件发布与订阅测试
	bus := mock.Events("test-pubsub")
	received := make(chan []byte, 10)
	sub, err := bus.Subscribe(ctx, "topic1", func(ctx context.Context, topic string, payload []byte) error {
		received <- payload
		return nil
	})
	require.NoError(t, err)
	defer sub.Unsubscribe()

	err = bus.Publish(ctx, "topic1", map[string]string{"foo": "bar"})
	require.NoError(t, err)

	events := mock.CapturedEvents("test-pubsub", "topic1")
	require.Len(t, events, 1)

	select {
	case payload := <-received:
		assert.Contains(t, string(payload), "foo")
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for subscribed event")
	}

	// 3. 删除测试
	err = store.Delete(ctx, "k1")
	require.NoError(t, err)

	_, _, err = store.Get(ctx, "k1")
	assert.Error(t, err)
	assert.True(t, errors.Is(err, starclient.ErrKeyNotFound))
}

// TestSPEC_STARCLIENT_002_TypedStateAndCAS verifies:
// SPEC-STARCLIENT-002: 泛型强类型 TypedState[T] 自动序列化与基于 ETag 的 CAS 乐观并发重试。
func TestSPEC_STARCLIENT_002_TypedStateAndCAS(t *testing.T) {
	ctx := context.Background()
	mock := starclient.NewMockClient()

	type PomodoroTimer struct {
		Status    string    `json:"status"`
		Duration  int       `json:"duration"`
		Remaining int       `json:"remaining"`
		Cycle     int       `json:"cycle"`
		UpdatedAt time.Time `json:"updated_at"`
	}

	timerState := starclient.NewTypedState[PomodoroTimer](mock, "cosmos-state", "timer:session-1")

	// 1. 初始读取应为 NotFound
	_, _, err := timerState.Get(ctx)
	assert.ErrorIs(t, err, starclient.ErrKeyNotFound)

	// 2. 保存新状态
	initTimer := PomodoroTimer{
		Status:    "running",
		Duration:  1500,
		Remaining: 1500,
		Cycle:     1,
		UpdatedAt: time.Now(),
	}
	err = timerState.Save(ctx, &initTimer, starclient.WithTTL(3600*time.Second))
	require.NoError(t, err)

	// 3. 读取验证
	saved, etag1, err := timerState.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, "running", saved.Status)
	assert.Equal(t, 1500, saved.Remaining)
	assert.NotEmpty(t, etag1)

	// 4. 原子更新 (CAS 乐观锁)
	err = timerState.Update(ctx, func(current *PomodoroTimer) error {
		current.Remaining -= 60
		current.Cycle++
		return nil
	})
	require.NoError(t, err)

	updated, etag2, err := timerState.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1440, updated.Remaining)
	assert.Equal(t, 2, updated.Cycle)
	assert.NotEqual(t, etag1, etag2, "ETag must change after update")

	// 5. 并发冲突重试验证 (CAS Retry under contention)
	var wg sync.WaitGroup
	errCh := make(chan error, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := timerState.Update(ctx, func(c *PomodoroTimer) error {
				c.Cycle++
				return nil
			})
			if err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		require.NoError(t, err)
	}

	finalState, _, err := timerState.Get(ctx)
	require.NoError(t, err)
	assert.Equal(t, 7, finalState.Cycle, "5 concurrent updates + 2 initial cycles = 7")
}

// TestSPEC_STARCLIENT_004_UniversalWireRoundTrip verifies:
// SPEC-STARCLIENT-004: 通用 Dapr Wire 传输层，标准 http.RoundTripper 透传 Dapr 原生能力与虚拟域名拦截。
func TestSPEC_STARCLIENT_004_UniversalWireRoundTrip(t *testing.T) {
	ctx := context.Background()

	// 模拟远程或本地 Dapr HTTP 服务器
	mockDaprHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1.0/state/"):
			// State save
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/v1.0/state/cosmos-state/my-key":
			w.Header().Set("ETag", "v-12345")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"hello":"cosmos"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1.0/publish/cosmos-pubsub/orders":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v1.0/lock/lockstore":
			// 原生 Dapr 分布式锁调用
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":true}`))
		default:
			http.NotFound(w, r)
		}
	})

	// 使用自定义 RoundTripper 将 http://dapr.internal 请求导向 mockDaprHandler
	transport := &mockRoundTripper{handler: mockDaprHandler}
	client := starclient.NewClient(starclient.WithTransport(transport))

	// 1. 验证 StateStore 经由 RoundTrip 协议调用
	store := client.Store("cosmos-state")
	err := store.Set(ctx, "my-key", []byte(`{"hello":"cosmos"}`), starclient.WithTTL(60*time.Second))
	require.NoError(t, err)

	val, etag, err := store.Get(ctx, "my-key")
	require.NoError(t, err)
	assert.Equal(t, "v-12345", etag)
	assert.JSONEq(t, `{"hello":"cosmos"}`, string(val))

	// 2. 验证 PubSub 经由 RoundTrip 协议调用
	bus := client.Events("cosmos-pubsub")
	err = bus.Publish(ctx, "orders", map[string]string{"order_id": "ord-001"})
	require.NoError(t, err)

	// 3. 验证通过 client.RoundTrip 直接发起标准 HTTP 请求（透传高级 Dapr API 如 Lock）
	lockReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://dapr.internal/v1.0/lock/lockstore", strings.NewReader(`{"resourceId":"res-1"}`))
	require.NoError(t, err)
	lockReq.Header.Set("Content-Type", "application/json")

	resp, err := client.RoundTrip(lockReq)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	respBytes, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.JSONEq(t, `{"success":true}`, string(respBytes))
}

// TestSPEC_STARCLIENT_007_AdaptiveInvoke verifies:
// SPEC-STARCLIENT-007: 自适应服务调用（本机注册实例自动内存直调 vs 远程实例经由 Dapr 网格路由）。
func TestSPEC_STARCLIENT_007_AdaptiveInvoke(t *testing.T) {
	ctx := context.Background()

	// 1. 配置注册本地服务与远程模拟
	localCalls := 0
	remoteCalls := 0

	mockDaprTransport := &mockRoundTripper{
		handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/v1.0/invoke/remote-device/method/") {
				remoteCalls++
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"status":"online","node":"milkv-jupiter"}`))
				return
			}
			http.NotFound(w, r)
		}),
	}

	client := starclient.NewClient(
		starclient.WithTransport(mockDaprTransport),
		starclient.WithLocalHandler("local-pomodoro", func(ctx context.Context, method string, payload []byte) ([]byte, error) {
			localCalls++
			assert.Equal(t, "GetStatus", method)
			return []byte(`{"status":"running","remaining":1200}`), nil
		}),
	)

	// 2. 测试本地调用 -> 触发 Local Fast-Path (无 HTTP 往返)
	resLocal, err := client.Invoke(ctx, "local-pomodoro", "GetStatus", nil)
	require.NoError(t, err)
	assert.JSONEq(t, `{"status":"running","remaining":1200}`, string(resLocal))
	assert.Equal(t, 1, localCalls)
	assert.Equal(t, 0, remoteCalls, "Local invocation must not trigger remote transport")

	// 3. 测试远程调用 -> 触发 Dapr Service Invocation 远程网格转发
	resRemote, err := client.Invoke(ctx, "remote-device", "GetMetrics", map[string]string{"metric": "temp"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"status":"online","node":"milkv-jupiter"}`, string(resRemote))
	assert.Equal(t, 1, localCalls)
	assert.Equal(t, 1, remoteCalls, "Remote invocation must forward to Dapr invoke endpoint")
}

// mockRoundTripper bridges HTTP requests directly to an in-memory http.Handler.
type mockRoundTripper struct {
	handler http.Handler
}

func (m *mockRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rw := &mockResponseWriter{
		headers: make(http.Header),
		body:    &strings.Builder{},
	}
	m.handler.ServeHTTP(rw, req)

	resp := &http.Response{
		StatusCode: rw.statusCode,
		Header:     rw.headers,
		Body:       io.NopCloser(strings.NewReader(rw.body.String())),
		Request:    req,
	}
	if resp.StatusCode == 0 {
		resp.StatusCode = http.StatusOK
	}
	return resp, nil
}

type mockResponseWriter struct {
	headers    http.Header
	body       *strings.Builder
	statusCode int
}

func (w *mockResponseWriter) Header() http.Header { return w.headers }
func (w *mockResponseWriter) Write(b []byte) (int, error) {
	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}
	return w.body.Write(b)
}
func (w *mockResponseWriter) WriteHeader(statusCode int) {
	w.statusCode = statusCode
}

// mockRawStore implements RawStore in memory for testing InProcessStore
type mockRawStore struct {
	mu   sync.RWMutex
	data map[string][]byte
	tags map[string]string
}

func (m *mockRawStore) GetRaw(_ context.Context, key string) ([]byte, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	val, ok := m.data[key]
	if !ok {
		return nil, "", starclient.ErrKeyNotFound
	}
	return val, m.tags[key], nil
}

func (m *mockRawStore) SetRaw(_ context.Context, key string, data []byte, ttlSeconds int, etag string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		m.data = make(map[string][]byte)
		m.tags = make(map[string]string)
	}
	if etag != "" && m.tags[key] != etag {
		return starclient.ErrETagMismatch
	}
	m.data[key] = data
	m.tags[key] = "etag-" + time.Now().Format(time.RFC3339Nano)
	return nil
}

func (m *mockRawStore) DeleteRaw(_ context.Context, key string, etag string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if etag != "" && m.tags[key] != etag {
		return starclient.ErrETagMismatch
	}
	delete(m.data, key)
	delete(m.tags, key)
	return nil
}

// TestSPEC_STARCLIENT_005_InProcessDirect verifies:
// SPEC-STARCLIENT-005: 针对 Builtin 插件支持零网络、零端口的内存直调 RawStore 适配器。
func TestSPEC_STARCLIENT_005_InProcessDirect(t *testing.T) {
	ctx := context.Background()
	raw := &mockRawStore{}
	store := starclient.NewInProcessStore(raw)

	err := store.Set(ctx, "pomodoro:config", []byte(`{"work_duration":25}`), starclient.WithTTL(60*time.Second))
	require.NoError(t, err)

	val, etag, err := store.Get(ctx, "pomodoro:config")
	require.NoError(t, err)
	assert.JSONEq(t, `{"work_duration":25}`, string(val))
	assert.NotEmpty(t, etag)

	// CAS check
	err = store.Set(ctx, "pomodoro:config", []byte(`{"work_duration":30}`), starclient.WithETag("wrong-etag"))
	assert.ErrorIs(t, err, starclient.ErrETagMismatch)

	err = store.Set(ctx, "pomodoro:config", []byte(`{"work_duration":30}`), starclient.WithETag(etag))
	require.NoError(t, err)

	// Delete
	err = store.Delete(ctx, "pomodoro:config")
	require.NoError(t, err)

	_, _, err = store.Get(ctx, "pomodoro:config")
	assert.ErrorIs(t, err, starclient.ErrKeyNotFound)
}
