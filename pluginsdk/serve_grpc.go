//go:build !wasip1 && !wasm

package pluginsdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/rpc"
	"os"
	"os/exec"

	hplugin "github.com/hashicorp/go-plugin"
	cosmosv1 "github.com/qtopie/cosmos-plugin-sdk/gen/go/cosmos/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// HandshakeConfig is the shared handshake between host and all cosmos-star plugins.
var HandshakeConfig = hplugin.HandshakeConfig{
	ProtocolVersion:  ProtocolVersion,
	MagicCookieKey:   "COSMOS_PLUGIN",
	MagicCookieValue: "cosmos-star-v2",
}

// MountWASM is a no-op on non-WASM targets so single-source dual-target plugins
// can call MountWASM without extra build-tag files.
func MountWASM(_ Plugin) {}

// Serve starts the plugin subprocess server. Call this from main() in your plugin binary.
func Serve(impl Plugin) {
	magicCookieVal := os.Getenv(HandshakeConfig.MagicCookieKey)
	port := os.Getenv("PORT")
	if magicCookieVal == "" && port != "" {
		lis, err := net.Listen("tcp", ":"+port)
		if err != nil {
			log.Fatalf("failed to listen on port %s: %v", port, err)
		}
		s := grpc.NewServer()
		cosmosv1.RegisterCosmosPluginServiceServer(s, &grpcServer{impl: impl})
		log.Printf("Starting standalone gRPC plugin server on port %s...", port)
		if err := s.Serve(lis); err != nil {
			log.Fatalf("failed to serve gRPC: %v", err)
		}
		return
	}

	hplugin.Serve(&hplugin.ServeConfig{
		HandshakeConfig: HandshakeConfig,
		Plugins: hplugin.PluginSet{
			PluginName: &grpcPlugin{impl: impl},
		},
		GRPCServer: hplugin.DefaultGRPCServer,
	})
}

// NewClient creates a hashicorp/go-plugin client for the given binary path.
func NewClient(binaryPath string) *hplugin.Client {
	return hplugin.NewClient(&hplugin.ClientConfig{
		HandshakeConfig: HandshakeConfig,
		Plugins: hplugin.PluginSet{
			PluginName: &grpcPlugin{},
		},
		Cmd: exec.Command(binaryPath),
		AllowedProtocols: []hplugin.Protocol{
			hplugin.ProtocolGRPC,
		},
	})
}

type grpcPlugin struct {
	hplugin.NetRPCUnsupportedPlugin
	impl Plugin
}

func (p *grpcPlugin) Server(*hplugin.MuxBroker) (interface{}, error) {
	return nil, fmt.Errorf("net/rpc not supported; use gRPC")
}

func (p *grpcPlugin) Client(*hplugin.MuxBroker, *rpc.Client) (interface{}, error) {
	return nil, fmt.Errorf("net/rpc not supported; use gRPC")
}

func (p *grpcPlugin) GRPCServer(_ *hplugin.GRPCBroker, s *grpc.Server) error {
	cosmosv1.RegisterCosmosPluginServiceServer(s, &grpcServer{impl: p.impl})
	return nil
}

func (p *grpcPlugin) GRPCClient(_ context.Context, _ *hplugin.GRPCBroker, c *grpc.ClientConn) (interface{}, error) {
	return cosmosv1.NewCosmosPluginServiceClient(c), nil
}

type grpcServer struct {
	cosmosv1.UnimplementedCosmosPluginServiceServer
	impl Plugin
}

func (s *grpcServer) GetCapabilities(_ context.Context, _ *cosmosv1.Empty) (*cosmosv1.CapabilitiesResponse, error) {
	return &cosmosv1.CapabilitiesResponse{
		Capabilities: s.impl.Capabilities(),
		ModuleIds:    s.impl.ModuleIDs(),
		Name:         s.impl.Name(),
		Version:      s.impl.Version(),
		SdkVersion:   SDKVersion,
		AbiVersion:   uint32(ProtocolVersion),
	}, nil
}

func (s *grpcServer) Dispatch(ctx context.Context, req *cosmosv1.PluginDispatchRequest) (*cosmosv1.PluginDispatchResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	switch req.Operation {
	case "provision":
		var err error
		if lp, ok := s.impl.(LifecyclePlugin); ok {
			err = lp.Provision(ctx, req.ModuleId, json.RawMessage(req.Config))
		} else if _, ok := s.impl.(Provisioner); ok {
			err = ProvisionWithConfig(s.impl, json.RawMessage(req.Config))
		} else {
			return &cosmosv1.PluginDispatchResponse{Error: "plugin does not implement lifecycle capability"}, nil
		}
		if err != nil {
			return &cosmosv1.PluginDispatchResponse{Error: err.Error()}, nil
		}
		return &cosmosv1.PluginDispatchResponse{}, nil

	case "start":
		var err error
		if lp, ok := s.impl.(LifecyclePlugin); ok {
			err = lp.Start(ctx, req.ModuleId)
		} else if st, ok := s.impl.(Starter); ok {
			err = st.Start()
		} else {
			return &cosmosv1.PluginDispatchResponse{Error: "plugin does not implement lifecycle capability"}, nil
		}
		if err != nil {
			return &cosmosv1.PluginDispatchResponse{Error: err.Error()}, nil
		}
		return &cosmosv1.PluginDispatchResponse{}, nil

	case "stop":
		var err error
		if lp, ok := s.impl.(LifecyclePlugin); ok {
			err = lp.Stop(ctx, req.ModuleId)
		} else if sp, ok := s.impl.(Stopper); ok {
			err = sp.Stop()
		} else {
			return &cosmosv1.PluginDispatchResponse{Error: "plugin does not implement lifecycle capability"}, nil
		}
		if err != nil {
			return &cosmosv1.PluginDispatchResponse{Error: err.Error()}, nil
		}
		return &cosmosv1.PluginDispatchResponse{}, nil

	default:
		if cd, ok := s.impl.(CustomDispatcher); ok {
			result, dispErr := cd.Dispatch(ctx, req.ModuleId, req.Operation, json.RawMessage(req.Config))
			if dispErr != nil {
				if req.Operation == "ping" {
					return &cosmosv1.PluginDispatchResponse{Result: builtInPingJSON(s.impl, uint32(ProtocolVersion))}, nil
				}
				return &cosmosv1.PluginDispatchResponse{Error: dispErr.Error()}, nil
			}
			return &cosmosv1.PluginDispatchResponse{Result: result}, nil
		}

		if inv, ok := s.impl.(Invoker); ok {
			payload := json.RawMessage(req.Config)
			if len(payload) == 0 {
				payload = json.RawMessage("{}")
			}
			result, invErr := inv.Invoke(ctx, req.Operation, payload)
			if invErr != nil {
				if req.Operation == "ping" && errors.Is(invErr, ErrActionNotFound) {
					return &cosmosv1.PluginDispatchResponse{Result: builtInPingJSON(s.impl, uint32(ProtocolVersion))}, nil
				}
				return &cosmosv1.PluginDispatchResponse{Error: invErr.Error()}, nil
			}
			return &cosmosv1.PluginDispatchResponse{Result: result}, nil
		}

		if req.Operation == "ping" {
			return &cosmosv1.PluginDispatchResponse{Result: builtInPingJSON(s.impl, uint32(ProtocolVersion))}, nil
		}
		return &cosmosv1.PluginDispatchResponse{Error: fmt.Sprintf("unknown operation: %s", req.Operation)}, nil
	}
}

func (s *grpcServer) GetUIManifest(_ context.Context, req *cosmosv1.UIManifestRequest) (*cosmosv1.UIManifestResponse, error) {
	if up, ok := s.impl.(UIPlugin); ok {
		m, err := up.GetUIManifest(context.Background(), req.ModuleId)
		if err != nil {
			return nil, err
		}
		return uiManifestToProto(m), nil
	}
	if tp, ok := s.impl.(ToolProvider); ok {
		pluginID := ""
		if len(s.impl.ModuleIDs()) > 0 {
			pluginID = s.impl.ModuleIDs()[0]
		}
		manifest := &UIManifest{
			ID:         pluginID,
			Name:       s.impl.Name(),
			Version:    s.impl.Version(),
			Entrypoint: "native",
		}
		for _, tool := range tp.Tools() {
			manifest.AgentTools = append(manifest.AgentTools, AgentToolDescriptor{
				Name:        tool.Name,
				Description: tool.Description,
				InputSchema: tool.InputSchema,
			})
			manifest.Methods = append(manifest.Methods, tool.Name)
		}
		return uiManifestToProto(manifest), nil
	}
	return nil, status.Error(codes.Unimplemented, "plugin does not implement ui capability")
}

func (s *grpcServer) GetAsset(_ context.Context, req *cosmosv1.AssetRequest) (*cosmosv1.AssetResponse, error) {
	if up, ok := s.impl.(UIPlugin); ok {
		content, ct, err := up.GetAsset(context.Background(), req.ModuleId, req.Path)
		if err != nil {
			return nil, err
		}
		return &cosmosv1.AssetResponse{Content: content, ContentType: ct}, nil
	}
	return nil, status.Error(codes.NotFound, "asset not found")
}

func (s *grpcServer) Invoke(_ context.Context, req *cosmosv1.InvokeRequest) (*cosmosv1.InvokeResponse, error) {
	if up, ok := s.impl.(UIPlugin); ok {
		result, err := up.Invoke(context.Background(), req.ModuleId, req.MethodName, req.ArgsJson)
		if err != nil {
			return &cosmosv1.InvokeResponse{Error: err.Error()}, nil
		}
		return &cosmosv1.InvokeResponse{ResultJson: result}, nil
	}
	if inv, ok := s.impl.(Invoker); ok {
		var payload json.RawMessage
		if req.ArgsJson != "" {
			payload = json.RawMessage(req.ArgsJson)
		} else {
			payload = json.RawMessage("{}")
		}
		result, err := inv.Invoke(context.Background(), req.MethodName, payload)
		if err != nil {
			return &cosmosv1.InvokeResponse{Error: err.Error()}, nil
		}
		return &cosmosv1.InvokeResponse{ResultJson: string(result)}, nil
	}
	return nil, status.Error(codes.Unimplemented, "plugin does not implement ui capability")
}

func uiManifestToProto(m *UIManifest) *cosmosv1.UIManifestResponse {
	if m == nil {
		return &cosmosv1.UIManifestResponse{}
	}
	resp := &cosmosv1.UIManifestResponse{
		Id:                 m.ID,
		Name:               m.Name,
		Version:            m.Version,
		Entrypoint:         m.Entrypoint,
		Methods:            append([]string(nil), m.Methods...),
		SettingsSchemaJson: m.SettingsSchemaJSON,
	}
	for _, sc := range m.Shortcuts {
		resp.Shortcuts = append(resp.Shortcuts, &cosmosv1.ShortcutMessage{
			Id: sc.ID, Label: sc.Label, Icon: sc.Icon, Method: sc.Method,
		})
	}
	if m.Widget != nil {
		resp.Widget = &cosmosv1.WidgetMessage{
			ElementTag: m.Widget.ElementTag,
			ScriptUrl:  m.Widget.ScriptURL,
			Size:       m.Widget.Size,
		}
	}
	for _, w := range m.Widgets {
		_, normalizedTargets := NormalizeSlots(w.TargetSlots, w.Slots)
		resp.Widgets = append(resp.Widgets, &cosmosv1.WidgetDescriptorMessage{
			Id:          w.ID,
			Name:        w.Name,
			Description: w.Description,
			Size:        w.Size,
			TargetSlots: normalizedTargets,
			Entrypoint:  w.Entrypoint,
		})
	}
	for _, t := range m.AgentTools {
		resp.AgentTools = append(resp.AgentTools, &cosmosv1.AgentToolMessage{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
		})
	}
	return resp
}
