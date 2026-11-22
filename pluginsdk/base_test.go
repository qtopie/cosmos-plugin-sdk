package pluginsdk_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/qtopie/cosmos-plugin-sdk/pluginsdk"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type weatherReq struct {
	City string `json:"city" desc:"目标城市名称"`
	Days int    `json:"days" desc:"预报天数"`
}

type weatherResp struct {
	City    string `json:"city"`
	TempC   int    `json:"temp_c"`
	Summary string `json:"summary"`
}

type weatherConfig struct {
	APIKey string `json:"api_key"`
}

type weatherPlugin struct {
	pluginsdk.BasePlugin
	cfg weatherConfig
}

func newWeatherPlugin() *weatherPlugin {
	return &weatherPlugin{
		BasePlugin: pluginsdk.NewBase("weather", "实时天气服务", "1.0.0", pluginsdk.TypeBuiltin),
	}
}

func (p *weatherPlugin) Provision(ctx pluginsdk.Context) error {
	if err := ctx.LoadConfig(&p.cfg); err != nil {
		return err
	}
	ctx.HandleInvoke("get_current", "获取实时天气", p.GetCurrentWeather)
	ctx.HandleInvoke("ping", "健康检查", p.Ping)
	ctx.HandleStream("alerts", "监听天气预警流", p.StreamAlerts)
	return nil
}

func (p *weatherPlugin) GetCurrentWeather(_ context.Context, req weatherReq) (weatherResp, error) {
	if req.City == "" {
		return weatherResp{}, errors.New("city is required")
	}
	return weatherResp{
		City:    req.City,
		TempC:   25,
		Summary: "Sunny with key " + p.cfg.APIKey,
	}, nil
}

func (p *weatherPlugin) Ping(_ context.Context) (map[string]string, error) {
	return map[string]string{"status": "ok"}, nil
}

func (p *weatherPlugin) StreamAlerts(_ context.Context, _ json.RawMessage, out pluginsdk.ResponseStream) error {
	alerts := []string{"Wind Warning", "Rain Warning"}
	for _, a := range alerts {
		b, _ := json.Marshal(map[string]string{"alert": a})
		if err := out.Send(b); err != nil {
			return err
		}
	}
	return nil
}

type mockStream struct {
	chunks []json.RawMessage
}

func (m *mockStream) Send(chunk json.RawMessage) error {
	m.chunks = append(m.chunks, chunk)
	return nil
}

func TestBasePlugin_SPEC_SDK_002_PureProvisionAndDispatch(t *testing.T) {
	plugin := newWeatherPlugin()

	var _ pluginsdk.Provisioner = plugin
	var _ pluginsdk.Starter = plugin
	var _ pluginsdk.Stopper = plugin
	var _ pluginsdk.Invoker = plugin
	var _ pluginsdk.Streamer = plugin
	var _ pluginsdk.Destroyer = plugin
	var _ pluginsdk.ToolProvider = plugin

	cfgJSON := json.RawMessage(`{"api_key":"secret-123"}`)
	err := pluginsdk.ProvisionWithConfig(plugin, cfgJSON)
	require.NoError(t, err)

	tools := plugin.Tools()
	require.Len(t, tools, 3)

	toolMap := make(map[string]pluginsdk.ToolDescriptor)
	for _, tool := range tools {
		toolMap[tool.Name] = tool
	}

	getCurrent, ok := toolMap["get_current"]
	require.True(t, ok)
	assert.Equal(t, "获取实时天气", getCurrent.Description)
	assert.Equal(t, "invoke", getCurrent.Kind)
	assert.Contains(t, getCurrent.InputSchema, "city")
	assert.Contains(t, getCurrent.InputSchema, "days")

	pingTool, ok := toolMap["ping"]
	require.True(t, ok)
	assert.Equal(t, "invoke", pingTool.Kind)

	alertsTool, ok := toolMap["alerts"]
	require.True(t, ok)
	assert.Equal(t, "stream", alertsTool.Kind)

	ctx := context.Background()
	resBytes, err := plugin.Invoke(ctx, "get_current", json.RawMessage(`{"city":"Hangzhou","days":3}`))
	require.NoError(t, err)

	var resp weatherResp
	require.NoError(t, json.Unmarshal(resBytes, &resp))
	assert.Equal(t, "Hangzhou", resp.City)
	assert.Equal(t, 25, resp.TempC)
	assert.Equal(t, "Sunny with key secret-123", resp.Summary)

	pingRes, err := plugin.Invoke(ctx, "ping", json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"status":"ok"}`, string(pingRes))

	_, err = plugin.Invoke(ctx, "unknown_action", json.RawMessage(`{}`))
	require.Error(t, err)
	assert.True(t, errors.Is(err, pluginsdk.ErrActionNotFound))

	stream := &mockStream{}
	require.NoError(t, plugin.Stream(ctx, "alerts", json.RawMessage(`{}`), stream))
	assert.Len(t, stream.chunks, 2)
	assert.JSONEq(t, `{"alert":"Wind Warning"}`, string(stream.chunks[0]))
	assert.JSONEq(t, `{"alert":"Rain Warning"}`, string(stream.chunks[1]))
}
