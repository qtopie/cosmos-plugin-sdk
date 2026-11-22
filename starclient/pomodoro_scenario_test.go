package starclient_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/qtopie/cosmos-plugin-sdk/starclient"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// PomodoroState models the state of a Pomodoro session in a WASM/Builtin plugin.
type PomodoroState struct {
	SessionID   string    `json:"session_id"`
	Status      string    `json:"status"` // "idle", "running", "paused", "completed"
	DurationSec int       `json:"duration_sec"`
	ElapsedSec  int       `json:"elapsed_sec"`
	StartTime   time.Time `json:"start_time"`
	Cycles      int       `json:"cycles"`
}

// PomodoroPlugin simulates a lightweight self-contained micro-app powered by StarClient.
type PomodoroPlugin struct {
	client starclient.Client
}

func NewPomodoroPlugin(client starclient.Client) *PomodoroPlugin {
	return &PomodoroPlugin{client: client}
}

func (p *PomodoroPlugin) StartSession(ctx context.Context, sessionID string, durationSec int) (*PomodoroState, error) {
	stateRef := starclient.NewTypedState[PomodoroState](p.client, "cosmos-state", "pomodoro:"+sessionID)
	initial := &PomodoroState{
		SessionID:   sessionID,
		Status:      "running",
		DurationSec: durationSec,
		ElapsedSec:  0,
		StartTime:   time.Now(),
		Cycles:      1,
	}
	if err := stateRef.Save(ctx, initial, starclient.WithTTL(24*time.Hour)); err != nil {
		return nil, err
	}
	return initial, nil
}

func (p *PomodoroPlugin) TickSession(ctx context.Context, sessionID string, deltaSec int) (*PomodoroState, error) {
	stateRef := starclient.NewTypedState[PomodoroState](p.client, "cosmos-state", "pomodoro:"+sessionID)

	var result *PomodoroState
	err := stateRef.Update(ctx, func(cur *PomodoroState) error {
		cur.ElapsedSec += deltaSec
		if cur.ElapsedSec >= cur.DurationSec {
			cur.Status = "completed"
			cur.ElapsedSec = cur.DurationSec
		}
		result = cur
		return nil
	})
	if err != nil {
		return nil, err
	}

	if result.Status == "completed" {
		// 1. 发布网格事件
		_ = p.client.Events("cosmos-pubsub").Publish(ctx, "pomodoro.cycle_finished", map[string]any{
			"session_id": sessionID,
			"cycles":     result.Cycles,
		})
		// 2. 自适应调用系统提醒服务 (Local Fast-Path 或跨节点调用)
		_, _ = p.client.Invoke(ctx, "system-notifier", "SendNotification", map[string]string{
			"title": "番茄钟结束",
			"body":  "专注时段已完成，休息一下吧！",
		})
	}

	return result, nil
}

// TestPomodoroScenario_WithMockClient tests the Pomodoro lifecycle using MockStarClient.
func TestPomodoroScenario_WithMockClient(t *testing.T) {
	ctx := context.Background()
	mock := starclient.NewMockClient()

	notificationsReceived := 0
	mock.RegisterHandler("system-notifier", func(_ context.Context, method string, payload []byte) ([]byte, error) {
		assert.Equal(t, "SendNotification", method)
		var body map[string]string
		_ = json.Unmarshal(payload, &body)
		assert.Equal(t, "番茄钟结束", body["title"])
		notificationsReceived++
		return []byte(`{"delivered":true}`), nil
	})

	plugin := NewPomodoroPlugin(mock)

	// 1. 开启一个 25 分钟 (1500 秒) 的番茄会话
	state, err := plugin.StartSession(ctx, "sess-100", 1500)
	require.NoError(t, err)
	assert.Equal(t, "running", state.Status)
	assert.Equal(t, 1500, state.DurationSec)

	// 2. 模拟时间推移 60 秒
	state, err = plugin.TickSession(ctx, "sess-100", 60)
	require.NoError(t, err)
	assert.Equal(t, "running", state.Status)
	assert.Equal(t, 60, state.ElapsedSec)
	assert.Equal(t, 0, notificationsReceived)

	// 3. 模拟专注时段完成 (剩余 1440 秒推进)
	state, err = plugin.TickSession(ctx, "sess-100", 1440)
	require.NoError(t, err)
	assert.Equal(t, "completed", state.Status)
	assert.Equal(t, 1500, state.ElapsedSec)

	// 4. 验证系统通知被自适应调用触发
	assert.Equal(t, 1, notificationsReceived)

	// 5. 验证 CloudEvents 事件已被广播
	events := mock.CapturedEvents("cosmos-pubsub", "pomodoro.cycle_finished")
	require.Len(t, events, 1)
}
