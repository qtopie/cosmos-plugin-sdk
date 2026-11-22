package pluginsdk

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type mockAgentPlugin struct {
	started bool
}

func (m *mockAgentPlugin) Capabilities() []string { return []string{CapabilityUI} }
func (m *mockAgentPlugin) ModuleIDs() []string    { return []string{"ext.test.agent"} }
func (m *mockAgentPlugin) Name() string           { return "TestAgentPlugin" }
func (m *mockAgentPlugin) Version() string        { return "1.0.0" }

func (m *mockAgentPlugin) AgentTools() []AgentTool {
	return []AgentTool{
		InferTool("start_focus", "启动番茄专注计时", func(ctx context.Context, req TestStartReq) (TestStartResp, error) {
			m.started = true
			return TestStartResp{Active: true, Message: "ok " + req.Mode}, nil
		}),
		InferToolNoInput("stop_focus", "停止番茄专注计时", func(ctx context.Context) (TestStartResp, error) {
			m.started = false
			return TestStartResp{Active: false, Message: "stopped"}, nil
		}),
	}
}

func (m *mockAgentPlugin) GetUIManifest(ctx context.Context, moduleID string) (*UIManifest, error) {
	manifest := &UIManifest{
		ID:         "ext.test.agent",
		Name:       "TestAgentPlugin",
		Entrypoint: "index.html",
	}
	return EnhanceUIManifest(m, manifest), nil
}

func (m *mockAgentPlugin) GetAsset(ctx context.Context, moduleID string, path string) ([]byte, string, error) {
	return nil, "", nil
}

func (m *mockAgentPlugin) Invoke(ctx context.Context, moduleID string, methodName string, argsJSON string) (string, error) {
	// Uses the auto-dispatcher provided by pluginsdk!
	return DispatchAgentMethod(m, ctx, methodName, argsJSON)
}

func TestAutoDispatch_SPEC_AGENT_TOOL_004(t *testing.T) {
	plugin := &mockAgentPlugin{}
	ctx := context.Background()

	// 1. Invoke start_focus
	resJSON, err := plugin.Invoke(ctx, "ext.test.agent", "start_focus", `{"mode":"break","minutes":5}`)
	if err != nil {
		t.Fatalf("invoke start_focus failed: %v", err)
	}
	if !plugin.started {
		t.Fatal("expected plugin.started to be true")
	}

	var resp TestStartResp
	if err := json.Unmarshal([]byte(resJSON), &resp); err != nil {
		t.Fatalf("failed to unmarshal result: %v", err)
	}
	if resp.Message != "ok break" {
		t.Fatalf("unexpected message: %s", resp.Message)
	}

	// 2. Invoke stop_focus
	resJSON2, err := plugin.Invoke(ctx, "ext.test.agent", "stop_focus", "")
	if err != nil {
		t.Fatalf("invoke stop_focus failed: %v", err)
	}
	_ = resJSON2
	if plugin.started {
		t.Fatal("expected plugin.started to be false")
	}

	// 3. Invoke unknown method
	_, err = plugin.Invoke(ctx, "ext.test.agent", "non_existent_method", "")
	if err == nil {
		t.Fatal("expected error for non-existent method, got nil")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected 'not found' error, got %v", err)
	}
}

func TestManifest_SPEC_AGENT_TOOL_005(t *testing.T) {
	plugin := &mockAgentPlugin{}
	ctx := context.Background()

	manifest, err := plugin.GetUIManifest(ctx, "ext.test.agent")
	if err != nil {
		t.Fatalf("GetUIManifest failed: %v", err)
	}

	if len(manifest.AgentTools) != 2 {
		t.Fatalf("expected 2 agent tools in manifest, got %d", len(manifest.AgentTools))
	}

	if manifest.AgentTools[0].Name != "start_focus" {
		t.Errorf("expected tool 0 name start_focus, got %s", manifest.AgentTools[0].Name)
	}
	if manifest.AgentTools[1].Name != "stop_focus" {
		t.Errorf("expected tool 1 name stop_focus, got %s", manifest.AgentTools[1].Name)
	}

	// Also verify that manifest.Methods includes the tool names for backward compatibility
	foundStart := false
	foundStop := false
	for _, m := range manifest.Methods {
		if m == "start_focus" {
			foundStart = true
		}
		if m == "stop_focus" {
			foundStop = true
		}
	}
	if !foundStart || !foundStop {
		t.Errorf("expected Methods to include start_focus and stop_focus, got %v", manifest.Methods)
	}
}
