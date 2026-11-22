package pluginsdk

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type TestStartReq struct {
	Mode    string `json:"mode" desc:"计时模式(focus/break)" default:"focus"`
	Minutes int    `json:"minutes" description:"专注时长(分钟)" default:"25"`
}

type TestStartResp struct {
	Active  bool   `json:"active"`
	Message string `json:"message"`
}

func testStartHandler(ctx context.Context, req TestStartReq) (TestStartResp, error) {
	return TestStartResp{
		Active:  true,
		Message: "started " + req.Mode,
	}, nil
}

func testNoInputHandler(ctx context.Context) (TestStartResp, error) {
	return TestStartResp{
		Active:  false,
		Message: "reset",
	}, nil
}

func TestInferTool_SPEC_AGENT_TOOL_001_SchemaInference(t *testing.T) {
	tool := InferTool("start_focus", "启动番茄专注计时", testStartHandler)

	if tool.Name != "start_focus" {
		t.Fatalf("expected name start_focus, got %s", tool.Name)
	}
	if tool.Description != "启动番茄专注计时" {
		t.Fatalf("expected description, got %s", tool.Description)
	}
	if tool.InputSchema == "" {
		t.Fatal("expected non-empty input schema")
	}

	var schema map[string]interface{}
	if err := json.Unmarshal([]byte(tool.InputSchema), &schema); err != nil {
		t.Fatalf("invalid json schema: %v", err)
	}

	if schema["type"] != "object" {
		t.Fatalf("expected type object, got %v", schema["type"])
	}

	props, ok := schema["properties"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing properties map in schema: %v", schema)
	}

	modeProp, ok := props["mode"].(map[string]interface{})
	if !ok {
		t.Fatal("missing 'mode' property in schema")
	}
	if modeProp["type"] != "string" {
		t.Errorf("expected mode type string, got %v", modeProp["type"])
	}
	if modeProp["description"] != "计时模式(focus/break)" {
		t.Errorf("expected mode desc, got %v", modeProp["description"])
	}

	minProp, ok := props["minutes"].(map[string]interface{})
	if !ok {
		t.Fatal("missing 'minutes' property in schema")
	}
	if minProp["type"] != "integer" {
		t.Errorf("expected minutes type integer, got %v", minProp["type"])
	}
	if minProp["description"] != "专注时长(分钟)" {
		t.Errorf("expected minutes desc, got %v", minProp["description"])
	}
}

func TestInferTool_SPEC_AGENT_TOOL_002_Execution(t *testing.T) {
	tool := InferTool("start_focus", "启动番茄专注计时", testStartHandler)

	// Test valid JSON execution
	inputJSON := `{"mode":"focus","minutes":30}`
	outJSON, err := tool.Handler(context.Background(), []byte(inputJSON))
	if err != nil {
		t.Fatalf("execution failed: %v", err)
	}

	var resp TestStartResp
	if err := json.Unmarshal(outJSON, &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if !resp.Active || resp.Message != "started focus" {
		t.Fatalf("unexpected response: %+v", resp)
	}

	// Test invalid JSON input
	_, err = tool.Handler(context.Background(), []byte("{invalid-json"))
	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
	if !strings.Contains(err.Error(), "unmarshal") && !strings.Contains(err.Error(), "invalid") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestInferTool_SPEC_AGENT_TOOL_003_NoInput(t *testing.T) {
	tool := InferToolNoInput("reset", "重置状态", testNoInputHandler)

	if tool.Name != "reset" {
		t.Fatalf("expected name reset, got %s", tool.Name)
	}

	outJSON, err := tool.Handler(context.Background(), nil)
	if err != nil {
		t.Fatalf("execution failed: %v", err)
	}

	var resp TestStartResp
	if err := json.Unmarshal(outJSON, &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if resp.Active || resp.Message != "reset" {
		t.Fatalf("unexpected response: %+v", resp)
	}
}
