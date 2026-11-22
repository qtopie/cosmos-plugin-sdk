//go:build !wasip1 && !wasm

package pluginsdk

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	cosmosv1 "github.com/qtopie/cosmos-plugin-sdk/gen/go/cosmos/v1"
)

type customDispatcherNoPing struct{}

func (c *customDispatcherNoPing) Capabilities() []string { return []string{CapabilityLifecycle} }
func (c *customDispatcherNoPing) ModuleIDs() []string    { return []string{"ext.test.custom"} }
func (c *customDispatcherNoPing) Name() string           { return "CustomPlugin" }
func (c *customDispatcherNoPing) Version() string        { return "1.2.3" }
func (c *customDispatcherNoPing) Provision(context.Context, string, json.RawMessage) error {
	return nil
}
func (c *customDispatcherNoPing) Start(context.Context, string) error { return nil }
func (c *customDispatcherNoPing) Stop(context.Context, string) error  { return nil }
func (c *customDispatcherNoPing) Dispatch(_ context.Context, _ string, op string, _ json.RawMessage) (json.RawMessage, error) {
	if op == "echo" {
		return json.RawMessage(`{"echo":"ok"}`), nil
	}
	return nil, errors.New("unknown operation: " + op)
}

type pureBaseProvisionPlugin struct {
	BasePlugin
	cfg struct {
		City string `json:"city"`
	}
}

func (p *pureBaseProvisionPlugin) Provision(ctx Context) error {
	if err := ctx.LoadConfig(&p.cfg); err != nil {
		return err
	}
	ctx.HandleInvoke("city", "Return configured city", func(context.Context) (map[string]string, error) {
		return map[string]string{"city": p.cfg.City}, nil
	})
	return nil
}

func TestGRPCServer_CapabilitiesAndProvisionDispatch(t *testing.T) {
	srv := &grpcServer{impl: &customDispatcherNoPing{}}

	caps, err := srv.GetCapabilities(context.Background(), &cosmosv1.Empty{})
	if err != nil {
		t.Fatalf("GetCapabilities error: %v", err)
	}
	if caps.SdkVersion != SDKVersion || caps.AbiVersion != uint32(ProtocolVersion) {
		t.Fatalf("unexpected SDK version metadata: %+v", caps)
	}

	resp, err := srv.Dispatch(context.Background(), &cosmosv1.PluginDispatchRequest{
		ModuleId:  "ext.test.custom",
		Operation: "ping",
	})
	if err != nil || resp.Error != "" {
		t.Fatalf("Dispatch ping failed: resp=%+v err=%v", resp, err)
	}
	var pingBody map[string]any
	if err := json.Unmarshal(resp.Result, &pingBody); err != nil {
		t.Fatalf("unmarshal ping fallback: %v (%s)", err, string(resp.Result))
	}
	if pingBody["status"] != "ok" || pingBody["plugin"] != "ext.test.custom" || pingBody["sdk_version"] != SDKVersion {
		t.Fatalf("unexpected ping payload: %+v", pingBody)
	}

	echoResp, err := srv.Dispatch(context.Background(), &cosmosv1.PluginDispatchRequest{
		ModuleId:  "ext.test.custom",
		Operation: "echo",
	})
	if err != nil || echoResp.Error != "" || string(echoResp.Result) != `{"echo":"ok"}` {
		t.Fatalf("expected echo to dispatch normally, got resp=%+v err=%v", echoResp, err)
	}

	// Verify pure Provisioner (Provision(Context) error) works over gRPC Dispatch + Invoke
	baseImpl := &pureBaseProvisionPlugin{
		BasePlugin: NewBase("ext.test.base", "PureBase", "0.1.0", TypeSidecar),
	}
	baseSrv := &grpcServer{impl: baseImpl}
	provResp, err := baseSrv.Dispatch(context.Background(), &cosmosv1.PluginDispatchRequest{
		ModuleId:  "ext.test.base",
		Operation: "provision",
		Config:    []byte(`{"city":"Hangzhou"}`),
	})
	if err != nil || provResp.Error != "" {
		t.Fatalf("Dispatch provision failed: resp=%+v err=%v", provResp, err)
	}
	invResp, err := baseSrv.Invoke(context.Background(), &cosmosv1.InvokeRequest{
		ModuleId:   "ext.test.base",
		MethodName: "city",
	})
	if err != nil || invResp.Error != "" || invResp.ResultJson != `{"city":"Hangzhou"}` {
		t.Fatalf("Invoke city failed: resp=%+v err=%v", invResp, err)
	}
}

func TestUIManifestToProto_NormalizesWidgetSlots(t *testing.T) {
	m := &UIManifest{
		ID:         "ext.test.ui",
		Name:       "UIPlugin",
		Version:    "1.0.0",
		Entrypoint: "index.html",
		Widgets: []WidgetDescriptor{
			{
				ID:         "tile_only",
				Name:       "Tile",
				Size:       "small",
				Slots:      []SlotKind{SlotTile, SlotInline},
				Entrypoint: "index.html?view=tile",
			},
			{
				ID:          "legacy_only",
				Name:        "Panel",
				Size:        "medium",
				TargetSlots: []string{"dashboard"},
				Entrypoint:  "index.html?view=panel",
			},
		},
	}

	protoResp := uiManifestToProto(m)
	if len(protoResp.Widgets) != 2 {
		t.Fatalf("expected 2 widgets, got %d", len(protoResp.Widgets))
	}

	hasSlot := func(targets []string, want string) bool {
		for _, s := range targets {
			if s == want {
				return true
			}
		}
		return false
	}

	w0 := protoResp.Widgets[0].TargetSlots
	if !hasSlot(w0, "chat_dock") || !hasSlot(w0, "dashboard") || !hasSlot(w0, "chat_inline") {
		t.Errorf("expected SlotTile+SlotInline to normalize to chat_dock,dashboard,chat_inline; got %v", w0)
	}

	w1 := protoResp.Widgets[1].TargetSlots
	if !hasSlot(w1, "dashboard") || !hasSlot(w1, "chat_dock") {
		t.Errorf("expected legacy dashboard to normalize with chat_dock+dashboard; got %v", w1)
	}
}
